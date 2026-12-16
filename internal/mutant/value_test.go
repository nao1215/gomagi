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
		"IGNORE_RECOVERS 19:21 recover() -> nil",
		"UNWRAP_ERRORS 20:23 \"open: %w and %%w\" -> \"open: %v and %%w\"",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestApplyWrappedValues(t *testing.T) {
	t.Parallel()
	src := "package p\n\ntype c struct{ n int }\n\nfunc f(x int) c {\n\treturn c{n: x}\n}\n"
	want := "package p\n\ntype c struct{ n int }\n\nfunc f(x int) c {\n\treturn c{n: func() int { _ = x; return *new(int) }()}\n}\n"
	sites := findFiles(t, [][2]string{{"p.go", src}}, ZeroFields)
	if len(sites) != 1 {
		t.Fatalf("found %d sites, want 1", len(sites))
	}
	if got := string(Apply([]byte(src), &sites[0], sites[0].Mutants[0])); got != want {
		t.Errorf("Apply:\n got %q\nwant %q", got, want)
	}
}
