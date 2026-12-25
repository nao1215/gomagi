package mutant

import (
	"slices"
	"testing"
)

func TestFindRemovedStatementsAndNilErrors(t *testing.T) {
	t.Parallel()
	src := `package p

import (
	"errors"
	"sync"
)

var mu sync.Mutex

func work(ch chan int, done func()) (int, error) {
	mu.Lock()
	defer mu.Unlock()
	go done()
	ch <- 1
	select {
	case ch <- 2:
	default:
	}
	err := errors.New("x")
	if err != nil {
		return 0, err
	}
	var custom *myErr
	_ = custom
	return 1, nil
}

type myErr struct{}

func (*myErr) Error() string { return "" }

func wrap() *myErr {
	var e *myErr
	return e
}
`
	got := optionalMutants(t, src, RemoveStatements, NilErrors)
	want := []string{
		"REMOVE_STATEMENTS 12:2 defer mu.Unlock() -> removed",
		"REMOVE_STATEMENTS 13:2 go done() -> removed",
		"REMOVE_STATEMENTS 14:2 ch <- 1 -> removed",
		"NIL_ERRORS 21:13 err -> nil",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestApplyNilError(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(err error) (int, error) {\n\treturn 1, err\n}\n"
	// The variable stays in use: after err := g(), a bare return 1, nil
	// would leave err unused, which does not compile.
	want := "package p\n\nfunc f(err error) (int, error) {\n\treturn 1, func(error) (z error) { return }(err)\n}\n"
	n := 0
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, NilErrors) {
		for _, m := range s.Mutants {
			if m.Kind != NilErrors {
				continue
			}
			n++
			if got := string(Apply([]byte(src), &s, m)); got != want {
				t.Errorf("Apply:\n got %q\nwant %q", got, want)
			}
		}
	}
	if n != 1 {
		t.Errorf("found %d nil-errors mutants, want 1", n)
	}
}

// TestFindRemovedLoopCtrl: a break or a continue of a loop is removed, but
// not a break that ends a case, a continue that ends the body anyway, or
// one with a label.
func TestFindRemovedLoopCtrl(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(xs []int) int {\n\tn := 0\nouter:\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak\n\t\t}\n\t\tif x == 0 {\n\t\t\tcontinue\n\t\t}\n\t\tswitch x {\n\t\tcase 1:\n\t\t\tbreak\n\t\tcase 2:\n\t\t\tbreak outer\n\t\t}\n\t\tn += x\n\t\tcontinue\n\t}\n\treturn n\n}\n"
	want := []string{"REMOVE_LOOPCTRL 8:4 break -> removed", "REMOVE_LOOPCTRL 11:4 continue -> removed"}
	if got := optionalMutants(t, src, RemoveLoopCtrl); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	// A continue that ends an if, an else or a case that ends the body
	// goes where removing it would go.
	last := "package p\n\nfunc f(xs []int) (n int) {\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tn++\n\t\t\tcontinue\n\t\t} else {\n\t\t\tswitch x {\n\t\t\tcase 1:\n\t\t\t\tcontinue\n\t\t\tdefault:\n\t\t\t\tn--\n\t\t\t}\n\t\t}\n\t}\n\treturn n\n}\n"
	if got := optionalMutants(t, last, RemoveLoopCtrl); len(got) != 0 {
		t.Errorf("got %q, want none", got)
	}
	chosen := "package p\n\nfunc f(xs []int, c chan int) {\n\tfor range xs {\n\t\tselect {\n\t\tcase <-c:\n\t\t\tcontinue\n\t\tdefault:\n\t\t\tcontinue\n\t\t}\n\t}\n}\n\nfunc g(xs []int) {\n\tfor range xs {\n\t\tgoto L\n\tL:\n\t\tcontinue\n\t}\n}\n"
	if got := optionalMutants(t, chosen, RemoveLoopCtrl); len(got) != 0 {
		t.Errorf("got %q, want none for a continue that ends a case of a select or follows a label", got)
	}
	removed := "package p\n\nfunc f(xs []int) int {\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tif (0 != 0) { break }\n\t\t}\n\t}\n\treturn 0\n}\n"
	plain := "package p\n\nfunc f(xs []int) int {\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak\n\t\t}\n\t}\n\treturn 0\n}\n"
	for _, s := range findFiles(t, [][2]string{{"p.go", plain}}, RemoveLoopCtrl) {
		if s.Mutants[0].Kind != RemoveLoopCtrl {
			continue
		}
		if got := string(Apply([]byte(plain), &s, s.Mutants[0])); got != removed {
			t.Errorf("Apply:\n got %q\nwant %q", got, removed)
		}
	}
}
