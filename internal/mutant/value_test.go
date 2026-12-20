package mutant

import (
	"slices"
	"strings"
	"testing"
)

func TestFindWrappedValues(t *testing.T) {
	t.Parallel()
	src := `package p

import (
	"context"
	"fmt"
)

type config struct {
	name  string
	tries int
}

func open(ctx context.Context, cancel context.CancelCauseFunc, err error) (config, error) {
	use(ctx, nil)
	cancel(err)
	c := config{name: "a", tries: 0}
	m := map[string]config{"x": {name: "b"}}
	_ = m
	defer func() { _ = recover() }()
	return c, fmt.Errorf("open: %w and %%w", err)
}

func use(ctx context.Context, other context.Context) {}
`
	got := optionalMutants(t, src, ZeroFields, NilContexts, NilErrors, IgnoreRecovers, UnwrapErrors)
	want := []string{
		"NIL_CONTEXTS 14:6 ctx -> nil",
		"NIL_ERRORS 15:9 err -> nil",
		"ZERO_FIELDS 16:20 name: \"a\" -> name: \"\"",
		"ZERO_FIELDS 17:37 name: \"b\" -> name: \"\"",
		"IGNORE_RECOVERS 19:21 recover() -> panic again",
		"UNWRAP_ERRORS 20:23 \"open: %w and %%w\" -> \"open: %v and %%w\"",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestZeroMutantsDistinguishBoxedZerosFromNil(t *testing.T) {
	t.Parallel()
	src := `package p
type box[T any] struct{ Value T }
func (box[T]) result() (any, int) {
	return 0, 0
}
func field() {
	_ = box[any]{Value: false}
	_ = box[bool]{Value: false}
	_ = map[string]any{"empty": struct{}{}, "absent": nil}
}
func empty() any { return nil }
func numeric[T ~int]() T { return 0 }
`
	got := optionalMutants(t, src, ZeroReturns, ZeroFields)
	want := []string{
		"ZERO_RETURNS 4:2 return 0, 0 -> return nil, 0",
		"ZERO_FIELDS 7:22 Value: false -> Value: nil",
		`ZERO_FIELDS 9:30 "empty": struct{}{} -> "empty": nil`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestFindNoRepanicUnderALocalPanic: a separate build of IGNORE_RECOVERS
// panics again with the builtin, so a site where a local name hides panic
// makes no mutant.
func TestFindNoRepanicUnderALocalPanic(t *testing.T) {
	t.Parallel()
	src := `package p

func f(panic func(any)) {
	defer func() { _ = recover() }()
}
`
	if got := optionalMutants(t, src, IgnoreRecovers); len(got) != 0 {
		t.Errorf("got %q, want none", got)
	}
}

// TestApplyWrappedValues: a separate build of a mutant that gives a zero
// or nil still runs the expression it replaces once, as the switched
// binary does, and passes it through a parameter of the right type: an
// untyped constant keeps the field's type, and the cause of a
// CancelCauseFunc is an error, not the argument's type, whose nil would be
// an error that is not nil. The expression keeps its line breaks and raw
// strings, and the zero is a bare result, which a parameter called nil
// cannot hide. recover keeps its line breaks too, and what it returns is
// compared with a local zero, which a parameter called nil cannot hide
// either.
func TestApplyWrappedValues(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, want string
		kind            Kind
	}{
		{
			"a field", "package p\n\ntype c struct{ n int }\n\nfunc f(x int) c {\n\treturn c{n: x}\n}\n",
			"package p\n\ntype c struct{ n int }\n\nfunc f(x int) c {\n\treturn c{n: func(int) (z int) { return }(x)}\n}\n", ZeroFields,
		},
		{
			"an untyped constant", "package p\n\ntype c struct{ n uint64 }\n\nfunc f() c {\n\treturn c{n: 18446744073709551615}\n}\n",
			"package p\n\ntype c struct{ n uint64 }\n\nfunc f() c {\n\treturn c{n: func(uint64) (z uint64) { return }(18446744073709551615)}\n}\n", ZeroFields,
		},
		{
			"a context", "package p\n\nimport \"context\"\n\nfunc next() context.Context { return context.TODO() }\n\nfunc use(context.Context) {}\n\nfunc f() { use(next()) }\n",
			"package p\n\nimport \"context\"\n\nfunc next() context.Context { return context.TODO() }\n\nfunc use(context.Context) {}\n\nfunc f() { use(func(context.Context) (z context.Context) { return }(next())) }\n", NilContexts,
		},
		{
			"a cause", "package p\n\nimport \"context\"\n\ntype E struct{}\n\nfunc (*E) Error() string { return \"e\" }\n\nfunc f(cancel context.CancelCauseFunc, e *E) { cancel(e) }\n",
			"package p\n\nimport \"context\"\n\ntype E struct{}\n\nfunc (*E) Error() string { return \"e\" }\n\nfunc f(cancel context.CancelCauseFunc, e *E) { cancel(func(error) (z error) { return }(e)) }\n", NilErrors,
		},
		{
			"an expression over lines", "package p\n\nimport \"context\"\n\nfunc use(context.Context) {}\n\nfunc f(ctx context.Context) {\n\tuse(func() context.Context {\n\t\tprintln(`a\n b`)\n\t\treturn ctx\n\t}())\n}\n",
			"package p\n\nimport \"context\"\n\nfunc use(context.Context) {}\n\nfunc f(ctx context.Context) {\n\tuse(func(context.Context) (z context.Context) { return }(func() context.Context {\n\t\tprintln(`a\n b`)\n\t\treturn ctx\n\t}()))\n}\n", NilContexts,
		},
		{
			"a parameter called nil", "package p\n\nimport \"context\"\n\nfunc use(context.Context) {}\n\nfunc f(ctx, nil context.Context) { use(ctx) }\n",
			"package p\n\nimport \"context\"\n\nfunc use(context.Context) {}\n\nfunc f(ctx, nil context.Context) { use(func(context.Context) (z context.Context) { return }(ctx)) }\n", NilContexts,
		},
		{
			"recover over lines", "package p\n\nfunc f() {\n\tdefer func() {\n\t\t_ = recover(\n\t\t)\n\t}()\n}\n",
			"package p\n\nfunc f() {\n\tdefer func() {\n\t\t_ = func(r interface{}) interface{} { var none interface{}; if r != none { panic(r) }; return r }(recover(\n\t\t))\n\t}()\n}\n", IgnoreRecovers,
		},
		{
			"recover beside a parameter called nil", "package p\n\nfunc f(nil any) {\n\tdefer func() { _ = recover() }()\n}\n",
			"package p\n\nfunc f(nil any) {\n\tdefer func() { _ = func(r interface{}) interface{} { var none interface{}; if r != none { panic(r) }; return r }(recover()) }()\n}\n", IgnoreRecovers,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sites := findFiles(t, [][2]string{{"p.go", c.src}}, c.kind)
			var got []string
			for i := range sites {
				for _, m := range sites[i].Mutants {
					if m.Kind == c.kind {
						got = append(got, string(Apply([]byte(c.src), &sites[i], m)))
					}
				}
			}
			if len(got) != 1 || got[0] != c.want {
				t.Errorf("Apply:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

// TestFindContextAndEmptyMutants: a context argument becomes nil and
// context.Background(), the latter only when the file names package context;
// a returned slice or map becomes empty unless it is an empty literal.
func TestFindContextAndEmptyMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		src   string
		kinds []Kind
		want  []string
	}{
		{
			name:  "both context mutants under the name the file imports the package with",
			src:   "package p\n\nimport ctxpkg \"context\"\n\nfunc f(ctx ctxpkg.Context) {\n\tg(ctx)\n}\n\nfunc g(ctxpkg.Context) {}\n",
			kinds: []Kind{NilContexts, DetachContexts},
			want:  []string{"NIL_CONTEXTS 6:4 ctx -> nil", "DETACH_CONTEXTS 6:4 ctx -> context.Background()"},
		},
		{
			name:  "no detached context where the file imports package context with a dot",
			src:   "package p\n\nimport . \"context\"\n\nfunc f(ctx Context) {\n\tg(ctx)\n}\n\nfunc g(Context) {}\n",
			kinds: []Kind{DetachContexts},
			want:  nil,
		},
		{
			name:  "a returned slice, map or nil becomes empty, an empty literal and other types do not",
			src:   "package p\n\nfunc f(xs []int) ([]int, map[int]bool, []string, int) {\n\treturn xs, nil, []string{}, 1\n}\n",
			kinds: []Kind{EmptyReturns},
			want:  []string{"EMPTY_RETURNS 4:9 xs -> []int{}", "EMPTY_RETURNS 4:13 nil -> map[int]bool{}"},
		},
		{
			name:  "a made map or a slice made empty without a capacity stays, as the mutant would give the same",
			src:   "package p\n\nfunc f(n int) (map[int]int, []int, []int, []int) {\n\treturn make(map[int]int, n), make([]int, 0), make([]int, 0, n), make([]int, n)\n}\n",
			kinds: []Kind{EmptyReturns},
			want:  []string{"EMPTY_RETURNS 4:47 make([]int, 0, n) -> []int{}", "EMPTY_RETURNS 4:66 make([]int, n) -> []int{}"},
		},
		{
			name:  "a context passed as an alias of context.Context is detached with the Background of package context",
			src:   "package p\n\nimport \"context\"\n\ntype Context = context.Context\n\nfunc Background() Context { return nil }\n\nfunc f(c Context) {\n\tg(c)\n}\n\nfunc g(Context) {}\n",
			kinds: []Kind{DetachContexts},
			want:  []string{"DETACH_CONTEXTS 10:4 c -> context.Background()"},
		},
		{
			name:  "no detached context for context.Background() itself, and no context mutant of the type new takes, but one of a value append takes",
			src:   "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) (*context.Context, []context.Context) {\n\tg(context.Background())\n\tg(context.TODO())\n\treturn new(context.Context), append([]context.Context{}, ctx)\n}\n\nfunc g(context.Context) {}\n",
			kinds: []Kind{DetachContexts},
			want:  []string{"DETACH_CONTEXTS 7:4 context.TODO() -> context.Background()", "DETACH_CONTEXTS 8:59 ctx -> context.Background()"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, c.kinds...); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestApplyContextAndEmptyMutants: a separate build runs the argument and
// the result it replaces once, as the switched binary does.
func TestApplyContextAndEmptyMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) []int {\n\tg(ctx)\n\treturn(nil)\n}\n\nfunc g(context.Context) {}\n"
	want := []string{
		"package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) []int {\n\tg(func(context.Context) context.Context { return context.Background() }(ctx))\n\treturn(nil)\n}\n\nfunc g(context.Context) {}\n",
		"package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) []int {\n\tg(ctx)\n\treturn func([]int) []int { return []int{} }((nil))\n}\n\nfunc g(context.Context) {}\n",
	}
	kinds := []Kind{DetachContexts, EmptyReturns}
	checkApplied(t, src, want, kinds...)
}

// TestFindNoZeroFieldThatALiteralMutantMakes: a field whose literal value
// another kind already makes the zero value gets no ZERO_FIELDS mutant,
// which would be the same program: "a" made "", true made false, 1 made 0
// by one less, and a float made 0. A field of an interface type keeps it,
// as its zero is nil, and so does a field the literal kind leaves alone.
func TestFindNoZeroFieldThatALiteralMutantMakes(t *testing.T) {
	t.Parallel()
	src := `package p

type c struct {
	name  string
	on    bool
	n     int
	f     float64
	two   int
	value any
	hex   int
	unit  float64
}

func f() c {
	return c{name: "a", on: true, n: 1, f: 0.5, two: 2, value: "b", hex: 0x1, unit: 1.0}
}
`
	got := optionalMutants(t, src, ZeroFields, ChangeStrings, InvertBooleans, ChangeNumbers)
	var zero []string
	for _, m := range got {
		if strings.HasPrefix(m, "ZERO_FIELDS") {
			zero = append(zero, m)
		}
	}
	want := []string{
		"ZERO_FIELDS 15:51 two: 2 -> two: 0",
		"ZERO_FIELDS 15:61 value: \"b\" -> value: nil",
	}
	if !slices.Equal(zero, want) {
		t.Errorf("got %q\nwant %q", zero, want)
	}
	// Without the literal kinds, every field gets its ZERO_FIELDS mutant.
	if got := optionalMutants(t, src, ZeroFields); len(got) != 8 {
		t.Errorf("ZERO_FIELDS alone made %q, want 8", got)
	}
}
