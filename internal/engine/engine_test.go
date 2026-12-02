package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/schemata"
)

func TestRunOnFixture(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "calc")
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

// TestRunTriesTheFastestCoveringTestFirst also runs without an observer,
// which discards the progress.
func TestRunTriesTheFastestCoveringTestFirst(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "order")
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

// TestRunReportsTheOutcomeOfEachMutant runs fixtures of bugs found in real
// modules, with --verify comparing the switched mutants against separate
// builds, and checks the outcome of the mutants each bug got wrong.
func TestRunReportsTheOutcomeOfEachMutant(t *testing.T) {
	t.Parallel()
	cases := []struct {
		fixture string
		want    map[string]Status
		// noVerify leaves out --verify, whose separate builds wait out
		// the time limit of every endless loop.
		noVerify bool
	}{
		// The whole-suite run of a lived mutant skipped the covering tests,
		// and a test that passes only after one of them then failed without
		// the mutant's help.
		{"dependent", map[string]Status{"15:33 ARITHMETIC_BASE": Lived}, false},
		// The condition and the post statement of a for loop lie in the
		// block that starts the loop, which runs once per call, so a loop of
		// millions of iterations stopped itself as endless with a mutant
		// that only adds one.
		{"longloop", map[string]Status{"9:16 CONDITIONALS_BOUNDARY": Lived, "9:16 CONDITIONALS_NEGATION": Killed, "9:22 INCREMENT_DECREMENT": TimedOut}, true},
		// A test that builds the command with go build built the original
		// sources, so a mutant only that test detects lived.
		{"builds", map[string]Status{"13:35 ARITHMETIC_BASE": Killed}, false},
		// A separate build swapped the operator token alone, so the inner
		// && of a && b && c became a || b && c, which groups as
		// a || (b && c), and --verify reported a mismatch.
		{"chain", map[string]Status{"22:11 INVERT_LOGICAL": Lived}, false},
		// The rewritten files call generic helpers, which a module that
		// declares go 1.16 could not compile.
		{"oldgo", map[string]Status{"10:7 CONDITIONALS_BOUNDARY": Lived, "10:7 CONDITIONALS_NEGATION": Killed}, false},
		// A coverage profile does not record the initializer of a package
		// variable, which runs before any test, so its mutants were
		// reported as not covered.
		{"initvar", map[string]Status{"6:15 ARITHMETIC_BASE": Killed, "9:41 ARITHMETIC_BASE": Killed}, false},
		// The whole-suite run skipped the covering tests, so a test that
		// reads what a covering test left saw nothing and the mutant lived.
		{"state", map[string]Status{"9:24 ARITHMETIC_BASE": Killed}, false},
		// Each test ran once while it was measured, so a test that holds a
		// fixed resource never met a copy of itself until two mutants ran it
		// at once, and the one that lost was counted as killed.
		{"selfcollide", map[string]Status{"8:7 CONDITIONALS_BOUNDARY": Lived, "8:7 CONDITIONALS_NEGATION": Killed, "17:10 ARITHMETIC_BASE": Lived, "17:13 ARITHMETIC_BASE": Lived, "17:17 ARITHMETIC_BASE": Lived}, false},
		// Triple runs only in a child process of the test, whose coverage
		// went to a directory no one read, so its mutant was not covered.
		{"childonly", map[string]Status{"8:11 ARITHMETIC_BASE": Killed}, false},
		// Half runs only in a test that fails alone, whose coverage was
		// dropped, so its mutant was not covered though the suite kills it.
		{"afteronly", map[string]Status{"15:11 ARITHMETIC_BASE": Killed}, false},
		// TestOpen collides and was set apart, so the suite ran without it
		// and TestDouble, which needs it first, killed every mutant.
		// The helpers used to reach the go command as a file of their own,
		// which a test that reads the files go list names, as go/packages
		// does, could not find, so the package failed before any mutation.
		{"golist", map[string]Status{"8:11 ARITHMETIC_BASE": Killed}, false},
		{"apartdep", map[string]Status{"20:11 ARITHMETIC_BASE": Lived}, false},
		// TestOpen collides and is set apart, and it checks what TestStore
		// kept. It used to run alone after the others, in a process where
		// nothing was kept, so the mutant of Zero lived.
		{"apartstate", map[string]Status{"11:11 ARITHMETIC_BASE": Killed}, false},
		// TestUse skips alone, so its coverage alone held nothing and the
		// mutant of Triple was not covered, though the suite kills it.
		{"skipalone", map[string]Status{"16:11 ARITHMETIC_BASE": Killed}, false},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			t.Parallel()
			got := map[string]Status{}
			o := Options{Verify: 100}
			if c.noVerify {
				o.Verify = 0
			}
			for _, m := range runFixture(t, c.fixture, o).Mutants {
				got[place(m)] = m.Status
			}
			for k, w := range c.want {
				if got[k] != w {
					t.Errorf("%s: got %s, want %s (all: %v)", k, got[k], w, got)
				}
			}
		})
	}
}

// runFixture runs gomagi on the fixture module testdata/name with o and two
// workers, and returns its one package.
// TestRunDoesNotTakeAFailingSelectionForAKill: TestA and TestC, the tests
// that cover Same, fail together without a mutant though each passes alone
// and the whole suite passes. --matrix runs them in one process, which
// killed the equivalent mutant of Same.
func TestRunDoesNotTakeAFailingSelectionForAKill(t *testing.T) {
	t.Parallel()
	for _, o := range []Options{{}, {Matrix: true}} {
		got := runFixture(t, "subsetfail", o).Mutants
		if len(got) != 1 || got[0].Status != Lived {
			t.Errorf("matrix %v: got %+v, want the mutant of Same to live", o.Matrix, got)
		}
	}
}

func runFixture(t *testing.T, name string, o Options) Package {
	t.Helper()
	dir := copyFixture(t, name)
	o.Dir, o.Patterns, o.Workers, o.MemoryLimit = dir, []string{"."}, 2, 1<<30
	pkgs, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	return pkgs[0]
}

func TestRunMeasuresATestThatRunsItsOwnBinary(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "reexec")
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
	dir := copyFixture(t, "collide")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	if !strings.Contains(progress.String(), "the runs that include it run one at a time") {
		t.Errorf("the progress does not say the runs run one at a time:\n%s", progress.String())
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

func TestRunKeepsOnlyTheCollidingTestApart(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "partcollide")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	const want = "example.com/partcollide: TestCap failed beside a copy of the suite and passed alone; the runs that include it run one at a time"
	if !strings.Contains(progress.String(), want) {
		t.Errorf("the progress does not name only TestCap:\n%s", progress.String())
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	wantStatus := map[string]Status{
		"9:7 CONDITIONALS_BOUNDARY": Lived, "9:7 CONDITIONALS_NEGATION": Killed, "17:11 ARITHMETIC_BASE": Killed,
	}
	if !reflect.DeepEqual(got, wantStatus) {
		t.Errorf("got %v, want %v", got, wantStatus)
	}
	// TestCap runs after the other runs and covers the negated condition,
	// so its kill is not one the rest of the suite made.
	for _, m := range pkgs[0].Mutants {
		if place(m) == "9:7 CONDITIONALS_NEGATION" && (m.SuiteOnly || !reflect.DeepEqual(m.KilledBy, []string{"TestCap"})) {
			t.Errorf("the negated condition was killed by %v, suite only %v; want TestCap, not suite only", m.KilledBy, m.SuiteOnly)
		}
	}
	// The fixture holds one lock file, so the second run follows the first.
	// --covering-only runs only the colliding tests that cover a mutant;
	// --verify compiles a lived mutant again before its colliding tests run.
	pkgs, err = Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, SkipSuite: true, Verify: 1})
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	if !reflect.DeepEqual(got, wantStatus) {
		t.Errorf("with --covering-only and --verify 1, got %v, want %v", got, wantStatus)
	}
}

func TestRunFindsACollisionThatOnlyAStaggeredStartShows(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		// The start-up of a process on a Windows runner varies by more
		// than collideSkew, so the second copy may reach the test first.
		t.Skip("process start-up on Windows varies by more than the skew")
	}
	dir := copyFixture(t, "skewcollide")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	const want = "example.com/skewcollide: TestServe failed beside a copy of the suite and passed alone"
	if !strings.Contains(progress.String(), want) {
		t.Errorf("the collision of TestServe went unseen:\n%s", progress.String())
	}
}

func TestRunKillsInTheWholeSuiteWhatTheCoveringTestsMiss(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "grouped")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	type verdict struct {
		Status    Status
		SuiteOnly bool
	}
	got := map[string]verdict{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = verdict{m.Status, m.SuiteOnly}
	}
	want := map[string]verdict{
		"11:30 ARITHMETIC_BASE": {Killed, true},
		"17:30 ARITHMETIC_BASE": {Lived, false},
		"20:30 ARITHMETIC_BASE": {Lived, false},
		"23:30 ARITHMETIC_BASE": {Lived, false},
		"26:30 ARITHMETIC_BASE": {Lived, false},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestRunNamesTheTestBinaryAsGoTestDoes(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "binname")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Verify: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 || pkgs[0].Mutants[0].Status != Killed {
		t.Fatalf("got %+v, want one killed mutant", pkgs)
	}
}

func TestRunReportsMutantsWhereVerifyDisagrees(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "verifydiff")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Verify: 1, Observer: &progress})
	mismatch, ok := errors.AsType[*mismatchError](err)
	if !ok {
		t.Fatalf("got error %v, want a mismatchError", err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want the package whose verification failed", len(pkgs))
	}
	if mismatch.checked != 1 || len(mismatch.mismatches) != 1 {
		t.Fatalf("checked %d, %d disagree; want 1 and 1", mismatch.checked, len(mismatch.mismatches))
	}
	m := mismatch.mismatches[0]
	if m.Shared != Lived || m.Rebuilt != Killed || !reflect.DeepEqual(m.RebuiltKilledBy, []string{"TestHalf"}) {
		t.Errorf("got shared %s, rebuilt %s by %v; want lived and killed by TestHalf", m.Shared, m.Rebuilt, m.RebuiltKilledBy)
	}
	if want := "verifydiff.go:9 / -> *: shared LIVED, rebuilt KILLED by TestHalf"; !strings.Contains(err.Error(), want) {
		t.Errorf("the error does not name the mutant:\n%v", err)
	}
	if !strings.Contains(progress.String(), "verified 1 mutants against separate builds, 1 disagree") {
		t.Errorf("the progress does not count the disagreement:\n%s", progress.String())
	}
}

func TestScheduleStopsOnACanceledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := &schedule{r: newRunner(Options{Workers: 2}, "", 1), u: &unit{}, jobs: make([]job, 3), out: make([]Mutant, 3), jumped: make([]bool, 3), reported: make([]bool, 3)}
	if err := s.run(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v, want %v", err, context.Canceled)
	}
}

func TestSetApart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		collides []bool
		excluded []bool
		want     []int
	}{
		{"no test collides", []bool{false, false}, []bool{false, false}, nil},
		{"one test collides", []bool{false, true}, []bool{false, false}, []int{1}},
		{"every test collides", []bool{true, true}, []bool{false, false}, nil},
		{"a colliding test fails alone", []bool{false, true, true}, []bool{false, false, true}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: make([]string, len(c.collides)), collides: c.collides, excluded: c.excluded}
			if got := u.setApart(); !reflect.DeepEqual(got, c.want) {
				t.Errorf("setApart() = %v, want %v", got, c.want)
			}
		})
	}
}

func TestExclusive(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		collides []bool
		indexes  []int
		want     bool
	}{
		{"the whole suite of a package without collisions is shared", []bool{false, false}, nil, false},
		{"the whole suite of a package with a collision is exclusive", []bool{false, true}, nil, true},
		{"tests that do not collide are shared", []bool{false, true}, []int{0}, false},
		{"a colliding test is exclusive", []bool{false, true}, []int{0, 1}, true},
		{"no tests are shared", []bool{true}, []int{}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{collides: c.collides}
			if got := u.exclusive(c.indexes); got != c.want {
				t.Errorf("exclusive(%v) with %v = %v, want %v", c.indexes, c.collides, got, c.want)
			}
		})
	}
}

func TestMarkColliding(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		names     []string
		want      []bool
		wantNamed bool
	}{
		{"a named test", []string{"TestB"}, []bool{false, true, false}, true},
		{"a subtest marks its top-level test", []string{"TestC/sub"}, []bool{false, false, true}, true},
		{"an unknown name marks nothing", []string{"TestZ"}, []bool{false, false, false}, true},
		{"no name marks every test", nil, []bool{true, true, true}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB", "TestC"}, collides: make([]bool, 3)}
			named := u.markColliding(c.names)
			if named != c.wantNamed || !reflect.DeepEqual(u.collides, c.want) {
				t.Errorf("markColliding(%q) = %v, %v; want %v, %v", c.names, named, u.collides, c.wantNamed, c.want)
			}
		})
	}
}

func TestRunGivesEachTestProcessItsOwnTemporaryDirectory(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "tmpfile")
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
	if strings.Contains(progress.String(), "run one at a time") {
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
	// The whole run and the three shards run at once, each in its own copy.
	shards := []Shard{{}, {Index: 1, Count: 3}, {Index: 2, Count: 3}, {Index: 3, Count: 3}}
	pkgs := make([][]Package, len(shards))
	errs := make([]error, len(shards))
	var wg sync.WaitGroup
	for i, shard := range shards {
		wg.Go(func() {
			defer slot()()
			pkgs[i], errs[i] = Run(context.Background(), Options{Dir: copyFixture(t, "calc"), Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Shard: shard})
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	statuses := func(shard Shard, ps []Package) map[string]Status {
		got := map[string]Status{}
		for _, p := range ps {
			for _, m := range p.Mutants {
				got[place(m)+" "+m.To] = m.Status
				// A shard compiles on its own only what the whole run
				// does: it used to break the helper calls of the sites
				// it split.
				// Line 9 holds the constant Limit, always compiled alone.
				if m.Rebuilt && !strings.HasPrefix(place(m), "9:") {
					t.Errorf("shard %v compiled %s on its own", shard, place(m)+" "+m.To)
				}
			}
		}
		return got
	}
	whole := statuses(shards[0], pkgs[0])
	union := map[string]Status{}
	for k := 1; k <= 3; k++ {
		part := statuses(shards[k], pkgs[k])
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
	r := newRunner(Options{Observer: &progress}, "", 1)
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}}
	r.reportUndone(u, undone{})
	r.reportUndone(u, undone{Removed: []string{"out.txt"}, Kept: []string{"p.go"}})
	want := "example.com/p: the mutants wrote into the package directory; removed out.txt, restored nothing\n" +
		"example.com/p: the mutants changed p.go; gomagi left them as they are"
	if progress.String() != want {
		t.Errorf("got\n%s\nwant\n%s", progress.String(), want)
	}
}

func TestMismatchErrorNamesEachMutant(t *testing.T) {
	t.Parallel()
	e := &mismatchError{checked: 5, mismatches: []mismatch{{File: "/m/p.go", Line: 7, Mutation: "< -> <=", Shared: Lived, Rebuilt: Killed}}}
	want := "1 of 5 verified mutants disagree with a separate build:\n  /m/p.go:7 < -> <=: shared LIVED, rebuilt KILLED"
	if e.Error() != want {
		t.Errorf("got %q, want %q", e.Error(), want)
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
			dir := copyFixture(t, c.fixture)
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

func TestNoteFallbackNamesTheOriginalLine(t *testing.T) {
	t.Parallel()
	var progress notes
	r := newRunner(Options{Observer: &progress}, "", 1)
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, original: map[string]string{"/tmp/w/src/p.go": "/m/p.go"}}
	r.noteFallback(u, []gotool.CompileError{{File: "/tmp/w/src/p.go", Line: 9, Text: "missing return"}})
	const want = "example.com/p: the rewritten p.go:9 does not compile (missing return); the sites around it compile one mutant at a time"
	if progress.String() != want {
		t.Errorf("got %q, want %q", progress.String(), want)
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

func TestRunApart(t *testing.T) {
	t.Parallel()
	if got, want := runApart([]string{"TestA"}), "the runs that include it run one at a time"; got != want {
		t.Errorf("runApart of one test = %q, want %q", got, want)
	}
	if got, want := runApart([]string{"TestA", "TestB"}), "the runs that include them run one at a time"; got != want {
		t.Errorf("runApart of two tests = %q, want %q", got, want)
	}
}

func TestSuiteFrom(t *testing.T) {
	t.Parallel()
	const ms = time.Millisecond
	duration := []time.Duration{ms, 2 * ms, 4 * ms, 60 * ms}
	cases := []struct {
		name   string
		full   time.Duration
		groups [][]int
		want   int
	}{
		{"a slow last batch is replaced by the suite", 100 * ms, [][]int{{0}, {1}, {2}, {3}}, 3},
		{"cheap batches before the suite run", 125 * ms, [][]int{{0}, {1}, {2}, {3}}, 2},
		{"batches far shorter than the suite all run", 1000 * ms, [][]int{{0}, {1}, {2}, {3}}, 4},
		{"no batch", 100 * ms, nil, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB", "TestC", "TestD"}, duration: duration, full: c.full}
			if got := u.suiteFrom(c.groups); got != c.want {
				t.Errorf("suiteFrom(%v) with a %v suite = %d, want %d", c.groups, c.full, got, c.want)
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

// TestDisagreeOnlyWhenBothRunsRepeat: a flaky test, such as one with a
// 30ms deadline on a busy machine, can kill a mutant in one run and let it
// live in the next. A difference between the shared and the separate build
// counts only when each side gives the same outcome a second time.
func TestDisagreeOnlyWhenBothRunsRepeat(t *testing.T) {
	t.Parallel()
	lived, killed := Mutant{Status: Lived}, Mutant{Status: Killed}
	cases := []struct {
		name                                       string
		shared, rebuilt, sharedAgain, rebuiltAgain Mutant
		want                                       bool
	}{
		{"both sides repeat and differ", lived, killed, lived, killed, true},
		{"the separate build was flaky", lived, killed, lived, lived, false},
		{"the shared binary was flaky", killed, lived, lived, lived, false},
		{"both sides flipped", lived, killed, killed, lived, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := disagree(c.shared, c.rebuilt, c.sharedAgain, c.rebuiltAgain); got != c.want {
				t.Errorf("disagree = %t, want %t", got, c.want)
			}
		})
	}
}

// TestMutantRunRepeatsAFailureOnlyUnsureTestsMade: a run that only flaky or
// colliding tests failed runs again, and the failure counts only when it
// repeats.
func TestMutantRunRepeatsAFailureOnlyUnsureTestsMade(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name   string
		fails  string // the runs, counted from 1, that fail
		test   string
		passed bool
		runs   int
	}{
		// A repeat that passes runs the first run's tests again before the
		// failure is set aside: hence three runs.
		{"a flaky failure that does not repeat passes", "1", "TestFlaky", true, 3},
		{"a flaky failure that repeats every time counts", "1 2 3", "TestFlaky", false, 3},
		{"a failure of a test that is not flaky counts when it repeats once", "1 2 3", "TestSteady", false, 2},
		// gorilla/websocket's proxy tests fail one run in thirty without a
		// mutant; one such failure must not kill.
		{"a test that fails once and then passes does not kill", "1", "TestSteady", true, 3},
		{"a test set apart as colliding is as unsure as a flaky one", "1", "TestCollide", true, 3},
		// A whole-suite run fails by a test that never reached the mutant's
		// site; under load such a test may fail by chance, as gorilla/websocket's
		// proxy tests did, so its kill must repeat.
		{"a test that does not reach the site is unsure", "1", "TestElsewhere", true, 3},
		{"a test that does not reach the site kills when it repeats", "1 2 3", "TestElsewhere", false, 3},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = writeScript(t, `n=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count
for f in `+c.fails+`; do if [ "$f" = "$n" ]; then echo "--- FAIL: `+c.test+` (0.00s)"; echo FAIL; exit 1; fi; done
echo PASS`)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r := newRunner(Options{}, "", 1)
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, flaky: []string{"TestFlaky"}, tests: []string{"TestSteady", "TestCollide", "TestElsewhere"}, apart: []int{1}, covering: [][]int{{0, 1}}}
			res, err := r.mutantRun(context.Background(), u, gotool.Run{Bin: bins[i], Dir: dir, Timeout: 10 * time.Second}, share, job{})
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(dir, "count")) // #nosec G304 -- the file is in this test's temporary directory.
			if err != nil {
				t.Fatal(err)
			}
			if runs := strings.TrimSpace(string(b)); res.Passed != c.passed || runs != strconv.Itoa(c.runs) {
				t.Errorf("passed %t after %s runs, want %t after %d", res.Passed, runs, c.passed, c.runs)
			}
			if c.passed && !u.isFlaky(c.test) && c.test != "TestCollide" {
				t.Errorf("%s failed and then passed but is not flaky (flaky: %v)", c.test, u.flaky)
			}
		})
	}
}

func TestMutantRunRepeatsOnlyTheTestsThatFailed(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// Each run appends its arguments to the file runs. TestOrder fails only
	// after TestFirst, as a test does when the mutant changed what an earlier
	// test left behind; TestAlways fails with the mutant whatever runs.
	cases := []struct {
		name   string
		failer string
		passed bool
		runs   []string
	}{
		{"a test that fails again alone kills after one more run of it alone", "TestAlways", false, []string{
			"-test.count=1 -test.failfast",
			"-test.count=1 -test.run ^(TestAlways)$",
		}},
		{"a test that passes alone kills when the first run's tests fail again", "TestOrder", false, []string{
			"-test.count=1 -test.failfast",
			"-test.count=1 -test.run ^(TestOrder)$",
			"-test.count=1 -test.failfast",
		}},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = writeScript(t, `echo "$*" >> runs
case "$*" in *-test.run*) [ `+strconv.Quote(c.failer)+` = TestAlways ] || { echo PASS; exit 0; } ;; esac
echo "--- FAIL: `+c.failer+` (0.00s)"; echo FAIL; exit 1`)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r := newRunner(Options{}, "", 1)
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, tests: []string{"TestFirst", "TestOrder", "TestAlways"}, covering: [][]int{{0, 1, 2}}}
			res, err := r.mutantRun(context.Background(), u, gotool.Run{Bin: bins[i], Dir: dir, Args: gotool.Selection{FailFast: true}.Args(), Timeout: 10 * time.Second}, share, job{})
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(dir, "runs")) // #nosec G304 -- the file is in this test's temporary directory.
			if err != nil {
				t.Fatal(err)
			}
			runs := strings.Split(strings.TrimSpace(string(b)), "\n")
			if res.Passed != c.passed || !slices.Equal(runs, c.runs) || !slices.Equal(res.Failed, []string{c.failer}) {
				t.Errorf("passed %t, failed %v after runs %q; want passed %t, failed [%s] after %q", res.Passed, res.Failed, runs, c.passed, c.failer, c.runs)
			}
			if len(u.flaky) > 0 {
				t.Errorf("flaky %v, want none", u.flaky)
			}
		})
	}
}

// writeScript writes an executable shell script with body to a temporary
// directory of t and returns its path.
func writeScript(t *testing.T, body string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "p.test")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- the script must be executable.
		t.Fatal(err)
	}
	return bin
}

func TestBaselineRunsAFailingSuiteAgain(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see below.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name        string
		fails       string
		wantErr     string
		wantFlaky   []string
		wantCollide bool
	}{
		{"a suite that passes has no flaky test", "", "", nil, false},
		{"a test that fails beside other packages and then passes alone collides", "1", "", nil, true},
		{"a test that fails alone and then passes is flaky", "1 2", "", []string{"TestFlaky"}, false},
		{"a suite that fails every time stops the package", "1 2 3", "the tests fail before any mutation (failing: TestFlaky)", nil, false},
	}
	// The scripts are written before the test runs in parallel: a process
	// another test starts meanwhile would inherit a script still open for
	// writing, and running it would fail with "text file busy".
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = filepath.Join(t.TempDir(), "p.test")
		script := "#!/bin/sh\nn=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count\n" +
			"for f in " + c.fails + "; do if [ \"$f\" = \"$n\" ]; then echo '--- FAIL: TestFlaky (0.00s)'; echo FAIL; exit 1; fi; done\necho PASS\n"
		if err := os.WriteFile(bins[i], []byte(script), 0o700); err != nil { // #nosec G306 -- the script must be executable.
			t.Fatal(err)
		}
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bin := bins[i]
			dir := filepath.Dir(bin)
			var progress notes
			r := newRunner(Options{Observer: &progress}, "", 1)
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p", Dir: dir}, bin: bin, tests: []string{"TestFlaky"}, collides: []bool{false}}
			_, err := r.baseline(context.Background(), u, &sync.Mutex{})
			if gotErr := fmt.Sprint(err); (c.wantErr == "" && err != nil) || (c.wantErr != "" && gotErr != c.wantErr) {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(u.flaky, c.wantFlaky) {
				t.Errorf("flaky %v, want %v", u.flaky, c.wantFlaky)
			}
			if c.wantFlaky != nil && !strings.Contains(progress.String(), "TestFlaky failed without a mutant and then passed") {
				t.Errorf("the progress does not name the flaky test:\n%s", progress.String())
			}
			if u.collides[0] != c.wantCollide {
				t.Errorf("colliding %t, want %t", u.collides[0], c.wantCollide)
			}
			if c.wantCollide && !strings.Contains(progress.String(), "TestFlaky failed beside other test processes and passed alone") {
				t.Errorf("the progress does not name the colliding test:\n%s", progress.String())
			}
		})
	}
}

func TestCoverRunTellsAFlakyTestFromOneThatNeedsOthers(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name      string
		fails     string
		alone     bool
		passed    bool
		runs      int
		wantFlaky []string
	}{
		{"a test that fails once alone is flaky", "1", true, true, 2, []string{"TestA"}},
		{"a test that always fails alone needs others", "1 2 3", true, false, 3, nil},
		{"beside other processes a failure is left for later", "1", false, false, 1, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			script := `n=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count
for f in ` + c.fails + `; do if [ "$f" = "$n" ]; then echo "--- FAIL: TestA (0.00s)"; echo FAIL; exit 1; fi; done
echo PASS`
			var progress notes
			r := newRunner(Options{Observer: &progress}, "", 1)
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, tests: []string{"TestA"}}
			res, err := r.coverRun(context.Background(), u, 0, gotool.Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", script}, Timeout: 10 * time.Second}, c.alone)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(dir, "count")) // #nosec G304 -- the file is in this test's temporary directory.
			if err != nil {
				t.Fatal(err)
			}
			if runs := strings.TrimSpace(string(b)); res.Passed != c.passed || runs != strconv.Itoa(c.runs) || !reflect.DeepEqual(u.flaky, c.wantFlaky) {
				t.Errorf("passed %t after %s runs, flaky %v; want %t after %d, flaky %v", res.Passed, runs, u.flaky, c.passed, c.runs, c.wantFlaky)
			}
		})
	}
}

// TestExecuteGivesATimedOutRunASecondChance: the time limit comes from runs
// on a quieter machine than the one the mutants share, so a run that hits
// it once runs again with more time before it counts as timed out. The
// script is slow the first time only, as a run on a busy machine is.
// TestExecuteGivesARunStoppedAsEndlessASecondChance: tidwall/pretty's
// break -> continue in a backslash scan runs the scan to its start every
// time, eleven million times over its suite, and still ends in a quarter of
// a second with every test passing. The run count stopped it as an endless
// loop, so it counted as timed out where a separate build lived.
func TestExecuteGivesARunStoppedAsEndlessASecondChance(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// Each script logs the run count it got, then ends as the case says.
	const logged = `echo $GOMAGI_HIT_LIMIT >> limits; `
	cases := []struct {
		name     string
		script   string
		passed   bool
		endless  bool
		finished int64
	}{
		{"a run that ends under a higher limit stands", logged + `[ "$GOMAGI_HIT_LIMIT" -gt 1000000 ] && exit 0; exit 97`, true, false, 1},
		{"a run that loops under the higher limit too is endless", logged + `exit 97`, false, true, 0},
		// calc's Countdown with n++ appends as it loops and can reach the
		// memory limit before the higher count; it is still endless.
		{"a run a guard stops on the second chance stays endless", logged + `[ "$GOMAGI_HIT_LIMIT" -gt 1000000 ] && exit 98; exit 97`, false, true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r := newRunner(Options{}, "", 1)
			run := gotool.Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", c.script}, Env: []string{schemata.EnvHitLimit + "=1000000"}, Timeout: 10 * time.Second}
			res, err := r.execute(context.Background(), &unit{}, run, share, 1)
			if err != nil {
				t.Fatal(err)
			}
			if res.Passed != c.passed || (res.ExitCode == schemata.ExitEndless) != c.endless {
				t.Errorf("passed %t, exit %d; want passed %t, endless %t", res.Passed, res.ExitCode, c.passed, c.endless)
			}
			if r.endless.Load() != 1 || r.endlessFinished.Load() != c.finished {
				t.Errorf("counted %d second chances, %d finished; want 1 and %d", r.endless.Load(), r.endlessFinished.Load(), c.finished)
			}
			b, err := os.ReadFile(filepath.Join(dir, "limits")) // #nosec G304 -- the file is in this test's temporary directory.
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.Fields(string(b)); !reflect.DeepEqual(got, []string{"1000000", "10000000"}) {
				t.Errorf("limits %v, want 1000000 then 10000000", got)
			}
		})
	}
}

func TestExecuteGivesATimedOutRunASecondChance(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	dir := t.TempDir()
	r := newRunner(Options{}, "", 1)
	run := gotool.Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", "if [ -e once ]; then exit 0; fi; : > once; sleep 5"}, Timeout: time.Second}
	res, err := r.execute(context.Background(), &unit{}, run, share, 0)
	if err != nil {
		t.Fatal(err)
	}
	if res.TimedOut || !res.Passed {
		t.Errorf("the second run: timed out %t, passed %t; want a pass", res.TimedOut, res.Passed)
	}
	// The second chance is counted, so a run can report how much the
	// longer limit absorbed.
	if r.retried.Load() != 1 || r.retriedInTime.Load() != 1 {
		t.Errorf("counted %d retries, %d in time; want 1 and 1", r.retried.Load(), r.retriedInTime.Load())
	}
}

// TestRunJudgesEachMutantAlone: two mutants that cancel each other out pass
// the whole suite together. Mutants used to run the suite in groups, and a
// group that passed let both live though the suite kills each alone.
func TestRunJudgesEachMutantAlone(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "cancel")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"10:30 ARITHMETIC_BASE": Killed, "13:31 ARITHMETIC_BASE": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v\n%s", got, want, progress.String())
	}
}

// TestRunAppliesTheMutantUnderASymbolicLink: in a module reached through a
// symbolic link, a test that builds its command used to get gomagi's own
// PWD, so the go command resolved the link, missed the overlay written with
// the linked paths and built the original: the mutant lived.
func TestRunAppliesTheMutantUnderASymbolicLink(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	target := filepath.Join(base, "target")
	if err := os.CopyFS(target, os.DirFS(filepath.Join("..", "..", "testdata", "builds"))); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(base, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	pkgs, err := Run(context.Background(), Options{Dir: link, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range pkgs[0].Mutants {
		if place(m) == "13:35 ARITHMETIC_BASE" && m.Status != Killed {
			t.Errorf("%s: %s, want KILLED", place(m), m.Status)
		}
	}
}
