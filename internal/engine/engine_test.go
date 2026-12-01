package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/mutant"
)

func TestRunOnFixture(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 100, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	counts := map[Status]int{}
	byPlace := map[string]Mutant{}
	for _, m := range pkgs[0].Mutants {
		counts[m.Status]++
		byPlace[place(m)] = m
	}
	want := map[Status]int{Killed: 22, Lived: 2, NotCovered: 2, TimedOut: 1}
	for status, n := range want {
		if counts[status] != n {
			t.Errorf("%s: got %d, want %d (all: %v)", status, counts[status], n, counts)
		}
	}
	cases := []struct {
		name    string
		place   string
		status  Status
		rebuilt bool
	}{
		{"an unchecked boundary lives", "13:7 CONDITIONALS_BOUNDARY", Lived, false},
		{"a checked negation is killed", "13:7 CONDITIONALS_NEGATION", Killed, false},
		{"an endless loop is stopped by its own run count", "74:4 INCREMENT_DECREMENT", TimedOut, false},
		{"a constant declaration is rebuilt and reached by every test", "9:17 ARITHMETIC_BASE", Killed, true},
		{"a typed constant operand is switched", "56:31 ARITHMETIC_BASE", Killed, false},
		{"a function no test calls is not covered", "81:10 ARITHMETIC_BASE", NotCovered, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m, ok := byPlace[c.place]
			if !ok {
				t.Fatalf("no mutant at %s", c.place)
			}
			if m.Status != c.status || m.Rebuilt != c.rebuilt {
				t.Errorf("got %s rebuilt=%v, want %s rebuilt=%v", m.Status, m.Rebuilt, c.status, c.rebuilt)
			}
		})
	}
}

// notes records the lines an Observer receives.
type notes struct{ lines []string }

func (n *notes) Note(line string)        { n.lines = append(n.lines, line) }
func (n *notes) Started(Start)           {}
func (n *notes) Finished(string, Mutant) {}
func (n *notes) String() string          { return strings.Join(n.lines, "\n") }

func place(m Mutant) string {
	return fmt.Sprintf("%d:%d %s", m.Line, m.Column, m.Kind)
}

func TestRunTriesTheFastestCoveringTestFirst(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "order"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 {
		t.Fatalf("got %d packages, want 1 package with 1 mutant", len(pkgs))
	}
	m := pkgs[0].Mutants[0]
	// Both tests kill the mutant and TestSlow is declared first; only
	// running TestFast on its own first leaves TestSlow unrun.
	if m.Status != Killed || len(m.KilledBy) != 1 || m.KilledBy[0] != "TestFast" {
		t.Errorf("got %s killed by %v, want killed by [TestFast]", m.Status, m.KilledBy)
	}
}

// TestRunKeepsTheTestsAnOrderDependentTestNeedsInTheSuiteRun: the whole-suite
// run of a lived mutant used to skip the covering tests, and a test that
// passes only after one of them then failed without the mutant's help.
func TestRunKeepsTheTestsAnOrderDependentTestNeedsInTheSuiteRun(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "dependent"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 {
		t.Fatalf("got %+v, want 1 package with 1 mutant", pkgs)
	}
	if m := pkgs[0].Mutants[0]; m.Status != Lived {
		t.Errorf("got %s killed by %v, want %s", m.Status, m.KilledBy, Lived)
	}
}

// TestRunCountsTheIterationsOfALoopHeader: the condition and the post
// statement of a for loop lie in the block that starts the loop, which runs
// once per call, so a loop of millions of iterations used to stop itself as
// endless with a mutant that only adds one.
func TestRunCountsTheIterationsOfALoopHeader(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "longloop"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{
		"9:16 CONDITIONALS_BOUNDARY": Lived,
		"9:16 CONDITIONALS_NEGATION": Killed,
		"9:22 INCREMENT_DECREMENT":   TimedOut,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %s, want %s (all: %v)", k, got[k], w, got)
		}
	}
}

// TestRunHandsTheMutantToAGoBuildInATest: a test that builds the command
// with go build used to build the original sources, so a mutant only that
// test detects lived.
func TestRunHandsTheMutantToAGoBuildInATest(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "builds"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	if got["13:35 ARITHMETIC_BASE"] != Killed {
		t.Errorf("the mutant of Double: got %s, want %s (all: %v)", got["13:35 ARITHMETIC_BASE"], Killed, got)
	}
}

// TestRunVerifiesChainsOfOperators: a separate build swapped the operator
// token alone, so the inner && of a && b && c became a || b && c, which
// groups as a || (b && c), and --verify reported a mismatch the shared
// binary had right.
func TestRunVerifiesChainsOfOperators(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "chain"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 100, MemoryLimit: 1 << 30}); err != nil {
		t.Fatal(err)
	}
}

// TestRunMutatesAModuleThatPredatesGenerics: the rewritten files call
// generic helpers, which a module that declares go 1.16 could not compile.
func TestRunMutatesAModuleThatPredatesGenerics(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "oldgo"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 10, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"10:7 CONDITIONALS_BOUNDARY": Lived, "10:7 CONDITIONALS_NEGATION": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRunMeasuresATestThatRunsItsOwnBinary(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "reexec"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 {
		t.Fatalf("got %d packages, want 1 package with 1 mutant", len(pkgs))
	}
	// The child is the coverage-instrumented binary while coverage is
	// measured; it prints a warning unless GOCOVERDIR is set, and the test
	// would then count as failing alone and cover nothing.
	if m := pkgs[0].Mutants[0]; m.Status != Killed {
		t.Errorf("got %s, want %s", m.Status, Killed)
	}
}

func TestRunKeepsTestsThatCollideApart(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "collide"))
	if err != nil {
		t.Fatal(err)
	}
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	if !strings.Contains(progress.String(), "its mutants run one at a time") {
		t.Errorf("the progress does not say the mutants run one at a time:\n%s", progress.String())
	}
	// Run beside each other, the tests fail or skip and every mutant looks
	// killed or lived by accident; run apart, only the unchecked boundary
	// lives.
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"8:7 CONDITIONALS_BOUNDARY": Lived, "8:7 CONDITIONALS_NEGATION": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRunGivesEachTestProcessItsOwnTemporaryDirectory(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "tmpfile"))
	if err != nil {
		t.Fatal(err)
	}
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	// The tests write one name under os.TempDir; they collide only when
	// their processes share a temporary directory.
	if strings.Contains(progress.String(), "its mutants run one at a time") {
		t.Errorf("the tests collided:\n%s", progress.String())
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"8:7 CONDITIONALS_BOUNDARY": Lived, "8:7 CONDITIONALS_NEGATION": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRunShardsSplitTheMutants(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	run := func(shard Shard) map[string]Status {
		t.Helper()
		pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Shard: shard})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]Status{}
		for _, p := range pkgs {
			for _, m := range p.Mutants {
				got[place(m)+" "+m.To] = m.Status
			}
		}
		return got
	}
	whole := run(Shard{})
	union := map[string]Status{}
	for k := 1; k <= 3; k++ {
		part := run(Shard{Index: k, Count: 3})
		if len(part) == 0 || len(part) == len(whole) {
			t.Errorf("shard %d/3 holds %d of %d mutants", k, len(part), len(whole))
		}
		for m, status := range part {
			if _, twice := union[m]; twice {
				t.Errorf("%s is in two shards", m)
			}
			union[m] = status
		}
	}
	if !reflect.DeepEqual(union, whole) {
		t.Errorf("the shards together give\n%v\nwant\n%v", union, whole)
	}
}

func TestRunPutsBackWhatMutantsWrite(t *testing.T) {
	t.Parallel()
	// A copy, so a failure cannot leave a file in the repository.
	dir := t.TempDir()
	for _, name := range []string{"go.mod", "litter.go", "litter_test.go"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "litter", name)) // #nosec G304 -- a fixture of this repository.
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil { // #nosec G703 -- G703: name is one of the fixed names above.
			t.Fatal(err)
		}
	}
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "gomagi-litter.txt")); !os.IsNotExist(err) {
		t.Errorf("the file a mutant wrote is still in the package directory: %v", err)
	}
	if !strings.Contains(progress.String(), "removed gomagi-litter.txt, restored nothing") {
		t.Errorf("the progress does not name the removed file:\n%s", progress.String())
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"10:7 CONDITIONALS_BOUNDARY": Lived, "10:7 CONDITIONALS_NEGATION": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestListOrNone(t *testing.T) {
	t.Parallel()
	cases := []struct {
		paths []string
		want  string
	}{
		{nil, "nothing"},
		{[]string{"a"}, "a"},
		{[]string{"a", "b", "c"}, "a, b, c"},
		{[]string{"a", "b", "c", "d", "e"}, "a, b, c and 2 more"},
	}
	for _, c := range cases {
		if got := listOrNone(c.paths); got != c.want {
			t.Errorf("listOrNone(%q) = %q, want %q", c.paths, got, c.want)
		}
	}
}

func TestReportUndone(t *testing.T) {
	t.Parallel()
	var progress notes
	r := &runner{opts: Options{Observer: &progress}}
	r.reportUndone("example.com/p", undone{})
	r.reportUndone("example.com/p", undone{Removed: []string{"out.txt"}, Kept: []string{"p.go"}})
	want := "example.com/p: the mutants wrote into the package directory; removed out.txt, restored nothing\n" +
		"example.com/p: the mutants changed p.go; gomagi left them as they are"
	if progress.String() != want {
		t.Errorf("got\n%s\nwant\n%s", progress.String(), want)
	}
}

func TestMismatchErrorNamesEachMutant(t *testing.T) {
	t.Parallel()
	e := &MismatchError{Checked: 5, Mismatches: []Mismatch{{File: "/m/p.go", Line: 7, Mutation: "< -> <=", Shared: Lived, Rebuilt: Killed}}}
	want := "1 of 5 verified mutants disagree with a separate build:\n  /m/p.go:7 < -> <=: shared LIVED, rebuilt KILLED"
	if e.Error() != want {
		t.Errorf("got %q, want %q", e.Error(), want)
	}
}

func TestRunWithoutAnObserverDiscardsProgress(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "order"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30}); err != nil {
		t.Fatal(err)
	}
}

func TestRunOnFixtureShapes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		fixture string
		shard   Shard
		want    map[Status]int
		note    string
	}{
		{"a package without test files has every mutant not covered", "notests", Shard{}, map[Status]int{NotCovered: 1}, "example.com/notests: no test files; 1 mutants not covered"},
		{"a test that passes only after another one is used only in whole-suite runs", "together", Shard{}, map[Status]int{Killed: 1}, "example.com/together: TestAfterPrepare fails when run alone; it is used only in whole-suite runs"},
		{"a mutant that overflows a constant is not viable", "minint", Shard{}, map[Status]int{NotViable: 1}, ""},
		{"a shard with none of a package's mutants skips it", "order", Shard{Index: 2, Count: 2}, map[Status]int{}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", c.fixture))
			if err != nil {
				t.Fatal(err)
			}
			var progress notes
			pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Shard: c.shard, Observer: &progress})
			if err != nil {
				t.Fatal(err)
			}
			got := map[Status]int{}
			for _, p := range pkgs {
				for _, m := range p.Mutants {
					got[m.Status]++
				}
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
			if !strings.Contains(progress.String(), c.note) {
				t.Errorf("the progress lacks %q:\n%s", c.note, progress.String())
			}
		})
	}
}

func TestMarkFallbackMovesTheFunctionOfAnErrorNoSiteSpans(t *testing.T) {
	t.Parallel()
	// Lines 1-2 of p.go hold f, lines 3-9 hold g with sites on lines 4 and 5,
	// and the compiler reports "missing return" at the closing brace of g.
	src := []byte("package p\nfunc f() {}\nfunc g() int {\n\tfor {\n\t\tcontinue\n\t}\n\n\n}\n")
	u := &unit{
		lines:    lineStarts(map[string][]byte{"/m/p.go": src}),
		original: map[string]string{},
		sites: []mutant.Site{
			{File: "/m/p.go", Start: 11, End: 12, Func: [2]int{10, 21}},
			{File: "/m/p.go", Start: 38, End: 46, Func: [2]int{22, len(src) - 1}},
			{File: "/m/p.go", Start: 40, End: 41, Func: [2]int{22, len(src) - 1}},
		},
	}
	if n := markFallback(u, []gotool.CompileError{{File: "/m/p.go", Line: 9, Text: "missing return"}}); n != 2 {
		t.Errorf("moved %d sites, want 2", n)
	}
	if u.sites[0].Fallback || !u.sites[1].Fallback || !u.sites[2].Fallback {
		t.Errorf("fallback = %v %v %v, want only g's sites", u.sites[0].Fallback, u.sites[1].Fallback, u.sites[2].Fallback)
	}
}

func TestBatches(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	cases := []struct {
		name     string
		tests    []int
		duration []time.Duration
		want     [][]int
	}{
		{"no tests", nil, nil, nil},
		{"one test", []int{0}, []time.Duration{5 * ms}, [][]int{{0}}},
		{"equal tests double", []int{0, 1, 2, 3, 4, 5, 6, 7}, []time.Duration{ms, ms, ms, ms, ms, ms, ms, ms}, [][]int{{0}, {1}, {2, 3}, {4, 5, 6, 7}}},
		{"a slow test runs alone after the fast ones", []int{2, 0, 1}, []time.Duration{2 * ms, 3 * ms, ms}, [][]int{{2}, {0}, {1}}},
		{"fast tests gather until they match the time spent", []int{0, 1, 2, 3}, []time.Duration{10 * ms, 10 * ms, 2 * ms, 2 * ms}, [][]int{{0}, {1}, {2, 3}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := batches(c.tests, c.duration); !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestLimitGivesAFreshBinaryMoreTimeToStart(t *testing.T) {
	t.Parallel()
	u := &unit{bin: "shared"}
	if got, want := u.limit("shared", time.Second), 10*time.Second+slack; got != want {
		t.Errorf("limit(shared) = %s, want %s", got, want)
	}
	if got, want := u.limit("single", time.Second), 10*time.Second+freshSlack; got != want {
		t.Errorf("limit(single) = %s, want %s", got, want)
	}
}

func TestSameOutcome(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		a, b Mutant
		want bool
	}{
		{"both lived", Mutant{Status: Lived}, Mutant{Status: Lived}, true},
		{"lived and killed", Mutant{Status: Lived}, Mutant{Status: Killed}, false},
		{"lived and timed out", Mutant{Status: Lived}, Mutant{Status: TimedOut}, false},
		// The shared binary stops an endless loop by counting; a separate
		// build runs on until a test's own deadline fails it, or its clock.
		{"timed out and killed", Mutant{Status: TimedOut}, Mutant{Status: Killed}, true},
		{"killed by memory and timed out", Mutant{Status: Killed, OutOfMemory: true}, Mutant{Status: TimedOut}, true},
		{"not viable and killed", Mutant{Status: NotViable}, Mutant{Status: Killed}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := sameOutcome(c.a, c.b); got != c.want {
				t.Errorf("sameOutcome(%s, %s) = %t, want %t", c.a.Status, c.b.Status, got, c.want)
			}
		})
	}
}
