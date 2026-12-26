package mutant

import (
	"maps"
	"slices"
	"strings"
	"testing"
)

func TestFindFlowMutants(t *testing.T) {
	t.Parallel()
	src := `package p

func next() chan int { return nil }

func run(xs []int, ch chan int, done func()) int {
	defer done()
	go func() {
		ch <- 1
	}()
	defer done(
	)
	for range xs {
	}
	select {
	case v := <-ch:
		return v
	case ch <- 2:
	default:
	}
	for len(xs) > 0 {
		xs = xs[1:]
	}
	// A channel a call returns would be called again each time the
	// switched binary goes back to the select: its default stays.
	select {
	case <-next():
	default:
	}
	// A value that receives would receive again: its default stays.
	select {
	case ch <- <-ch:
	default:
	}
	// The literal starts on the line after the keyword: no mutant, as the
	// rewrite would take the line break out.
	defer
	func() {
	}()
	return 0
}
`
	got := optionalMutants(t, src, RunNow, BreakRanges, RemoveSelectCases, ForceLoops)
	want := []string{
		"RUN_NOW 6:8 defer done() -> done() at once",
		"RUN_NOW 7:5 go func(){…}() -> func(){…}() at once",
		"BREAK_RANGES 12:2 for range xs -> break first",
		"REMOVE_SELECT_CASES 15:14 case v := <-ch: -> never chosen",
		"REMOVE_SELECT_CASES 17:7 case ch <- 2: -> never chosen",
		"REMOVE_SELECT_CASES 18:2 select default -> removed",
		"FORCE_LOOPS 20:6 len(xs) > 0 -> true",
		"REMOVE_SELECT_CASES 26:9 case <-next(): -> never chosen",
		"REMOVE_SELECT_CASES 31:7 case ch <- <-ch: -> never chosen",
	}
	if !slices.Equal(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

func TestApplyFlowMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(xs []int, done func(), ch chan int) {\n\tdefer done()\n\tfor range xs {\n\t}\n\tselect {\n\tcase <-ch:\n\tdefault:\n\t}\n}\n"
	want := []string{
		"package p\n\nfunc f(xs []int, done func(), ch chan int) {\n\t      done()\n\tfor range xs {\n\t}\n\tselect {\n\tcase <-ch:\n\tdefault:\n\t}\n}\n",
		"package p\n\nfunc f(xs []int, done func(), ch chan int) {\n\tdefer done()\n\tfor range xs {break; \n\t}\n\tselect {\n\tcase <-ch:\n\tdefault:\n\t}\n}\n",
		"package p\n\nfunc f(xs []int, done func(), ch chan int) {\n\tdefer done()\n\tfor range xs {\n\t}\n\tselect {\n\tcase <-func(chan int) (z chan int) { return }(ch):\n\tdefault:\n\t}\n}\n",
		"package p\n\nfunc f(xs []int, done func(), ch chan int) {\n\tdefer done()\n\tfor range xs {\n\t}\n\tselect {\n\tcase <-ch:\n\tcase <-([1]chan struct{}{}[0]):\n\t}\n}\n",
	}
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RunNow, BreakRanges, RemoveSelectCases) {
		for _, m := range s.Mutants {
			got = append(got, string(Apply([]byte(src), &s, m)))
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("Apply:\n got %q\nwant %q", got, want)
	}
}

// TestApplyKeepsWhatOnlyADefaultUses: a variable that only the default of
// a select reads, a label that only it branches to and a package that only
// it calls would be unused without its statements, which the compiler
// rejects. The separate build keeps them under a case that is never
// chosen, so it compiles as the switched binary does.
func TestApplyKeepsWhatOnlyADefaultUses(t *testing.T) {
	t.Parallel()
	src := `package p

func f(ch <-chan int) {
	x := 1
	select {
	case <-ch:
	default:
		_ = x
	}
}

func g(ch <-chan int) {
	select {
	case <-ch:
	default:
		println("none")
	}
}

func h(ch <-chan int) {
	nil := 1
	_ = nil
loop:
	for {
		select {
		case <-ch:
		default:
			break loop
		}
	}
}
`
	got := map[int]bool{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveSelectCases) {
		if s.Shape != ShapeDefault {
			continue
		}
		applied := string(Apply([]byte(src), &s, s.Mutants[0]))
		// findFiles fails the test when the source does not compile.
		findFiles(t, [][2]string{{"p.go", applied}})
		got[s.Line] = s.CheckEach || strings.Count(applied, neverChosen) != 1
	}
	if want := map[int]bool{7: false, 15: false, 27: false}; !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
