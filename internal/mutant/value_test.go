package mutant

import (
	"slices"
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

// TestApplyWrappedValues: a separate build of a mutant that gives a zero
// or nil still runs the expression it replaces once, as the switched
// binary does, and passes it through a parameter of the right type: an
// untyped constant keeps the field's type, and the cause of a
// CancelCauseFunc is an error, not the argument's type, whose nil would be
// an error that is not nil.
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
			"package p\n\nimport \"context\"\n\nfunc next() context.Context { return context.TODO() }\n\nfunc use(context.Context) {}\n\nfunc f() { use(func(context.Context) context.Context { return nil }(next())) }\n", NilContexts,
		},
		{
			"a cause", "package p\n\nimport \"context\"\n\ntype E struct{}\n\nfunc (*E) Error() string { return \"e\" }\n\nfunc f(cancel context.CancelCauseFunc, e *E) { cancel(e) }\n",
			"package p\n\nimport \"context\"\n\ntype E struct{}\n\nfunc (*E) Error() string { return \"e\" }\n\nfunc f(cancel context.CancelCauseFunc, e *E) { cancel(func(error) error { return nil }(e)) }\n", NilErrors,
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
