package engine

import (
	"context"
	"errors"
	"fmt"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/coverage"
	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/schemata"
)

func TestRunOnFixture(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "calc")
	var progress record
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 100, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	counts := map[Status]int{}
	byPlace := map[string]Mutant{}
	rebuilt := 0
	for i, m := range pkgs[0].Mutants {
		counts[m.Status]++
		byPlace[place(m)] = m
		if m.Rebuilt {
			rebuilt++
		}
		if i > 0 && m.ID <= pkgs[0].Mutants[i-1].ID {
			t.Errorf("mutant %d follows mutant %d; want the mutants by ID", m.ID, pkgs[0].Mutants[i-1].ID)
		}
	}
	if len(progress.starts) != 1 || progress.starts[0].Rebuilt != rebuilt {
		t.Errorf("started %+v, want one package with %d mutants rebuilt", progress.starts, rebuilt)
	}
	// The run count stops the endless loop of 74:4, and the run that
	// confirms it is counted.
	if !strings.Contains(progress.String(), "runs stopped as endless loops ran again") {
		t.Errorf("the progress does not count the runs stopped as endless loops:\n%s", progress.String())
	}
	want := map[Status]int{Killed: 22, Lived: 1, NotCovered: 2, TimedOut: 1}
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
func (n *notes) Warned(string, string)   {}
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
		// whole runs the whole suite for every survivor, as --whole-suite
		// does: a kill through state another test left needs it, since no
		// test of these fixtures starts a process.
		whole bool
	}{
		// The whole-suite run of a lived mutant skipped the covering tests,
		// and a test that passes only after one of them then failed without
		// the mutant's help.
		{"dependent", map[string]Status{"15:33 ARITHMETIC_BASE": Lived}, false, true},
		// The condition and the post statement of a for loop lie in the
		// block that starts the loop, which runs once per call, so a loop of
		// millions of iterations stopped itself as endless with a mutant
		// that only adds one.
		{"longloop", map[string]Status{"9:16 CONDITIONALS_BOUNDARY": Lived, "9:16 CONDITIONALS_NEGATION": Killed, "9:22 INCREMENT_DECREMENT": TimedOut}, true, false},
		// b += 5 turned into b -= 5 wraps the unsigned b, and the inner loop
		// then runs for ages while the mutated line runs once per outer
		// iteration; the iterations of the function's loops stop it.
		{"innerloop", map[string]Status{"10:5 INVERT_ASSIGNMENTS": TimedOut}, true, false},
		// A test that builds the command with go build built the original
		// sources, so a mutant only that test detects lived.
		{"builds", map[string]Status{"13:35 ARITHMETIC_BASE": Killed}, false, false},
		// A separate build swapped the operator token alone, so the inner
		// && of a && b && c became a || b && c, which groups as
		// a || (b && c), and --verify reported a mismatch.
		{"chain", map[string]Status{"22:11 INVERT_LOGICAL": Lived}, false, false},
		// The rewritten files call generic helpers, which a module that
		// declares go 1.16 could not compile.
		{"oldgo", map[string]Status{"10:7 CONDITIONALS_NEGATION": Killed}, false, false},
		// A coverage profile does not record the initializer of a package
		// variable, which runs before any test, so its mutants were
		// reported as not covered.
		{"initvar", map[string]Status{"6:15 ARITHMETIC_BASE": Killed, "9:41 ARITHMETIC_BASE": Killed}, false, false},
		// The whole-suite run skipped the covering tests, so a test that
		// reads what a covering test left saw nothing and the mutant lived.
		{"state", map[string]Status{"9:24 ARITHMETIC_BASE": Killed}, false, true},
		// Each test ran once while it was measured, so a test that holds a
		// fixed resource never met a copy of itself until two mutants ran it
		// at once, and the one that lost was counted as killed.
		{"selfcollide", map[string]Status{"8:7 CONDITIONALS_BOUNDARY": Lived, "8:7 CONDITIONALS_NEGATION": Killed, "17:10 ARITHMETIC_BASE": Lived, "17:15 ARITHMETIC_BASE": Lived, "17:22 ARITHMETIC_BASE": Lived}, false, false},
		// Triple runs only in a child process of the test, whose coverage
		// went to a directory no one read, so its mutant was not covered.
		{"childonly", map[string]Status{"8:11 ARITHMETIC_BASE": Killed}, false, false},
		// Half runs only in a test that fails alone, whose coverage was
		// dropped, so its mutant was not covered though the suite kills it.
		{"afteronly", map[string]Status{"15:11 ARITHMETIC_BASE": Killed}, false, false},
		// TestOpen collides and was set apart, so the suite ran without it
		// and TestDouble, which needs it first, killed every mutant.
		// The helpers used to reach the go command as a file of their own,
		// which a test that reads the files go list names, as go/packages
		// does, could not find, so the package failed before any mutation.
		{"golist", map[string]Status{"8:11 ARITHMETIC_BASE": Killed}, false, false},
		{"apartdep", map[string]Status{"20:11 ARITHMETIC_BASE": Lived}, false, false},
		// TestOpen collides and is set apart, and it checks what TestStore
		// kept. It used to run alone after the others, in a process where
		// nothing was kept, so the mutant of Zero lived.
		{"apartstate", map[string]Status{"11:11 ARITHMETIC_BASE": Killed}, false, true},
		// TestUse skips alone, so its coverage alone held nothing and the
		// mutant of Triple was not covered, though the suite kills it.
		{"skipalone", map[string]Status{"16:11 ARITHMETIC_BASE": Killed}, false, false},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			t.Parallel()
			got := map[string]Status{}
			o := Options{Verify: 100, WholeSuite: c.whole}
			// The copy of a colliding suite starts late, as on a loaded
			// Windows runner, where it started after the colliding test
			// had ended and the mutants that collided were reported as
			// killed; the two copies of checkCollisions find it all the
			// same.
			if colliding[c.fixture] {
				o.copyDelay = 2 * time.Second
			}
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
	o.checkCollisions = colliding[name]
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
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress, copyDelay: 2 * time.Second, checkCollisions: true})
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

// TestRunKeepsOnlyTheCollidingTestApart runs beside no parallel test: on a
// Windows runner that busy, a TestCap process could end before its cleanup
// and leave the lock behind, so TestCap failed without a mutant too, no
// longer ran, and the negated condition only it kills lived.
func TestRunKeepsOnlyTheCollidingTestApart(t *testing.T) {
	dir := copyFixture(t, "partcollide")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress, copyDelay: 2 * time.Second, checkCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	// The first run of the suite without a mutant has a copy beside it,
	// so TestCap may fail in either.
	besideCopy := "example.com/partcollide: TestCap failed beside a copy of the suite and passed alone; the runs that include it run one at a time"
	besideOthers := "example.com/partcollide: TestCap failed beside other test processes and passed alone; the runs that include it run one at a time"
	if p := progress.String(); !strings.Contains(p, besideCopy) && !strings.Contains(p, besideOthers) {
		t.Errorf("the progress does not name only TestCap:\n%s", p)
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
	var again notes
	pkgs, err = Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, SkipSuite: true, Verify: 1, Observer: &again, copyDelay: 2 * time.Second, checkCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	got = map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	if !reflect.DeepEqual(got, wantStatus) {
		t.Errorf("with --covering-only and --verify 1, got %v, want %v; the progress:\n%s", got, wantStatus, again.String())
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
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress, copyDelay: 2 * time.Second, checkCollisions: true})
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

// TestRunKeepsItsFilesFromWhatTestsRemove runs a mutant whose test removes
// the directory two levels above the one it made in its temporary directory:
// the test binaries must not be in that directory. One worker runs the
// mutants one after another: that directory holds the temporary directories
// of every test run, so a mutant running beside the one that removes it would
// lose its own and fail.
func TestRunKeepsItsFilesFromWhatTestsRemove(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "rmwork")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)] = m.Status
	}
	want := map[string]Status{"11:7 CONDITIONALS_BOUNDARY": Lived, "11:7 CONDITIONALS_NEGATION": Killed}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestBlameRemovedWork(t *testing.T) {
	t.Parallel()
	kept := t.TempDir()
	removed := filepath.Join(t.TempDir(), "gone")
	failure := errors.New("example.com/a: start a.test: no such file or directory")
	cases := []struct {
		name     string
		work     string
		failures []error
		want     string
	}{
		{"no failures", removed, nil, ""},
		{"work kept", kept, []error{failure}, failure.Error()},
		{"work removed", removed, []error{failure}, "gomagi's work directory " + removed + " was removed during the run, so the errors below can come from that alone: a mutant may make a test remove files outside its temporary directory\n" + failure.Error()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := ""
			if err := errors.Join(blameRemovedWork(c.work, c.failures)...); err != nil {
				got = err.Error()
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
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
	r.reportUndone(u, &guard{}, undone{})
	r.reportUndone(u, &guard{}, undone{Removed: []string{"out.txt"}, Kept: []string{"p.go"}})
	r.reportUndone(u, &guard{}, undone{Removed: []string{"out.txt"}, Restored: []string{"in.txt"}})
	want := "example.com/p: the tests wrote into the package directory; removed out.txt, restored nothing\n" +
		"example.com/p: the mutants changed p.go; gomagi left them as they are\n" +
		"example.com/p: the tests wrote into the package directory; removed out.txt, restored in.txt"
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
			// Without the cache nothing is stored, and a count of no runs
			// is not worth a line.
			for _, line := range progress.lines {
				if strings.Contains(line, "cache") || strings.HasPrefix(line, "0 runs") {
					t.Errorf("unexpected progress line %q", line)
				}
			}
		})
	}
}

func TestNoTestFilesPreservesNotViable(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "notests")
	if err := os.WriteFile(filepath.Join(dir, "high.go"), []byte("package notests\nfunc High() int64 { return 9223372036854775807 - 1 }\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var progress notes
	pkgs, err := Run(t.Context(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	statuses := map[Status]int{}
	for _, m := range pkgs[0].Mutants {
		statuses[m.Status]++
	}
	if statuses[NotCovered] != 1 || statuses[NotViable] != 1 || !strings.Contains(progress.String(), "1 mutants not covered") {
		t.Errorf("statuses %v, progress %s", statuses, progress.String())
	}
}

func TestRebuildAfterCompilerErrorInLinkedFileWithSpaces(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "notests")
	// The parameter hides the addition helper, so the shared build fails
	// and the compiler diagnostic must lead back to the original site.
	src := "package notests\nfunc Add(_gomagiAdd int) int { return _gomagiAdd + 2 }\n"
	target := filepath.Join(t.TempDir(), "source")
	if err := os.WriteFile(target, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "add value.go")); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	check := "package notests_test\nimport (\"testing\"; p \"example.com/notests\")\nfunc TestAdd(t *testing.T) { if p.Add(3) != 5 { t.Fail() } }\n"
	if err := os.WriteFile(filepath.Join(dir, "add_test.go"), []byte(check), 0o600); err != nil {
		t.Fatal(err)
	}
	pkgs, err := Run(t.Context(), Options{
		Dir: dir, Patterns: []string{"."}, Workers: 1,
		Include: func(file string, _ int) bool { return filepath.Base(file) == "add value.go" },
	})
	if err != nil {
		t.Fatal(err)
	}
	ms := pkgs[0].Mutants
	if len(ms) != 1 || !ms[0].Rebuilt || ms[0].Status != Killed || !slices.Equal(ms[0].KilledBy, []string{"TestAdd"}) {
		t.Fatalf("mutants = %+v", ms)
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
		{"a last batch of half the suite is replaced by it", 120 * ms, [][]int{{0}, {1}, {2}, {3}}, 3},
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
	if got, want := u.limit("shared", time.Second), 12*time.Second; got != want {
		t.Errorf("limit(shared) = %s, want %s", got, want)
	}
	if got, want := u.limit("single", time.Second), 20*time.Second; got != want {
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

// TestDisagreeOnlyWhenEveryRunRepeats: a flaky test, such as one with a
// 30ms deadline on a busy machine or one that feeds crypto/rand input, can
// kill a mutant in one run and let it live in the next. A difference
// between the shared and the separate build counts only when each side
// gives the same outcome in every run again. tidwall/gjson's TestRandomData
// killed a mutant in two separate builds and in neither of two shared runs.
func TestDisagreeOnlyWhenEveryRunRepeats(t *testing.T) {
	t.Parallel()
	lived, killed, timedOut := Mutant{Status: Lived}, Mutant{Status: Killed}, Mutant{Status: TimedOut}
	cases := []struct {
		name                      string
		shared, rebuilt           Mutant
		sharedAgain, rebuiltAgain []Mutant
		want                      bool
	}{
		{"both sides repeat once and differ", lived, killed, []Mutant{lived}, []Mutant{killed}, true},
		{"both sides repeat four times and differ", lived, killed, []Mutant{lived, lived, lived, lived}, []Mutant{killed, killed, killed, killed}, true},
		{"the separate build was flaky", lived, killed, []Mutant{lived}, []Mutant{lived}, false},
		{"the shared binary was flaky", killed, lived, []Mutant{lived}, []Mutant{lived}, false},
		{"both sides flipped", lived, killed, []Mutant{killed}, []Mutant{lived}, false},
		{"the shared binary killed it on the third run again", lived, killed, []Mutant{lived, lived, killed}, []Mutant{killed, killed, killed}, false},
		{"the separate build let it live on the last run again", lived, killed, []Mutant{lived, lived, lived, lived}, []Mutant{killed, killed, killed, lived}, false},
		{"a timeout and a kill are the same outcome", lived, killed, []Mutant{lived, lived}, []Mutant{timedOut, killed}, true},
		{"the sides agree", killed, timedOut, []Mutant{killed}, []Mutant{killed}, false},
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
		// A kill by unsure tests runs them once more without the mutant.
		{"a flaky failure that repeats every time counts", "1 2 3", "TestFlaky", false, 4},
		{"a failure of a test that is not flaky counts when it repeats once", "1 2 3", "TestSteady", false, 2},
		// gorilla/websocket's proxy tests fail one run in thirty without a
		// mutant; one such failure must not kill.
		{"a test that fails once and then passes does not kill", "1", "TestSteady", true, 3},
		{"a test set apart as colliding is as unsure as a flaky one", "1", "TestCollide", true, 3},
		// A whole-suite run fails by a test that never reached the mutant's
		// site; under load such a test may fail by chance, as gorilla/websocket's
		// proxy tests did, so its kill must repeat.
		{"a test that does not reach the site is unsure", "1", "TestElsewhere", true, 3},
		{"a test that does not reach the site kills when it repeats", "1 2 3", "TestElsewhere", false, 4},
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
			var progress notes
			r := newRunner(Options{Observer: &progress}, "", 1)
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, bin: bins[i], flaky: []string{"TestFlaky"}, tests: []string{"TestSteady", "TestCollide", "TestElsewhere"}, apart: []int{1}, covering: [][]int{{0, 1}}}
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
			// A test that was flaky already is not named again.
			if named := strings.Contains(progress.String(), "failed with a mutant and passed"); named != (c.passed && c.test != "TestFlaky") {
				t.Errorf("the progress names a new flaky test %t:\n%s", named, progress.String())
			}
		})
	}
}

// TestMutantRunChecksAnUnsureKillWithoutTheMutant: on chetto1983/Aura's
// internal/arcadedb about a hundred mutants died by a test that could not
// open a local port, because the suites beside it had used them all, and
// the repeats failed the same way. A kill that only unsure tests make
// counts when those tests pass without the mutant at that time; while they
// fail without it too, the run waits and starts again. When they never
// pass, as samber/lo's TestSynchronize did on a busy macOS runner, they no
// longer run and the run starts again without them; an error says so only
// when no test is left to set aside.
func TestMutantRunChecksAnUnsureKillWithoutTheMutant(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name   string
		fails  string // the runs, counted from 1, that fail; "all" for every run
		test   string
		passed bool
		broken bool
		log    string // m for a run with the mutant, c for one without
	}{
		{"an unsure kill counts when its test passes without the mutant", "1 2 3", "TestElsewhere", false, false, "m m m c"},
		// The second run without the mutant is the first run's tests, which
		// passed without one; here they are the same test.
		{"an unsure kill whose test fails without the mutant too runs again", "1 2 3 4 5", "TestElsewhere", true, false, "m m m c c m"},
		{"a test that keeps failing without the mutant no longer runs", "all", "TestElsewhere", true, true, "m m m c c m m m c c m m m c c m m m c c m"},
		{"a kill by a test that reaches the site needs no run without the mutant", "1 2 3", "TestSteady", false, false, "m m"},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = writeScript(t, `n=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count
if [ -n "$GOMAGI_ACTIVE" ]; then echo m >> log; else echo c >> log; fi
case "$*" in *-test.skip*) echo PASS; exit 0;; esac
for f in `+c.fails+`; do if [ "$f" = all ] || [ "$f" = "$n" ]; then echo "--- FAIL: `+c.test+` (0.00s)"; echo FAIL; exit 1; fi; done
echo PASS`)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			r := newRunner(Options{}, "", 1)
			r.pauses = []time.Duration{0, 0, 0}
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, bin: bins[i], tests: []string{"TestSteady", "TestElsewhere"}, covering: [][]int{{0}}}
			res, err := r.mutantRun(context.Background(), u, gotool.Run{Bin: bins[i], Dir: dir, Env: []string{schemata.EnvActive + "=1"}, Timeout: 10 * time.Second}, share, job{})
			if err != nil {
				t.Fatal(err)
			}
			if broken := slices.Equal(u.broken, []string{c.test}); broken != c.broken {
				t.Errorf("broken %v, want %s set aside: %t", u.broken, c.test, c.broken)
			}
			b, readErr := os.ReadFile(filepath.Join(dir, "log")) // #nosec G304 -- the file is in this test's temporary directory.
			if readErr != nil {
				t.Fatal(readErr)
			}
			if log := strings.Join(strings.Fields(string(b)), " "); log != c.log || res.Passed != c.passed {
				t.Errorf("passed %t after %q, want %t after %q", res.Passed, log, c.passed, c.log)
			}
			// Each pair of runs without the mutant that fail is a wait but
			// the last, after which the test no longer runs.
			want := int64(strings.Count(c.log, "c c"))
			if c.broken {
				want--
			}
			if waited := r.waited.Load(); waited != want {
				t.Errorf("waited %d times, want %d", waited, want)
			}
		})
	}
}

// TestMutantRunGoesOnWhenAnotherRunSetTheTestAside: on google/uuid with
// four workers, two runs failed by TestVersion6 without the mutant at the
// same time. The first set it aside; the second found nothing new to set
// aside and stopped the package, though the test it failed by no longer
// ran. It runs again instead.
func TestMutantRunGoesOnWhenAnotherRunSetTheTestAside(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// The runs with the mutant fail by TestElsewhere twelve times, as runs
	// that started before it was set aside; the runs without the mutant
	// fail by another test throughout.
	bin := writeScript(t, `if [ -n "$GOMAGI_ACTIVE" ]; then
n=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count; echo m >> log
if [ $n -le 12 ]; then echo "--- FAIL: TestElsewhere (0.00s)"; echo FAIL; exit 1; fi
echo PASS; exit 0
fi
echo c >> log; echo "--- FAIL: TestOther (0.00s)"; echo FAIL; exit 1`)
	dir := t.TempDir()
	var progress notes
	r := newRunner(Options{Observer: &progress}, "", 1)
	r.pauses = []time.Duration{0, 0, 0}
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p"}, bin: bin, tests: []string{"TestSteady", "TestElsewhere", "TestOther"}, covering: [][]int{{0}}}
	u.markBroken([]string{"TestElsewhere"})
	res, err := r.mutantRun(context.Background(), u, gotool.Run{Bin: bin, Dir: dir, Env: []string{schemata.EnvActive + "=1"}, Timeout: 10 * time.Second}, share, job{})
	if err != nil {
		t.Fatalf("the run stopped: %v", err)
	}
	if !res.Passed {
		t.Errorf("the run after the test was set aside did not pass: %+v", res)
	}
	if strings.Contains(progress.String(), "no longer runs") {
		t.Errorf("the progress sets the test aside again:\n%s", progress.String())
	}
}

func TestSkipBrokenAddsToTheSkippedTests(t *testing.T) {
	t.Parallel()
	u := &unit{}
	if got := u.skipBroken([]string{"-test.count=1"}); !slices.Equal(got, []string{"-test.count=1"}) {
		t.Errorf("no broken test: %q", got)
	}
	if !u.markBroken([]string{"TestA/sub", "TestA"}) || u.markBroken([]string{"TestA"}) {
		t.Errorf("TestA is new once only: %v", u.broken)
	}
	if got := u.skipBroken([]string{"-test.count=1"}); !slices.Equal(got, []string{"-test.count=1", "-test.skip", "^(TestA)$"}) {
		t.Errorf("one broken test: %q", got)
	}
	if got := u.skipBroken([]string{"-test.skip", "^(TestB)$", "-test.failfast"}); !slices.Equal(got, []string{"-test.skip", "^(TestB)$|^(TestA)$", "-test.failfast"}) {
		t.Errorf("a skip already given: %q", got)
	}
	// A serving process runs the tests it is given by name.
	if got := u.withoutBroken(gotool.Run{Resident: []string{"TestA", "TestB"}}); !slices.Equal(got.Resident, []string{"TestB"}) {
		t.Errorf("served tests %q, want TestB alone", got.Resident)
	}
	if got := u.withoutBroken(gotool.Run{Resident: []string{"TestA"}}); got.Resident != nil {
		t.Errorf("served tests %q, want none", got.Resident)
	}
	if !u.allBroken([]string{"TestA/sub"}) || u.allBroken([]string{"TestA", "TestB"}) {
		t.Error("allBroken does not follow the top-level tests")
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
			"-test.count=1 -test.paniconexit0 -test.failfast",
			"-test.count=1 -test.paniconexit0 -test.run ^(TestAlways)$",
		}},
		{"a test that passes alone kills when the first run's tests fail again", "TestOrder", false, []string{
			"-test.count=1 -test.paniconexit0 -test.failfast",
			"-test.count=1 -test.paniconexit0 -test.run ^(TestOrder)$",
			"-test.count=1 -test.paniconexit0 -test.failfast",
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
	writeExecutable(t, bin, "#!/bin/sh\n"+body+"\n")
	return bin
}

// writeExecutable writes an executable file while no process starts. A
// process another test starts meanwhile would inherit the file still open
// for writing until it runs its own program, and running the file then
// fails with "text file busy".
func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil { // #nosec G306 -- the file must be executable.
		t.Fatal(err)
	}
}

// TestWriteExecutableLeavesNoFileBusy: scripts written while other
// goroutines start processes run. Written without the fork lock, about one
// in five failed with "text file busy" here.
func TestWriteExecutableLeavesNoFileBusy(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	dir := t.TempDir()
	var wg sync.WaitGroup
	for g := range 16 {
		wg.Go(func() {
			for i := range 50 {
				path := filepath.Join(dir, strconv.Itoa(g)+"-"+strconv.Itoa(i))
				writeExecutable(t, path, "#!/bin/sh\nexit 0\n")
				if err := exec.CommandContext(t.Context(), path).Run(); err != nil { // #nosec G204 -- a script this test wrote.
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()
}

func TestBaselineRunsAFailingSuiteAgain(t *testing.T) { //nolint:tparallel // the scripts are written before t.Parallel, as each case counts its own runs.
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
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = filepath.Join(t.TempDir(), "p.test")
		script := "#!/bin/sh\nn=$(cat count 2>/dev/null || echo 0); n=$((n+1)); echo $n > count\n" +
			"for f in " + c.fails + "; do if [ \"$f\" = \"$n\" ]; then echo '--- FAIL: TestFlaky (0.00s)'; echo FAIL; exit 1; fi; done\necho PASS\n"
		writeExecutable(t, bins[i], script)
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
			_, err := r.baseline(context.Background(), u, &sync.Mutex{}, &collision{})
			if gotErr := fmt.Sprint(err); (c.wantErr == "" && err != nil) || (c.wantErr != "" && gotErr != c.wantErr) {
				t.Fatalf("error %v, want %q", err, c.wantErr)
			}
			if !reflect.DeepEqual(u.flaky, c.wantFlaky) {
				t.Errorf("flaky %v, want %v", u.flaky, c.wantFlaky)
			}
			if flaky := strings.Contains(progress.String(), "failed without a mutant and then passed"); flaky != (c.wantFlaky != nil) {
				t.Errorf("the progress names a flaky test %t, want %t:\n%s", flaky, c.wantFlaky != nil, progress.String())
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

func TestBaselineStopsAtATimeLimitWithoutRunningAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "p.test")
	// The script stands for a test binary whose -test.timeout fired; it
	// records the flags it was given and counts its runs.
	writeExecutable(t, bin, "#!/bin/sh\necho \"$@\" >> runs\n"+
		"printf 'panic: test timed out after 9m0s\\n\\trunning tests:\\n\\t\\tTestHang (9m0s)\\n'\nexit 2\n")
	r := newRunner(Options{}, "", 1)
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p", Dir: dir}, bin: bin, tests: []string{"TestHang"}, collides: []bool{false}}
	_, err := r.baseline(context.Background(), u, &sync.Mutex{}, &collision{})
	want := "the tests do not finish before any mutation: TestHang ran past the 9m0s limit"
	if fmt.Sprint(err) != want {
		t.Errorf("error %v, want %q", err, want)
	}
	runs, err := os.ReadFile(filepath.Join(dir, "runs")) // #nosec G304 -- a file the script in a temporary directory wrote.
	if err != nil {
		t.Fatal(err)
	}
	if lines := strings.Split(strings.TrimSpace(string(runs)), "\n"); len(lines) != 1 || !strings.Contains(lines[0], "-test.timeout=9m0s") {
		t.Errorf("the suite ran %d times with %q, want once with -test.timeout=9m0s", len(lines), runs)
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
	cases := []struct {
		name     string
		script   string
		timedOut bool
		inTime   int64
	}{
		// The second run takes longer than the first limit and less than
		// retryFactor times it.
		{"a run that ends within the longer limit stands", "if [ -e once ]; then sleep 0.6; exit 0; fi; : > once; exec sleep 5", false, 1},
		{"a run that hits the longer limit too timed out", "exec sleep 5", true, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := newRunner(Options{}, "", 1)
			// The sleeping script stands for a run a busy machine slowed.
			r.slowedByLoad = func(gotool.Result, time.Duration) bool { return true }
			run := gotool.Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", c.script}, Timeout: 300 * time.Millisecond}
			res, err := r.execute(context.Background(), &unit{}, run, share, 0)
			if err != nil {
				t.Fatal(err)
			}
			if res.TimedOut != c.timedOut || res.Passed == c.timedOut {
				t.Errorf("the second run: timed out %t, passed %t; want timed out %t", res.TimedOut, res.Passed, c.timedOut)
			}
			// The second chance is counted, so a run can report how much the
			// longer limit absorbed.
			if r.retried.Load() != 1 || r.retriedInTime.Load() != c.inTime {
				t.Errorf("counted %d retries, %d in time; want 1 and %d", r.retried.Load(), r.retriedInTime.Load(), c.inTime)
			}
		})
	}
}

// TestExecuteDoesNotRunABlockedRunAgain: on google/uuid, gorilla/mux,
// spf13/pflag and go-chi/chi, mutants that deadlock took a fifth to more
// than half of the time, four fifths of it in second runs that a longer
// limit could not end.
func TestExecuteDoesNotRunABlockedRunAgain(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "linux" {
		t.Skip("only Linux tells how long a process waited for a processor")
	}
	r := newRunner(Options{}, "", 1)
	// A run counts as blocked when it waited for a processor less than a
	// tenth of its limit. A 2-second limit leaves 200ms, more than a busy
	// CI runner keeps a process waiting; 300ms left 30ms, which one did. The
	// sleep outlasts the second run's limit too, so a run that went again
	// still times out and only the counts tell.
	run := gotool.Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", "exec sleep 30"}, Timeout: 2 * time.Second}
	res, err := r.execute(context.Background(), &unit{}, run, share, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || r.retried.Load() != 0 || r.blocked.Load() != 1 {
		t.Errorf("timed out %t, %d second runs, %d blocked; want a timeout, no second run and one blocked", res.TimedOut, r.retried.Load(), r.blocked.Load())
	}
}

func TestSlowedByLoadFollowsTheWaitForAProcessor(t *testing.T) {
	t.Parallel()
	limit := 10 * time.Second
	cases := []struct {
		res  gotool.Result
		want bool
	}{
		{gotool.Result{}, true},
		{gotool.Result{WaitedKnown: true, Waited: 100 * time.Millisecond}, false},
		{gotool.Result{WaitedKnown: true, Waited: time.Second}, true},
		{gotool.Result{WaitedKnown: true, Waited: 3 * time.Second, Ran: 12 * time.Second}, false},
	}
	for _, c := range cases {
		if got := slowedByLoad(c.res, limit); got != c.want {
			t.Errorf("slowedByLoad(%+v) = %t, want %t", c.res, got, c.want)
		}
	}
}

func TestRetryLimitLeavesOutTheFirstStartAllowance(t *testing.T) {
	t.Parallel()
	u := &unit{bin: "shared.test"}
	took := 300 * time.Millisecond
	if got, want := u.retryLimit(gotool.Run{Bin: u.bin, Timeout: u.limit(u.bin, took)}), (took*timeoutFactor+slack)*retryFactor; got != want {
		t.Errorf("the shared binary: %v, want %v", got, want)
	}
	// A binary compiled for one mutant started once already; its second
	// run gets the shared binary's limit.
	if got, want := u.retryLimit(gotool.Run{Bin: "one.test", Timeout: u.limit("one.test", took)}), (took*timeoutFactor+slack)*retryFactor; got != want {
		t.Errorf("a binary of one mutant: %v, want %v", got, want)
	}
}

// TestRepeatStartsWithTheLimitTheFirstRunNeeded: a kill whose first run
// finished only with the longer time limit repeats with that limit at once,
// instead of waiting out the shorter one again.
func TestRepeatStartsWithTheLimitTheFirstRunNeeded(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// The first run's limit leaves the shell time to start and log the
	// run: on a busy macOS runner it once took more than 300ms to.
	bin := mutantScript(t, `"1 "*TestA*) sleep 2; `+failing("TestA")+";;")
	u := scriptUnit(bin, []string{"TestA"})
	r := newRunner(Options{}, "", 1)
	r.slowedByLoad = func(gotool.Result, time.Duration) bool { return true }
	run := gotool.Run{Bin: bin, Dir: filepath.Dir(bin), Env: []string{schemata.EnvActive + "=1"}, Args: gotool.Selection{Only: []string{"TestA"}}.Args(), Timeout: time.Second}
	res, err := r.mutantRun(context.Background(), u, run, share, job{site: -1, m: mutant.Mutant{ID: 1}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed || res.TimedOut || !slices.Equal(res.Failed, []string{"TestA"}) {
		t.Errorf("passed %t, timed out %t, failed %v; want TestA failed in time", res.Passed, res.TimedOut, res.Failed)
	}
	// The first run times out and runs again with the longer limit; the
	// repeat starts with it.
	if runs := runLines(t, bin); len(runs) != 3 || r.retried.Load() != 1 {
		t.Errorf("%d runs, %d retried after the clock; want 3 runs and 1 retry: %q", len(runs), r.retried.Load(), runs)
	}
}

// TestRunJudgesEachMutantAlone: two mutants that cancel each other out pass
// the whole suite together, which only --whole-suite runs for them, as no
// test starts a process. Mutants used to run the suite in groups, and a
// group that passed let both live though the suite kills each alone.
func TestRunJudgesEachMutantAlone(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "cancel")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Observer: &progress, WholeSuite: true})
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

// record keeps what an Observer is told: the notes, the starts and the IDs
// of the mutants that finished, in order.
type record struct {
	notes
	starts []Start
	ids    []int
}

func (r *record) Started(s Start)             { r.starts = append(r.starts, s) }
func (r *record) Warned(string, string)       {}
func (r *record) Finished(_ string, m Mutant) { r.ids = append(r.ids, m.ID) }

func TestStartOrderPutsTheMostMutantsFirst(t *testing.T) {
	t.Parallel()
	site := func(n int) []mutant.Site { return []mutant.Site{{Mutants: make([]mutant.Mutant, n)}} }
	// Packages with as many mutants keep their order.
	got := startOrder([][]mutant.Site{site(1), site(3), site(2), nil, site(3)})
	if want := []int{1, 4, 2, 0, 3}; !slices.Equal(got, want) {
		t.Errorf("startOrder = %v, want %v", got, want)
	}
}

func TestCollect(t *testing.T) {
	t.Parallel()
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	boom := errors.New("boom")
	pkgs := []load.Package{{ImportPath: "a"}, {ImportPath: "b"}, {ImportPath: "c"}}
	done := []Package{{ImportPath: "a"}, {ImportPath: "b"}, {ImportPath: "c"}}
	cases := []struct {
		name     string
		ctx      context.Context
		errs     []error
		finished []bool
		results  []string
		failures []string
	}{
		{"an unfinished package is left out", context.Background(), []error{nil, nil, nil}, []bool{true, false, true}, []string{"a", "c"}, nil},
		{"a failed package is reported and left out", context.Background(), []error{nil, boom, nil}, []bool{true, true, true}, []string{"a", "c"}, []string{"b: boom"}},
		{"a package whose verified mutants disagree is reported with its result", context.Background(), []error{nil, &mismatchError{checked: 1}, nil}, []bool{true, true, true}, []string{"a", "b", "c"}, []string{"b: 0 of 1 verified mutants disagree with a separate build:"}},
		{"a package the end of ctx stopped is left out without a failure", canceled, []error{nil, context.Canceled, nil}, []bool{true, true, true}, []string{"a", "c"}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			results, failures := collect(c.ctx, pkgs, done, c.errs, c.finished)
			var got, gotFailures []string
			for _, p := range results {
				got = append(got, p.ImportPath)
			}
			for _, err := range failures {
				gotFailures = append(gotFailures, err.Error())
			}
			if !slices.Equal(got, c.results) || !slices.Equal(gotFailures, c.failures) {
				t.Errorf("collect = %v, %q; want %v, %q", got, gotFailures, c.results, c.failures)
			}
		})
	}
}

func TestShardDropsASiteWithNoMutantInTheShard(t *testing.T) {
	t.Parallel()
	m := func(id int) mutant.Mutant { return mutant.Mutant{ID: id} }
	sites := []mutant.Site{
		{Line: 1, Mutants: []mutant.Mutant{m(1), m(2)}},
		{Line: 2, Mutants: []mutant.Mutant{m(3)}},
		{Line: 3, Mutants: []mutant.Mutant{m(4)}},
	}
	// Each of two shards takes every second mutant, and which shard starts
	// follows from the import path.
	var parts []string
	for k := 1; k <= 2; k++ {
		r := newRunner(Options{Shard: Shard{Index: k, Count: 2}}, "", 1)
		var got []string
		for _, s := range r.shard(sites, "example.com/p") {
			for _, m := range s.Mutants {
				got = append(got, fmt.Sprintf("line %d mutant %d", s.Line, m.ID))
			}
			if len(s.Mutants) == 0 {
				got = append(got, fmt.Sprintf("line %d without mutants", s.Line))
			}
		}
		parts = append(parts, strings.Join(got, ", "))
	}
	slices.Sort(parts)
	if want := []string{"line 1 mutant 1, line 2 mutant 3", "line 1 mutant 2, line 3 mutant 4"}; !slices.Equal(parts, want) {
		t.Errorf("shards = %q, want %q", parts, want)
	}
}

// TestShardOfAPackageIgnoresTheOtherPackages: the mutants of a package fall
// in the same shards whatever the packages before it hold, so a mutant
// added there leaves the cached results of this one in place.
func TestShardOfAPackageIgnoresTheOtherPackages(t *testing.T) {
	t.Parallel()
	sites := func(n int) []mutant.Site {
		out := make([]mutant.Site, n)
		for i := range out {
			out[i] = mutant.Site{Line: i + 1, Mutants: []mutant.Mutant{{ID: i + 1}}}
		}
		return out
	}
	lines := func(before int) []int {
		r := newRunner(Options{Shard: Shard{Index: 1, Count: 3}}, "", 1)
		r.shard(sites(before), "example.com/a")
		var got []int
		for _, s := range r.shard(sites(7), "example.com/b") {
			got = append(got, s.Line)
		}
		return got
	}
	if three, four := lines(3), lines(4); !slices.Equal(three, four) || len(three) < 2 {
		t.Errorf("the shard of b holds lines %v after 3 mutants of a and %v after 4", three, four)
	}
	// Small packages do not all start in the same shard.
	starts := map[int]bool{}
	for i := range 40 {
		for k := 1; k <= 3; k++ {
			r := newRunner(Options{Shard: Shard{Index: k, Count: 3}}, "", 1)
			if len(r.shard(sites(1), fmt.Sprintf("example.com/p%d", i))) == 1 {
				starts[k] = true
			}
		}
	}
	if len(starts) != 3 {
		t.Errorf("packages of one mutant start in shards %v, want all three", starts)
	}
}

func TestMarkFallbackMovesTheSitesOnEachNamedLine(t *testing.T) {
	t.Parallel()
	// Line 2 of each file starts at byte 10 and holds a site at bytes 18-19.
	src := []byte("package p\nvar a = 1\nvar b = 2\n")
	u := &unit{
		lines:    lineStarts(map[string][]byte{"/m/p.go": src, "/m/q.go": src}),
		original: map[string]string{},
		sites: []mutant.Site{
			{File: "/m/p.go", Start: 18, End: 19},
			{File: "/m/q.go", Start: 18, End: 19},
			{File: "/m/p.go", Start: 28, End: 29},
			{File: "/m/p.go", Start: 18, End: 19, Fallback: true},
		},
	}
	n := markFallback(u, []gotool.CompileError{{File: "/m/p.go", Line: 2}, {File: "/m/q.go", Line: 2}})
	var fallback []bool
	for _, s := range u.sites {
		fallback = append(fallback, s.Fallback)
	}
	if want := []bool{true, true, false, true}; n != 2 || !slices.Equal(fallback, want) {
		t.Errorf("moved %d sites, fallback %v; want 2 moved, fallback %v", n, fallback, want)
	}
}

func TestLineAt(t *testing.T) {
	t.Parallel()
	starts := lineStarts(map[string][]byte{"p.go": []byte("ab\ncd\n")})["p.go"]
	if want := []int{0, 3, 6}; !slices.Equal(starts, want) {
		t.Fatalf("lineStarts = %v, want %v", starts, want)
	}
	cases := []struct{ offset, line int }{{0, 1}, {2, 1}, {3, 2}, {5, 2}, {6, 3}}
	for _, c := range cases {
		if got := lineAt(starts, c.offset); got != c.line {
			t.Errorf("lineAt(%d) = %d, want %d", c.offset, got, c.line)
		}
	}
}

func TestFailedByTests(t *testing.T) {
	t.Parallel()
	failed := []string{"TestA"}
	cases := []struct {
		name string
		res  gotool.Result
		want bool
	}{
		{"a test failed", gotool.Result{ExitCode: 1, Failed: failed}, true},
		{"the run passed", gotool.Result{Passed: true, Failed: failed}, false},
		{"the clock stopped the run", gotool.Result{TimedOut: true, Failed: failed}, false},
		{"the memory limit stopped the run", gotool.Result{OutOfMemory: true, Failed: failed}, false},
		{"the run failed without naming a test", gotool.Result{ExitCode: 2}, false},
		{"the run count stopped an endless loop", gotool.Result{ExitCode: schemata.ExitEndless, Failed: failed}, false},
		{"the binary stopped itself for its memory", gotool.Result{ExitCode: schemata.ExitMemory, Failed: failed}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := failedByTests(c.res); got != c.want {
				t.Errorf("failedByTests(%+v) = %t, want %t", c.res, got, c.want)
			}
		})
	}
}

func TestStopped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		res  gotool.Result
		want bool
	}{
		{"a run that failed", gotool.Result{ExitCode: 1}, false},
		{"a run that passed", gotool.Result{Passed: true}, false},
		{"the clock", gotool.Result{TimedOut: true}, true},
		{"the memory limit", gotool.Result{OutOfMemory: true}, true},
		{"the run count", gotool.Result{ExitCode: schemata.ExitEndless}, true},
		{"the binary's own memory guard", gotool.Result{ExitCode: schemata.ExitMemory}, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := stopped(c.res); got != c.want {
				t.Errorf("stopped(%+v) = %t, want %t", c.res, got, c.want)
			}
		})
	}
}

func TestOnlyUnsure(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		covering []int
		apart    []int
		starters []int
		failed   []string
		site     int
		want     bool
	}{
		{"a test that reaches the site is sure", []int{0, 1}, nil, nil, []string{"TestA"}, 0, false},
		{"the first test, which does not reach the site, is unsure", []int{1}, nil, nil, []string{"TestA"}, 0, true},
		{"the first test set apart is unsure", []int{0, 1}, []int{0}, nil, []string{"TestA"}, 0, true},
		{"a flaky test is unsure", []int{0, 1, 2}, nil, nil, []string{"TestC"}, 0, true},
		{"a sure test among unsure ones makes the failure sure", []int{0, 1, 2}, nil, nil, []string{"TestB", "TestC"}, 0, false},
		{"a test the package does not list is sure", nil, nil, nil, []string{"TestX"}, 0, false},
		{"without a site every test reaches it", nil, nil, nil, []string{"TestA"}, -1, false},
		{"a test that starts a process holding the package is sure", []int{1}, nil, []int{0}, []string{"TestA"}, 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB", "TestC"}, covering: [][]int{c.covering}, apart: c.apart, starters: c.starters, flaky: []string{"TestC"}}
			if got := u.onlyUnsure(gotool.Result{ExitCode: 1, Failed: c.failed}, c.site); got != c.want {
				t.Errorf("onlyUnsure(%v) = %t, want %t", c.failed, got, c.want)
			}
		})
	}
	u := &unit{tests: []string{"TestA"}, covering: [][]int{nil}}
	if u.onlyUnsure(gotool.Result{TimedOut: true, Failed: []string{"TestA"}}, 0) {
		t.Error("a run the clock stopped counted as failed by unsure tests")
	}
}

func TestPickSpreadsTheVerifiedMutants(t *testing.T) {
	t.Parallel()
	// Ten jobs on ten sites; the site of job 4 compiles one mutant at a
	// time, so it is never picked.
	sites := make([]mutant.Site, 10)
	sites[4].Fallback = true
	jobs := make([]job, 10)
	for i := range jobs {
		jobs[i].site = i
	}
	cases := []struct {
		verify int
		want   []int
	}{
		{0, nil},
		{3, []int{0, 3, 7}},
		{9, []int{0, 1, 2, 3, 5, 6, 7, 8, 9}},
		{12, []int{0, 1, 2, 3, 5, 6, 7, 8, 9}},
	}
	for _, c := range cases {
		r := newRunner(Options{Verify: c.verify}, "", 1)
		if got := r.pick(&unit{sites: sites}, jobs); !slices.Equal(got, c.want) {
			t.Errorf("pick with --verify %d = %v, want %v", c.verify, got, c.want)
		}
	}
}

func TestApartFor(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		opts  Options
		apart []int
		want  []int
	}{
		{"no test is set apart", Options{}, nil, nil},
		{"every colliding test runs for the whole suite", Options{}, []int{1, 2}, []int{1, 2}},
		{"--covering-only keeps those that cover the site", Options{SkipSuite: true}, []int{1, 2}, []int{1}},
		{"--matrix sets nothing apart", Options{Matrix: true}, []int{1, 2}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{apart: c.apart, covering: [][]int{{0, 1}}, wholeSuite: !c.opts.SkipSuite}
			if got := newRunner(c.opts, "", 1).apartFor(u, job{site: 0}); !slices.Equal(got, c.want) {
				t.Errorf("apartFor = %v, want %v", got, c.want)
			}
		})
	}
}

func TestNamesAddsTheTimesOfTheTests(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC"}, duration: []time.Duration{time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond}}
	names, took := u.names([]int{2, 0})
	if want := []string{"TestC", "TestA"}; !slices.Equal(names, want) || took != 5*time.Millisecond {
		t.Errorf("names = %v, %v; want %v, 5ms", names, took, want)
	}
}

func TestHitLimit(t *testing.T) {
	t.Parallel()
	cases := []struct{ runs, want int64 }{{0, 1_000_000}, {10_000, 1_000_000}, {20_000, 2_000_000}}
	for _, c := range cases {
		if got := hitLimit(c.runs); got != c.want {
			t.Errorf("hitLimit(%d) = %d, want %d", c.runs, got, c.want)
		}
	}
}

func TestRaiseHitLimit(t *testing.T) {
	t.Parallel()
	limit := schemata.EnvHitLimit + "="
	cases := []struct {
		name string
		env  []string
		want []string
	}{
		{"the run count is multiplied", []string{"A=1", limit + "5"}, []string{"A=1", limit + "50"}},
		{"a count that is not a number stays", []string{limit + "many"}, []string{limit + "many"}},
		{"a negative count stays", []string{limit + "-5"}, []string{limit + "-5"}},
		{"no count", []string{"A=1"}, []string{"A=1"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := raiseHitLimit(c.env, 10); !slices.Equal(got, c.want) {
				t.Errorf("raiseHitLimit(%q) = %q, want %q", c.env, got, c.want)
			}
		})
	}
}

func TestParallelReturnsTheErrorOfTheLastItem(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	err := parallel(context.Background(), 2, 3, func(_, i int) error {
		if i == 2 {
			return boom
		}
		return nil
	})
	if !errors.Is(err, boom) {
		t.Errorf("parallel = %v, want %v", err, boom)
	}
}

func TestScheduleWithoutJobsEnds(t *testing.T) {
	t.Parallel()
	s := &schedule{r: newRunner(Options{Workers: 2}, "", 1), u: &unit{}}
	if err := s.run(context.Background()); err != nil {
		t.Errorf("run = %v, want nil", err)
	}
}

func TestSiteRunsCountsTheLoopBody(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator)+"m", "p")
	lines, err := coverage.Parse([]byte("mode: count\nexample.com/p/p.go:3.10,3.20 1 5\nexample.com/p/p.go:3.21,5.2 1 40\n"), "example.com/p", dir)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "p.go")
	cases := []struct {
		name string
		site mutant.Site
		want int64
	}{
		{"a statement runs as its block", mutant.Site{File: file, Line: 3, Column: 12}, 5},
		// The condition of a for loop runs once per entry and once per
		// iteration of the body.
		{"a loop condition runs with its body", mutant.Site{File: file, Line: 3, Column: 12, Body: [4]int{3, 21, 5, 2}}, 45},
	}
	for _, c := range cases {
		if got := siteRuns(lines, &c.site); got != c.want {
			t.Errorf("%s: siteRuns = %d, want %d", c.name, got, c.want)
		}
	}
}

func TestRunnersAllowShareRunsPerWorker(t *testing.T) {
	t.Parallel()
	cases := []struct{ workers, want int }{{0, 1}, {1, 1}, {2, 2 * share}, {4, 4 * share}}
	for _, c := range cases {
		if got := newRunner(Options{Workers: c.workers}, "", 1).runners(); got != c.want {
			t.Errorf("runners with %d workers = %d, want %d", c.workers, got, c.want)
		}
	}
}

// scriptUnit returns a unit of the package example.com/p in dir whose
// shared and coverage binary is bin, with the named tests, each of which
// took a millisecond without a mutant, a whole suite of a second, and one
// site per covering list.
func scriptUnit(bin string, tests []string, covering ...[]int) *unit {
	u := &unit{
		pkg: &load.Package{ImportPath: "example.com/p", Dir: filepath.Dir(bin)}, bin: bin, coverBin: bin,
		tests: tests, duration: make([]time.Duration, len(tests)), took: make([]time.Duration, len(tests)), cpu: make([]time.Duration, len(tests)),
		collides: make([]bool, len(tests)), excluded: make([]bool, len(tests)),
		sites: make([]mutant.Site, len(covering)), covering: covering, reach: make([]bool, len(covering)), runs: make([]int64, len(covering)),
		full: time.Second, wholeSuite: true,
	}
	for i := range u.duration {
		u.duration[i] = time.Millisecond
	}
	return u
}

// failing is the shell code with which a test script reports that test
// failed and exits.
func failing(test string) string {
	return `echo "--- FAIL: ` + test + ` (0.00s)"; echo FAIL; exit 1`
}

// mutantScript returns a test binary that logs each run, as the active
// mutant and the arguments, to the file runs beside it and then runs the
// shell case clauses of rules on that line; a run no clause ends passes.
func mutantScript(t *testing.T, rules string) string {
	t.Helper()
	return writeScript(t, `line="${GOMAGI_ACTIVE:-0} $*"; echo "$line" >> "$(dirname "$0")/runs"
case "$line" in
`+rules+`
esac
echo PASS`)
}

// runLines returns the runs a script of mutantScript logged.
func runLines(t *testing.T, bin string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(filepath.Dir(bin), "runs")) // #nosec G304 -- the file is in this test's temporary directory.
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSpace(string(b)), "\n")
}

// TestCoveringDecidesWithAsFewRunsAsItCan: a kill that the failing test
// repeats alone stands at once. One that only several covering tests in one
// process repeat stands when they pass together without the mutant, which
// takes one run; only when they fail together do they run one at a time.
func TestCoveringDecidesWithAsFewRunsAsItCan(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// The mutant is 1; runs without it see 0. TestA fails with the mutant;
	// TestB fails beside TestA, without the mutant or whatever runs.
	killsA := `"1 "*TestA*) ` + failing("TestA") + ";;"
	together := `*TestA*TestB*|*TestB*TestA*) ` + failing("TestB") + ";;"
	togetherAlone := `"0 "*TestA*TestB*|"0 "*TestB*TestA*) ` + failing("TestB") + ";;"
	// TestA fails with the mutant only after TestB, so a run of TestA alone
	// does not repeat the kill.
	killsAAfterB := `"1 "*TestA*TestB*|"1 "*TestB*TestA*) ` + failing("TestA") + ";;"
	cases := []struct {
		name     string
		rules    string
		g        []int
		decided  bool
		status   Status
		killedBy []string
		runs     int
	}{
		{"a kill that the failing test repeats alone stands at once", killsA, []int{0, 1}, true, Killed, []string{"TestA"}, 2},
		{"a kill by tests that pass together stands", killsAAfterB, []int{0, 1}, true, Killed, []string{"TestA"}, 4},
		{"a kill that the failing test repeats alone stands though the tests fail together", togetherAlone + "\n" + killsA, []int{0, 1}, true, Killed, []string{"TestA"}, 2},
		{"a kill only tests that fail together repeat runs them one at a time", togetherAlone + "\n" + killsAAfterB, []int{0, 1}, false, Lived, nil, 6},
		{"a kill only tests that fail together made decides nothing", together, []int{0, 1}, false, Lived, nil, 6},
		{"a single test that kills decides at once", killsA, []int{0}, true, Killed, []string{"TestA"}, 2},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = mutantScript(t, c.rules)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB"})
			res := Mutant{ID: 1, Status: Lived}
			decided, err := newRunner(Options{}, "", 1).covering(context.Background(), u, &res, c.g, u.bin, []string{schemata.EnvActive + "=1"})
			if err != nil {
				t.Fatal(err)
			}
			runs := runLines(t, u.bin)
			if decided != c.decided || res.Status != c.status || !slices.Equal(res.KilledBy, c.killedBy) || len(runs) != c.runs {
				t.Errorf("decided %t, %s by %v after %d runs %q; want decided %t, %s by %v after %d runs",
					decided, res.Status, res.KilledBy, len(runs), runs, c.decided, c.status, c.killedBy, c.runs)
			}
		})
	}
}

// TestCoveringWithMatrixNamesEveryTestThatKills: with --matrix, tests that
// fail together without the mutant run one at a time, and every one that
// kills is named.
func TestCoveringWithMatrixNamesEveryTestThatKills(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	u := scriptUnit(mutantScript(t, `"1 "*TestA*TestB*) echo "--- FAIL: TestA (0.00s)"; `+failing("TestB")+`;;
"0 "*TestA*TestB*) `+failing("TestB")+`;;
"1 "*TestA*) `+failing("TestA")+`;;
"1 "*TestB*) `+failing("TestB")+";;"), []string{"TestA", "TestB"})
	res := Mutant{ID: 1, Status: Lived}
	decided, err := newRunner(Options{Matrix: true}, "", 1).covering(context.Background(), u, &res, []int{0, 1}, u.bin, []string{schemata.EnvActive + "=1"})
	if err != nil {
		t.Fatal(err)
	}
	if runs := runLines(t, u.bin); !decided || res.Status != Killed || !slices.Equal(res.KilledBy, []string{"TestA", "TestB"}) || len(runs) != 7 {
		t.Errorf("decided %t, %s by %v after runs %q; want decided, KILLED by [TestA TestB] after 7 runs", decided, res.Status, res.KilledBy, runs)
	}
}

// TestCheckLeavesSlowCoveringTestsToTheSuite: when the covering tests still
// to run take as long as half the suite, the suite runs them instead.
func TestCheckLeavesSlowCoveringTestsToTheSuite(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name   string
		full   time.Duration
		runs   int
		jumped bool
	}{
		{"a slow last test is left to the suite", 150 * time.Millisecond, 2, true},
		{"tests far shorter than the suite all run", 10 * time.Second, 3, false},
	}
	bins := make([]string, len(cases))
	for i := range cases {
		bins[i] = mutantScript(t, "")
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB", "TestC"}, []int{0, 1, 2})
			u.duration[2], u.full = 100*time.Millisecond, c.full
			res, open, jumped, err := newRunner(Options{}, "", 1).check(context.Background(), u, job{site: 0, m: mutant.Mutant{ID: 1}}, Mutant{ID: 1, Status: Lived}, u.bin, nil)
			if err != nil {
				t.Fatal(err)
			}
			if runs := runLines(t, u.bin); res.Status != Lived || !open || jumped != c.jumped || len(runs) != c.runs {
				t.Errorf("%s, open %t, jumped %t after runs %q; want LIVED, open, jumped %t after %d runs", res.Status, open, jumped, runs, c.jumped, c.runs)
			}
		})
	}
}

// TestEvaluateRunsTheSuiteOnlyForAMutantTheCoveringTestsLetLive: a kill by
// a covering test ends the mutant; one they let live meets the suite, and
// is SuiteOnly when the suite kills it though no test that left covering
// tests to it did so.
func TestEvaluateRunsTheSuiteOnlyForAMutantTheCoveringTestsLetLive(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// The whole suite runs with -test.failfast and no -test.run.
	const suite = `"1 -test.count=1 -test.paniconexit0 -test.failfast"`
	cases := []struct {
		name      string
		rules     string
		status    Status
		killedBy  []string
		suiteOnly bool
		runs      int
	}{
		{"a covering test that kills ends the mutant", `"1 "*TestA*) ` + failing("TestA") + ";;", Killed, []string{"TestA"}, false, 2},
		{"a mutant the suite lets live lives", "", Lived, nil, false, 2},
		// TestB does not cover the site, so its kill repeats twice.
		// TestB never reaches the site, so its kill runs it once more
		// without the mutant.
		{"a kill only the suite makes is the suite's", suite + `|"1 "*TestB*) ` + failing("TestB") + ";;", Killed, []string{"TestB"}, true, 5},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = mutantScript(t, c.rules)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB"}, []int{0})
			j := job{site: 0, m: mutant.Mutant{ID: 1}}
			res, err := newRunner(Options{}, "", 1).evaluate(context.Background(), u, j, Mutant{ID: 1, Status: Lived}, u.bin, []string{schemata.EnvActive + "=1"})
			if err != nil {
				t.Fatal(err)
			}
			runs := runLines(t, u.bin)
			if res.Status != c.status || !slices.Equal(res.KilledBy, c.killedBy) || res.SuiteOnly != c.suiteOnly || len(runs) != c.runs {
				t.Errorf("%s by %v, suite only %t after runs %q; want %s by %v, suite only %t after %d runs",
					res.Status, res.KilledBy, res.SuiteOnly, runs, c.status, c.killedBy, c.suiteOnly, c.runs)
			}
		})
	}
}

// TestConfirmTellsWhetherAKillIsTheSuites: a kill by the suite is the
// suite's own unless check left covering tests to it and one of those
// killed.
func TestConfirmTellsWhetherAKillIsTheSuites(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name      string
		killer    string
		jumped    bool
		suiteOnly bool
	}{
		{"a kill by a covering test the suite ran on its own", "TestA", false, true},
		{"a kill by a covering test left to the suite", "TestA", true, false},
		{"a kill by a test that does not cover the site", "TestB", true, true},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = mutantScript(t, `"1 "*) `+failing(c.killer)+";;")
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB"}, []int{0})
			j := job{site: 0, m: mutant.Mutant{ID: 1}}
			res, err := newRunner(Options{}, "", 1).confirm(context.Background(), u, j, Mutant{ID: 1, Status: Lived}, u.bin, []string{schemata.EnvActive + "=1"}, c.jumped)
			if err != nil {
				t.Fatal(err)
			}
			if res.Status != Killed || res.SuiteOnly != c.suiteOnly {
				t.Errorf("%s, suite only %t; want KILLED, suite only %t", res.Status, res.SuiteOnly, c.suiteOnly)
			}
		})
	}
}

// TestMutateReportsEachMutantOnce: the observer hears of a mutant from the
// cache before the others run, of a mutant its covering tests decided as
// soon as they did, and of one that settle runs again after that, but not
// of a mutant that needs no run.
func TestMutateReportsEachMutantOnce(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	// Mutant 1 fails TestA; mutant 2 fails TestB, which is set apart and
	// runs only in the whole suite of settle.
	bin := mutantScript(t, `"1 "*) `+failing("TestA")+`;;
"2 "*-test.skip*) ;;
"2 "*TestB*|"2 -test.count=1 -test.paniconexit0 -test.failfast") `+failing("TestB")+";;")
	u := scriptUnit(bin, []string{"TestA", "TestB"}, []int{0}, []int{0}, []int{0}, nil, nil)
	for i, m := range []mutant.Mutant{{ID: 1}, {ID: 2}, {ID: 3}, {ID: 4}, {ID: 5, NotViable: true}} {
		u.sites[i].Mutants = []mutant.Mutant{m}
	}
	u.apart = []int{1}
	u.reuse = map[int]Mutant{3: {ID: 3, Status: Killed}}
	var progress record
	got, err := newRunner(Options{Observer: &progress}, "", 1).mutate(context.Background(), u)
	if err != nil {
		t.Fatal(err)
	}
	var statuses []Status
	for _, m := range got {
		statuses = append(statuses, m.Status)
	}
	if want := []Status{Killed, Killed, Killed, NotCovered, NotViable}; !slices.Equal(statuses, want) {
		t.Errorf("statuses %v, want %v", statuses, want)
	}
	if want := []int{3, 1, 2}; !slices.Equal(progress.ids, want) {
		t.Errorf("the observer heard of mutants %v, want %v", progress.ids, want)
	}
}

// TestDoReportsAMutantTheCoveringTestsDecide: with --covering-only the
// covering tests decide every mutant, and the observer hears of it at once.
func TestDoReportsAMutantTheCoveringTestsDecide(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	u := scriptUnit(mutantScript(t, ""), []string{"TestA"}, []int{0})
	u.sites[0].Mutants = []mutant.Mutant{{ID: 1}}
	u.wholeSuite = false
	var progress record
	s := &schedule{r: newRunner(Options{SkipSuite: true, Observer: &progress}, "", 1), u: u, jobs: []job{{site: 0, m: mutant.Mutant{ID: 1}}}, out: make([]Mutant, 1), jumped: make([]bool, 1), reported: make([]bool, 1)}
	if err := s.run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s.out[0].Status != Lived || !s.reported[0] || !slices.Equal(progress.ids, []int{1}) {
		t.Errorf("%s, reported %t, observer heard of %v; want LIVED, reported, [1]", s.out[0].Status, s.reported[0], progress.ids)
	}
}

// TestSettleRunsTheTestsSetApart: a mutant the other tests let live meets
// the colliding tests in the whole suite, and a kill by a test that does
// not cover its site is the suite's.
func TestSettleRunsTheTestsSetApart(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name      string
		killer    string
		suiteOnly bool
	}{
		{"a kill by the covering test", "TestA", false},
		{"a kill by a test that does not cover the site", "TestB", true},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = mutantScript(t, `"1 "*) `+failing(c.killer)+";;")
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB"}, []int{0})
			u.apart = []int{1}
			res := Mutant{ID: 1, Status: Lived}
			if err := newRunner(Options{}, "", 1).settle(context.Background(), u, job{site: 0, m: mutant.Mutant{ID: 1}}, &res, false); err != nil {
				t.Fatal(err)
			}
			if res.Status != Killed || res.SuiteOnly != c.suiteOnly {
				t.Errorf("%s, suite only %t; want KILLED, suite only %t", res.Status, res.SuiteOnly, c.suiteOnly)
			}
		})
	}
}

// TestCollideFindsTestsThatFailBesideACopyOfTheSuite runs two copies of a
// script suite side by side.
func TestCollideFindsTestsThatFailBesideACopyOfTheSuite(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name     string
		script   string
		collides []bool
		note     string
	}{
		{"a suite that passes beside its copy", "echo PASS", []bool{false, false}, ""},
		{"a named test collides", failing("TestB"), []bool{false, true}, "example.com/p: TestB failed beside a copy of the suite and passed alone; the runs that include it run one at a time"},
		// The first copy takes the directory and fails without naming a
		// test; the second passes.
		{
			"a copy that fails without a name makes every test collide", `mkdir "$(dirname "$0")/taken" 2>/dev/null && exit 1; exit 0`,
			[]bool{true, true},
			"example.com/p: the suite failed beside a copy of itself and passed alone; its mutants run one at a time",
		},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = writeScript(t, c.script)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var progress notes
			u := scriptUnit(bins[i], []string{"TestA", "TestB"})
			if err := newRunner(Options{Workers: 2, Observer: &progress}, "", 1).collide(context.Background(), u, collision{}); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(u.collides, c.collides) || progress.String() != c.note {
				t.Errorf("collides %v, notes %q; want %v, %q", u.collides, progress.String(), c.collides, c.note)
			}
		})
	}
}

// TestWithCopyRunsTheCopyBesideTheSuite: the copy starts while the first
// run of the suite still holds a lock, so one of the two fails. Which one
// depends on how fast each process starts; a suite that ends before the
// copy would start is left to collide, which
// TestCollideFindsTestsThatFailBesideACopyOfTheSuite covers.
func TestWithCopyRunsTheCopyBesideTheSuite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	bin := writeScript(t, `lock="$(dirname "$0")/lock"; mkdir "$lock" 2>/dev/null || { echo "--- FAIL: TestB"; exit 1; }; sleep 1; rmdir "$lock"; echo PASS`)
	t.Parallel()
	u := scriptUnit(bin, []string{"TestA", "TestB"})
	r := newRunner(Options{Workers: 2}, "", 1)
	var copied collision
	full, err := r.withCopy(context.Background(), u, gotool.Run{Bin: bin, Dir: u.pkg.Dir, Timeout: time.Minute}, &copied)
	if err != nil || copied.err != nil {
		t.Fatal(err, copied.err)
	}
	if !copied.overlapped {
		t.Fatal("the copy did not start while the suite ran")
	}
	if full.Passed == copied.res.Passed {
		t.Errorf("suite passed %v (failed %v), copy passed %v (failed %v); want one of them to fail", full.Passed, full.Failed, copied.res.Passed, copied.res.Failed)
	}
}

func TestCheckApartKeepsTheTestsApartWhileTheSuitePassesWithoutThem(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name   string
		script string
		apart  []int
		note   string
	}{
		{"the suite passes without them", "echo PASS", []int{1}, ""},
		{"the suite fails without them", failing("TestA"), nil, "example.com/p: the suite fails without TestB; it runs whole, one run at a time"},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = writeScript(t, c.script)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var progress notes
			u := scriptUnit(bins[i], []string{"TestA", "TestB"})
			u.apart = []int{1}
			if err := newRunner(Options{Observer: &progress}, "", 1).checkApart(context.Background(), u); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(u.apart, c.apart) || progress.String() != c.note {
				t.Errorf("apart %v, notes %q; want %v, %q", u.apart, progress.String(), c.apart, c.note)
			}
		})
	}
}

// coverScript returns a coverage binary that writes a profile in which line
// 3 of p.go ran seven times and then ends as outcome says: PASS, SKIP or
// FAIL for TestA.
func coverScript(t *testing.T, outcome string) string {
	t.Helper()
	return writeScript(t, `while [ $# -gt 0 ]; do [ "$1" = -test.coverprofile ] && profile=$2; shift; done
printf 'mode: count\nexample.com/p/p.go:3.1,3.20 1 7\n' > "$profile"
echo "--- `+outcome+`: TestA (0.00s)"; [ `+outcome+` != FAIL ]`)
}

// TestCoverRecordsWhatATestReaches: a test that passes beside other
// processes covers what it reached; one that skipped or failed there is
// left for a run alone, where a skip still counts and a failure excludes
// the test.
func TestCoverRecordsWhatATestReaches(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name     string
		outcome  string
		alone    bool
		clean    bool
		covering []int
		runs     int64
		skipped  bool
		excluded bool
	}{
		{"a test that passes beside others", "PASS", false, true, []int{0, 1}, 14, false, false},
		{"a test that skips beside others is left for later", "SKIP", false, false, nil, 0, false, false},
		{"a test that skips alone still covers", "SKIP", true, false, []int{0, 1}, 14, true, false},
		{"a test that fails alone is excluded", "FAIL", true, false, nil, 0, false, true},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = coverScript(t, c.outcome)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit(bins[i], []string{"TestA", "TestB"}, nil)
			u.work = t.TempDir()
			u.sites[0] = mutant.Site{File: filepath.Join(u.pkg.Dir, "p.go"), Line: 3, Column: 5}
			r := newRunner(Options{}, "", 1)
			var mu sync.Mutex
			for test := range u.tests {
				clean, err := r.cover(context.Background(), u, test, t.TempDir(), &mu, c.alone)
				if err != nil {
					t.Fatal(err)
				}
				if clean != c.clean {
					t.Errorf("%s: clean %t, want %t", u.tests[test], clean, c.clean)
				}
			}
			if !slices.Equal(u.covering[0], c.covering) || u.runs[0] != c.runs || u.skippedAlone != c.skipped || u.excluded[0] != c.excluded {
				t.Errorf("covering %v, runs %d, skipped alone %t, excluded %t; want %v, %d, %t, %t",
					u.covering[0], u.runs[0], u.skippedAlone, u.excluded[0], c.covering, c.runs, c.skipped, c.excluded)
			}
		})
	}
}

// TestCoverAloneFindsTheTestsThatPassAlone: tests that failed or skipped
// beside other processes and pass alone collide with them.
func TestCoverAloneFindsTheTestsThatPassAlone(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	u := scriptUnit(coverScript(t, "PASS"), []string{"TestA", "TestB"}, nil)
	u.work = t.TempDir()
	var progress notes
	if err := newRunner(Options{Observer: &progress}, "", 1).coverAlone(context.Background(), u, []int{1, 0}, t.TempDir(), &sync.Mutex{}); err != nil {
		t.Fatal(err)
	}
	const want = "example.com/p: TestA, TestB failed or skipped beside other test processes and passed alone; the runs that include them run one at a time"
	if !slices.Equal(u.collides, []bool{true, true}) || progress.String() != want {
		t.Errorf("collides %v, notes %q; want both, %q", u.collides, progress.String(), want)
	}
}

// TestReachBySuiteMarksWhatOnlyTheSuiteReaches: when a test failed or
// skipped alone, the whole suite runs once with coverage, and the sites no
// test reached alone that it reaches run their mutants against the suite.
func TestReachBySuiteMarksWhatOnlyTheSuiteReaches(t *testing.T) { //nolint:tparallel // t.Parallel comes after the scripts are written; see TestBaselineRunsAFailingSuiteAgain.
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name      string
		outcome   string
		opts      Options
		excluded  bool
		skipped   bool
		reach     []bool
		runs      []int64
		suiteRuns int
	}{
		{"no test failed or skipped alone", "PASS", Options{}, false, false, []bool{false, true, false}, []int64{0, 7, 0}, 1},
		{"a test failed alone", "PASS", Options{}, true, false, []bool{false, true, false}, []int64{0, 7, 0}, 1},
		{"a test skipped alone", "PASS", Options{}, false, true, []bool{false, true, false}, []int64{0, 7, 0}, 1},
		{"--covering-only runs no suite", "PASS", Options{SkipSuite: true}, true, false, []bool{false, false, false}, []int64{0, 0, 0}, 0},
		{"a suite that fails reaches every site no test reached", "FAIL", Options{}, true, false, []bool{false, true, true}, []int64{0, 0, 0}, 1},
		{"a suite that fails after every test passed alone reaches what it ran", "FAIL", Options{}, false, false, []bool{false, true, false}, []int64{0, 7, 0}, 1},
	}
	bins := make([]string, len(cases))
	for i, c := range cases {
		bins[i] = coverScript(t, c.outcome)
	}
	t.Parallel()
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// Site 0 is covered by TestA, site 1 lies on line 3, which the
			// suite runs, and site 2 on line 9, which it does not.
			u := scriptUnit(bins[i], []string{"TestA"}, []int{0}, nil, nil)
			u.work = t.TempDir()
			file := filepath.Join(u.pkg.Dir, "p.go")
			u.sites[0] = mutant.Site{File: file, Line: 3, Column: 2}
			u.sites[1] = mutant.Site{File: file, Line: 3, Column: 5}
			u.sites[2] = mutant.Site{File: file, Line: 9, Column: 2}
			u.excluded[0], u.skippedAlone = c.excluded, c.skipped
			if err := newRunner(c.opts, "", 1).reachBySuite(context.Background(), u, t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(u.reach, c.reach) || !slices.Equal(u.runs, c.runs) || int(u.starts.Load()) != c.suiteRuns {
				t.Errorf("reach %v, runs %v after %d runs; want %v, %v after %d", u.reach, u.runs, u.starts.Load(), c.reach, c.runs, c.suiteRuns)
			}
		})
	}
}

// TestRunKeepsTheCoveringTestsBesideASiteOnlyTheSuiteReaches: TestB kills
// the mutant of the first call alone. In the suite TestA makes that call
// first, so leaving TestB to the suite, because the suite alone reaches
// another line of the package, would let the mutant live.
func TestRunKeepsTheCoveringTestsBesideASiteOnlyTheSuiteReaches(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "warm")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)+" "+m.To] = m.Status
	}
	if got["12:11 ARITHMETIC_BASE /"] != Killed {
		t.Errorf("x * 2 -> x / 2 is %s, want it killed by TestB alone; all: %v", got["12:11 ARITHMETIC_BASE /"], got)
	}
}

// TestSuiteForASiteOnlyTheSuiteReaches: a survivor at such a site runs the
// whole suite, with the colliding tests set apart and past the tests that
// start a process, while the other survivors of the package keep their
// covering tests.
func TestSuiteForASiteOnlyTheSuiteReaches(t *testing.T) {
	t.Parallel()
	u := scriptUnit("/bin/true", []string{"TestA", "TestB", "TestC"}, []int{0}, nil)
	u.wholeSuite, u.reach, u.starters, u.apart = false, []bool{false, true}, []int{1}, []int{2}
	r := newRunner(Options{}, "", 1)
	for site, whole := range []bool{false, true} {
		if got := u.suiteFor(site); got != whole {
			t.Errorf("suiteFor(%d) = %t, want %t", site, got, whole)
		}
		run, _ := r.suiteRun(u, u.bin, nil, nil, u.suiteFor(site))
		if got := !slices.Contains(run.Args, "-test.run"); got != whole {
			t.Errorf("site %d runs %q, want the whole suite: %t", site, run.Args, whole)
		}
		if got := len(r.apartFor(u, job{site: site})) == 1; got != whole {
			t.Errorf("site %d settles with the colliding test: %t, want %t", site, got, whole)
		}
	}
	// A test found later to reach the site alone, through a command it
	// builds, takes the site back from the suite.
	u.covering[1] = []int{1}
	if u.suiteFor(1) {
		t.Error("a site a test reaches alone still runs the whole suite")
	}
}

// TestReachBySuiteRunsNoSuiteWhenEveryTestReachesEverySite: the suite has
// nothing to add to sites that tests reach alone.
func TestReachBySuiteRunsNoSuiteWhenEveryTestReachesEverySite(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	bin := coverScript(t, "PASS")
	t.Parallel()
	u := scriptUnit(bin, []string{"TestA"}, []int{0}, []int{0})
	u.work = t.TempDir()
	if err := newRunner(Options{}, "", 1).reachBySuite(context.Background(), u, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if n := u.starts.Load(); n != 0 {
		t.Errorf("the suite ran %d times for sites that tests reach alone, want 0", n)
	}
}

// TestRunReachesWhatOnlyALaterTestOfTheSuiteRuns: the second call of a
// function that keeps what it computed runs code that no test reaches
// alone. The suite reaches it, and a test of the suite kills its mutant.
func TestRunReachesWhatOnlyALaterTestOfTheSuiteRuns(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "secondcall")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	for _, m := range pkgs[0].Mutants {
		if m.Status != Killed {
			t.Errorf("%s is %s, want it killed", place(m), m.Status)
		}
	}
}

// TestExecuteTakesAWholeWorkerWhenThePartsAreUnknown: a run of no parts, as
// one whose processor time is unknown, takes a whole worker.
func TestExecuteTakesAWholeWorkerWhenThePartsAreUnknown(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name  string
		parts int
		ends  bool
	}{
		{"a run of one part fits beside the part taken", 1, true},
		{"a run of no parts waits for the whole worker", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{pool: newPool(1)}
			if err := u.pool.acquire(context.Background(), 0, 1); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
			defer cancel()
			_, err := u.execute(ctx, gotool.Run{Bin: "/bin/sh", Dir: t.TempDir(), Args: []string{"-c", "exit 0"}, Timeout: 10 * time.Second}, c.parts, 0)
			if ends := err == nil; ends != c.ends {
				t.Errorf("execute = %v; want it to end %t", err, c.ends)
			}
		})
	}
}

// TestExecuteKeepsTrackOfLostTestLogs: with the cache on, a run that ended
// without its test log makes its mutant run again from the cache, or keeps
// the result out of the cache when no mutant ran and the process ended
// well; a crash reads nothing the whole suite without a mutant did not, and
// a run gomagi or the guard stopped never wrote its log, and says nothing
// about the inputs.
func TestExecuteKeepsTrackOfLostTestLogs(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name   string
		script string
		mutant int
		again  []int
		lost   bool
	}{
		{"a mutant whose run crashed keeps its outcome, as its own behavior failed it", "exit 2", 5, nil, false},
		{"a run without a mutant that crashed keeps the inputs, as the whole suite logged them", "exit 2", 0, nil, false},
		{"a run without a mutant that ended well without its log loses the inputs", "exit 0", 0, nil, true},
		{"a mutant the run count stopped needs no log", "exit 97", 5, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			u := &unit{logInputs: true, work: t.TempDir(), pkg: &load.Package{ModuleDir: dir}}
			if _, err := u.execute(context.Background(), gotool.Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", c.script}, Timeout: 10 * time.Second}, share, c.mutant); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(u.again, c.again) || u.inputsLost != c.lost {
				t.Errorf("again %v, lost %t; want %v, %t", u.again, u.inputsLost, c.again, c.lost)
			}
		})
	}
}

// TestJobsListsTheResultsTakenFromTheCache: a mutant whose separate build
// did not compile is reported as it finishes in a fresh run, so one taken
// from the cache is reported too, while a mutant found not viable when the
// package loaded is reported in neither.
func TestJobsListsTheResultsTakenFromTheCache(t *testing.T) {
	t.Parallel()
	u := &unit{
		sites: []mutant.Site{
			{File: "/m/a.go", Line: 3, Op: token.ADD, Mutants: []mutant.Mutant{{ID: 1, Kind: mutant.ArithmeticBase, From: token.ADD, To: token.SUB, NotViable: true}}},
			{File: "/m/a.go", Line: 4, Op: token.ADD, Fallback: true, Mutants: []mutant.Mutant{{ID: 2, Kind: mutant.ArithmeticBase, From: token.ADD, To: token.SUB}}},
			{File: "/m/a.go", Line: 5, Op: token.ADD, Mutants: []mutant.Mutant{{ID: 3, Kind: mutant.ArithmeticBase, From: token.ADD, To: token.SUB}}},
		},
		covering: [][]int{{0}, {0}, {0}},
		reach:    []bool{false, false, false},
		reuse: map[int]Mutant{
			1: {ID: 1, Status: NotViable},
			2: {ID: 2, Status: NotViable, Rebuilt: true},
		},
	}
	jobs, results, reused := jobs(u)
	if len(jobs) != 1 || jobs[0].m.ID != 3 {
		t.Errorf("jobs %v, want mutant 3 only", jobs)
	}
	if len(results) != 2 {
		t.Errorf("%d results, want 2", len(results))
	}
	if len(reused) != 1 || reused[0].ID != 2 {
		t.Errorf("reused %v, want mutant 2 only", reused)
	}
}

// TestNameCoveringTests: every mutant that ran names the tests whose
// coverage reaches its line, sorted, whether it ran now or came from the
// cache; a mutant that did not run names none.
func TestNameCoveringTests(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests: []string{"TestB", "TestA", "TestC"},
		sites: []mutant.Site{
			{Mutants: []mutant.Mutant{{ID: 1}, {ID: 2}}},
			{Mutants: []mutant.Mutant{{ID: 3}}},
			{Mutants: []mutant.Mutant{{ID: 4}}},
		},
		covering: [][]int{{0, 1}, {}, {2}},
	}
	results := []Mutant{
		{ID: 1, Status: Lived},
		{ID: 2, Status: Killed},
		{ID: 3, Status: NotCovered},
		{ID: 4, Status: NotViable},
	}
	nameCoveringTests(u, results)
	want := [][]string{{"TestA", "TestB"}, {"TestA", "TestB"}, nil, nil}
	for k, m := range results {
		if !slices.Equal(m.CoveredBy, want[k]) {
			t.Errorf("mutant %d: CoveredBy %v, want %v", m.ID, m.CoveredBy, want[k])
		}
	}
}

// TestStartedOthers: the test process notes gomagi as its parent, and any
// other parent is a process the tests started. A note that cannot be read
// counts as one, which costs only whole-suite runs.
func TestStartedOthers(t *testing.T) {
	t.Parallel()
	self := strconv.Itoa(os.Getpid())
	cases := []struct {
		name    string
		content *string
		want    bool
	}{
		{"no file", nil, true},
		{"only the test process", new(self + "\n"), false},
		{"the test process twice", new(self + "\n" + self + "\n"), false},
		{"a child of the test", new(self + "\n" + "1\n"), true},
		{"a line without its end", new(self), false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "starts")
			if c.content != nil {
				if err := os.WriteFile(path, []byte(*c.content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if got := startedOthers(path); got != c.want {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestSetStartersReplacesTheSuite: the tests that start a process holding
// the package while they run alone run for a survivor in place of the
// whole suite, and then account for the processes the suite started; a
// test that runs only in the whole suite is left to it.
func TestSetStartersReplacesTheSuite(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name         string
		starter      []bool
		excluded     []bool
		started      bool
		wantStarters []int
		wantStarted  bool
	}{
		{"no starter", []bool{false, false}, []bool{false, false}, false, nil, false},
		{"the suite started what no test did alone", []bool{false, false}, []bool{false, false}, true, nil, true},
		{"a starter accounts for the suite", []bool{false, true}, []bool{false, false}, true, []int{1}, false},
		{"an excluded starter is left to the suite", []bool{false, true}, []bool{false, true}, true, nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{starter: c.starter, excluded: c.excluded, started: c.started}
			u.setStarters()
			if !slices.Equal(u.starters, c.wantStarters) || u.started != c.wantStarted {
				t.Errorf("starters %v, started %v; want %v, %v", u.starters, u.started, c.wantStarters, c.wantStarted)
			}
		})
	}
}

// TestSuiteRunSelectsTheStarters: a survivor runs the whole suite only when
// the package needs it, and otherwise only the tests that start a process
// holding the package.
func TestSuiteRunSelectsTheStarters(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		whole    bool
		starters []int
		want     []string
	}{
		{"the whole suite", true, nil, []string{"-test.count=1", "-test.paniconexit0", "-test.failfast"}},
		{"the whole suite even with starters", true, []int{1}, []string{"-test.count=1", "-test.paniconexit0", "-test.failfast"}},
		{"only the starters", false, []int{1}, []string{"-test.count=1", "-test.paniconexit0", "-test.run", "^(TestB)$", "-test.failfast"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit("/bin/true", []string{"TestA", "TestB"}, []int{0})
			u.wholeSuite, u.starters = c.whole, c.starters
			run, _ := newRunner(Options{}, "", 1).suiteRun(u, u.bin, nil, nil, u.wholeSuite)
			if !slices.Equal(run.Args, c.want) {
				t.Errorf("args %q, want %q", run.Args, c.want)
			}
		})
	}
}

func TestMedianRun(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	cases := []struct {
		name     string
		duration []time.Duration
		excluded []bool
		want     time.Duration
	}{
		{"the middle of the runs", []time.Duration{18 * ms, 17 * ms, 20 * ms}, []bool{false, false, false}, 18 * ms},
		{"one slow test does not move it", []time.Duration{12 * ms, 12 * ms, 5000 * ms}, []bool{false, false, false}, 12 * ms},
		{"an excluded test does not count", []time.Duration{12 * ms, 500 * ms, 500 * ms}, []bool{false, true, true}, 12 * ms},
		{"no test that ran", []time.Duration{0, 0}, []bool{false, false}, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := medianRun(c.duration, c.excluded); got != c.want {
				t.Errorf("medianRun = %v, want %v", got, c.want)
			}
		})
	}
}

func TestCanServe(t *testing.T) {
	t.Parallel()
	const runs = "package p\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tos.Exit(m.Run())\n}\n"
	cases := []struct {
		name  string
		files map[string]string
		want  bool
		main  string
	}{
		{"tests without a TestMain", map[string]string{"p_test.go": "package p\n\nfunc TestA(t *testing.T) {}\n"}, true, ""},
		{"a TestMain that runs m.Run()", map[string]string{"p_test.go": "package p\n", "main_test.go": runs}, true, "main_test.go"},
		{"a TestMain that hands m on", map[string]string{"p_test.go": "package p\n", "main_test.go": "package p\n\nfunc TestMain(m *testing.M) {\n\tgoleak.VerifyTestMain(m)\n}\n"}, true, "main_test.go"},
		{"a TestMain that keeps m", map[string]string{"p_test.go": "package p\n", "main_test.go": "package p\n\nvar saved *testing.M\n\nfunc TestMain(m *testing.M) {\n\tsaved = m\n}\n"}, false, ""},
		{"a TestMain in the external test package", map[string]string{"x_test.go": "package p_test\n\nfunc TestMain(m *testing.M) {\n\tos.Exit(m.Run())\n}\n"}, false, ""},
		{"no test file", map[string]string{"p.go": "package p\n"}, false, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if runtime.GOOS == "windows" {
				t.Skip("Windows never serves")
			}
			dir := t.TempDir()
			for name, content := range c.files {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			main, got := canServe(dir)
			if got != c.want || (main == "") != (c.main == "") || main != "" && filepath.Base(main) != c.main {
				t.Errorf("canServe = %q, %v, want %q, %v", main, got, c.main, c.want)
			}
		})
	}
}

func TestResidentsStopServingWhenItCostsMore(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	rs := residents{start: gotool.Run{Bin: "p.test"}}
	for range serveTrial - 1 {
		rs.account(20*ms, 30*ms, false)
	}
	if rs.start.Bin == "" {
		t.Fatal("serving stopped before the trial ended")
	}
	rs.account(20*ms, 2*ms, true)
	if rs.start.Bin != "" {
		t.Errorf("serving goes on with a balance of %v", rs.saved)
	}
	paying := residents{start: gotool.Run{Bin: "p.test"}}
	for range 2 * serveTrial {
		paying.account(20*ms, 2*ms, true)
		paying.account(20*ms, 2*ms, false)
	}
	if paying.start.Bin == "" {
		t.Errorf("serving stopped with a balance of %v", paying.saved)
	}
}

func TestPromote(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	duration := []time.Duration{2 * ms, 3 * ms, 4 * ms, 10 * ms, 40 * ms}
	groups := [][]int{{0}, {1}, {2, 3}, {4}}
	cases := []struct {
		name   string
		killer int
		want   [][]int
	}{
		{"no killer keeps the batches", -1, groups},
		{"a killer in the first batch stays", 0, groups},
		{"a killer faster than the batches before it runs first", 2, [][]int{{2}, {0}, {1}, {3}, {4}}},
		{"a killer slower than the batches before it stays", 4, groups},
		{"a killer no batch holds changes nothing", 7, groups},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := promote(groups, c.killer, duration); !reflect.DeepEqual(got, c.want) {
				t.Errorf("promote = %v, want %v", got, c.want)
			}
		})
	}
}

func TestSpreadRunsTheFirstMutantOfEveryLineFirst(t *testing.T) {
	t.Parallel()
	u := &unit{sites: []mutant.Site{{File: "a.go", Line: 1}, {File: "a.go", Line: 2}, {File: "b.go", Line: 1}}}
	in := []job{{site: 0, m: mutant.Mutant{ID: 1}}, {site: 0, m: mutant.Mutant{ID: 2}}, {site: 1, m: mutant.Mutant{ID: 3}}, {site: 1, m: mutant.Mutant{ID: 4}}, {site: 2, m: mutant.Mutant{ID: 5}}}
	var got []int
	for _, j := range spread(u, in) {
		got = append(got, j.m.ID)
	}
	if want := []int{1, 3, 5, 2, 4}; !slices.Equal(got, want) {
		t.Errorf("spread ran %v, want %v", got, want)
	}
}

func TestKillerOfPrefersTheLineToTheFunction(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC"}, sites: []mutant.Site{
		{File: "a.go", Line: 3, Func: [2]int{10, 90}},
		{File: "a.go", Line: 4, Func: [2]int{10, 90}},
		{File: "a.go", Line: 5, Func: [2]int{10, 90}},
	}}
	if k := u.killerOf(0, []int{0, 1, 2}); k != -1 {
		t.Fatalf("killerOf before any kill = %d", k)
	}
	u.noteKiller(0, []string{"TestB"})
	u.noteKiller(1, []string{"TestC"})
	cases := []struct {
		site     int
		covering []int
		want     int
	}{
		{0, []int{0, 1, 2}, 1},
		{1, []int{0, 1, 2}, 2},
		{2, []int{0, 1, 2}, 2},
		{0, []int{0, 2}, 2},
		{2, []int{0}, -1},
	}
	for _, c := range cases {
		if got := u.killerOf(c.site, c.covering); got != c.want {
			t.Errorf("killerOf(%d, %v) = %d, want %d", c.site, c.covering, got, c.want)
		}
	}
}

func TestTopLevelKeepsSourceOrderAndDropsSubtests(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC"}}
	got := u.topLevel([]string{"TestC/case", "TestC", "TestA/x/y", "TestGone"})
	if want := []string{"TestA", "TestC"}; !slices.Equal(got, want) {
		t.Errorf("topLevel = %v, want %v", got, want)
	}
}

func TestResidentsServeNoMoreAMutantThatEndedAProcess(t *testing.T) {
	t.Parallel()
	var rs residents
	if rs.endedOne(7) {
		t.Fatal("a mutant counts as ending a process before any did")
	}
	rs.noteEnder(7, []string{"TestPanics"})
	if !rs.endedOne(7) || rs.endedOne(8) {
		t.Errorf("endedOne(7), endedOne(8) = %v, %v, want true, false", rs.endedOne(7), rs.endedOne(8))
	}
	if got := rs.takeFailed(7); !slices.Equal(got, []string{"TestPanics"}) {
		t.Errorf("takeFailed(7) = %v, want [TestPanics]", got)
	}
	if got := rs.takeFailed(7); got != nil {
		t.Errorf("takeFailed(7) again = %v, want nil: the failure counts once", got)
	}
}

func TestGroupHitLimitCountsOnlyTheTestsOfTheRun(t *testing.T) {
	t.Parallel()
	u := &unit{
		runs:     []int64{10_000_010},
		testRuns: [][]testRun{{{test: 0, runs: 10}, {test: 1, runs: 10_000_000}}},
	}
	suite := hitLimit(u.runs[0])
	env := []string{"A=1", schemata.EnvHitLimit + "=" + strconv.FormatInt(suite, 10)}
	limitOf := func(env []string) string {
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, schemata.EnvHitLimit+"="); ok {
				return v
			}
		}
		return ""
	}
	cases := []struct {
		name string
		env  []string
		g    []int
		want int64
	}{
		{"the fast test alone", env, []int{0}, minHits},
		{"both tests", env, []int{0, 1}, suite},
		{"the slow test", env, []int{1}, hitLimit(10_000_000)},
		{"a limit raised tenfold", raiseHitLimit(env, 10), []int{0}, 10 * minHits},
		{"a test that never ran the site", env, []int{2}, suite},
	}
	for _, c := range cases {
		if got := limitOf(u.groupHitLimit(c.env, 0, c.g)); got != strconv.FormatInt(c.want, 10) {
			t.Errorf("%s: limit %s, want %d", c.name, got, c.want)
		}
	}
}

func TestSlowedByLoadBoundaries(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		known       bool
		waited, ran time.Duration
		want        bool
	}{
		{"unknown scheduler", false, 0, 10 * time.Second, true},
		{"just below waiting share", true, time.Second - time.Nanosecond, 0, false},
		{"at waiting share", true, time.Second, 0, true},
		{"just below full CPU time", true, time.Second, 10*time.Second - time.Nanosecond, true},
		{"at full CPU time", true, time.Second, 10 * time.Second, false},
		{"no wait despite little CPU", true, 0, time.Second, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := slowedByLoad(gotool.Result{WaitedKnown: c.known, Waited: c.waited, Ran: c.ran}, 10*time.Second); got != c.want {
				t.Errorf("slowedByLoad=%t, want %t", got, c.want)
			}
		})
	}
}

func TestRepeatsServedRequiresTheSameReliableFailure(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name                  string
		resident, serving     bool
		served, failed, flaky []string
		want                  bool
	}{
		{"repeated failure", true, true, []string{"TestA"}, []string{"TestA"}, nil, true},
		{"different failure", true, true, []string{"TestA"}, []string{"TestB"}, nil, false},
		{"flaky failure", true, true, []string{"TestA"}, []string{"TestA"}, []string{"TestA"}, false},
		{"no recorded failure", true, true, nil, nil, nil, false},
		{"fresh process", false, true, []string{"TestA"}, []string{"TestA"}, nil, false},
		{"serving disabled", true, false, []string{"TestA"}, []string{"TestA"}, nil, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{serving: c.serving, flaky: c.flaky}
			u.residents.noteEnder(1, c.served)
			run := gotool.Run{}
			if c.resident {
				run.Resident = []string{"TestA"}
			}
			if got := u.repeatsServed(run, 1, gotool.Result{Failed: c.failed}); got != c.want {
				t.Errorf("repeatsServed=%t, want %t", got, c.want)
			}
			if c.resident && c.serving && u.residents.takeFailed(1) != nil {
				t.Error("recorded failure was not consumed")
			}
		})
	}
}

func TestBrokenTestsAreRemovedFromBothRunModes(t *testing.T) {
	t.Parallel()
	u := &unit{}
	if !u.markBroken([]string{"TestA/sub", "TestA/other"}) || u.markBroken([]string{"TestA"}) {
		t.Fatal("markBroken must report only newly broken top-level tests")
	}
	if !slices.Equal(u.broken, []string{"TestA"}) {
		t.Fatalf("broken=%v", u.broken)
	}
	for _, c := range []struct {
		names []string
		want  bool
	}{{nil, true}, {[]string{"TestA/sub"}, true}, {[]string{"TestB"}, false}, {[]string{"TestA", "TestB"}, false}} {
		if got := u.allBroken(c.names); got != c.want {
			t.Errorf("allBroken(%v)=%t", c.names, got)
		}
	}
	for _, names := range [][]string{nil, {"TestA/sub", "TestB"}, {"TestA"}} {
		before := slices.Clone(names)
		run := gotool.Run{Args: gotool.Selection{}.Args(), Resident: names}
		got := u.withoutBroken(run)
		want := []string(nil)
		if len(names) == 2 {
			want = []string{"TestB"}
		}
		if !slices.Equal(got.Resident, want) || (want == nil && got.Resident != nil) {
			t.Errorf("resident=%v, want %v", got.Resident, want)
		}
		if !slices.Contains(got.Args, "-test.skip") {
			t.Errorf("args=%v", got.Args)
		}
		if !slices.Equal(run.Resident, before) {
			t.Error("input run changed")
		}
	}
}

func TestFailingAloneSelectsSubtestsAndTheirResidentParents(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC"}}
	failed := []string{"TestC/sub", "TestA/one", "TestA/two"}
	for _, resident := range []bool{false, true} {
		run := gotool.Run{Bin: "tests", Timeout: time.Second, Env: []string{"X=Y"}, Args: gotool.Selection{}.Args()}
		if resident {
			run.Resident = []string{"TestA", "TestB", "TestC"}
		}
		got := u.failingAlone(run, failed)
		if !slices.Equal(got.Args, gotool.Selection{Only: failed}.Args()) || got.Bin != run.Bin || got.Timeout != run.Timeout || !slices.Equal(got.Env, run.Env) {
			t.Errorf("run=%+v", got)
		}
		if resident && !slices.Equal(got.Resident, []string{"TestA", "TestC"}) || !resident && got.Resident != nil {
			t.Errorf("resident=%v", got.Resident)
		}
	}
}

func TestGroupHitLimitTracksFunctionLoopsAndUnknownSites(t *testing.T) {
	t.Parallel()
	u := &unit{runs: []int64{1000000}, loops: []int64{5000000}, testRuns: [][]testRun{{{test: 0, runs: 100, loops: 20000}, {test: 1, runs: 999900, loops: 4980000}}}}
	env := []string{schemata.EnvHitLimit + "=100000000", schemata.EnvLoopLimit + "=500000000", "OTHER=42"}
	for _, c := range []struct {
		name  string
		site  int
		tests []int
		want  []string
	}{
		{"unknown negative site", -1, []int{0}, env},
		{"past last site", 1, []int{0}, env},
		{"one test", 0, []int{0}, []string{schemata.EnvHitLimit + "=1000000", schemata.EnvLoopLimit + "=2000000", "OTHER=42"}},
		{"all tests", 0, []int{0, 1}, env},
		{"no measured test", 0, []int{2}, env},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := u.groupHitLimit(env, c.site, c.tests)
			if !slices.Equal(got, c.want) {
				t.Errorf("limits=%v, want %v", got, c.want)
			}
		})
	}
}

func TestLowerLimitKeepsDisabledAndRaisedLimits(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, value  string
		count, suite int64
		want         string
	}{
		{"invalid", "bad", 100, 1000000, "bad"},
		{"disabled", "0", 100, 1000000, "0"},
		{"negative", "-1", 100, 1000000, "-1"},
		{"unknown count", "100000000", 0, 1000000, "100000000"},
		{"count lower than suite", "100000000", 100, 1000000, "1000000"},
		{"raised tenfold", "1000000000", 100, 1000000, "10000000"},
		{"below suite limit", "50000000", 100, 1000000, "1000000"},
		{"already lower", "1", 100, 1000000, "1"},
		{"same limit", "1000000", 100, 100, "1000000"},
		{"higher test count", "1000000", 200, 100, "1000000"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			env := []string{"OTHER=7", schemata.EnvHitLimit + "=" + c.value}
			got := lowerLimit(env, schemata.EnvHitLimit, c.count, c.suite)
			want := []string{"OTHER=7", schemata.EnvHitLimit + "=" + c.want}
			if !slices.Equal(got, want) || env[1] != schemata.EnvHitLimit+"="+c.value {
				t.Errorf("limits=%v input=%v, want %v", got, env, want)
			}
		})
	}
}

func TestAddRunsAccumulatesHitsAndKeepsEachTestsLoops(t *testing.T) {
	t.Parallel()
	u := &unit{sites: []mutant.Site{{}, {Constant: true}, {Init: true}, {}}, runs: make([]int64, 4), covering: make([][]int, 4)}
	u.addRuns(2, []int64{3, 0, 0, 0}, []int64{7, 0, 0, 0})
	u.addRuns(5, []int64{11, 0, 0, 0}, []int64{13, 0, 0, 0})
	if !slices.Equal(u.runs, []int64{14, 0, 0, 0}) || !slices.Equal(u.loops, []int64{20, 0, 0, 0}) {
		t.Errorf("hits=%v loops=%v", u.runs, u.loops)
	}
	wantRuns := [][]testRun{{{test: 2, runs: 3, loops: 7}, {test: 5, runs: 11, loops: 13}}, nil, nil, nil}
	wantCover := [][]int{{2, 5}, {2, 5}, {2, 5}, nil}
	if !reflect.DeepEqual(u.testRuns, wantRuns) || !reflect.DeepEqual(u.covering, wantCover) {
		t.Errorf("per-test runs=%v covering=%v", u.testRuns, u.covering)
	}
}

func TestSurvivorRunBudgetsAndSelection(t *testing.T) {
	t.Parallel()
	u := scriptUnit("p.test", []string{"TestA", "TestB"}, []int{0, 1})
	u.duration = []time.Duration{time.Second, 2 * time.Second}
	if got := sumDurations(u.duration); got != 3*time.Second {
		t.Errorf("total=%v", got)
	}
	for _, c := range []struct {
		name     string
		matrix   bool
		apart    []int
		covering []int
		skip     []string
	}{
		{"ordinary", false, nil, []int{0, 1}, nil},
		{"colliding test deferred", false, []int{0}, []int{1}, []string{"TestA"}},
		{"matrix includes colliding tests", true, []int{0}, []int{0, 1}, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := scriptUnit("p.test", []string{"TestA", "TestB"}, []int{0, 1})
			u.apart = c.apart
			got, skip := newRunner(Options{Matrix: c.matrix}, "", 1).withoutApart(u, job{site: 0})
			if !reflect.DeepEqual(got, c.covering) || !reflect.DeepEqual(skip, c.skip) || !reflect.DeepEqual(u.covering[0], []int{0, 1}) {
				t.Errorf("covering=%v skip=%v input=%v", got, skip, u.covering[0])
			}
		})
	}
	r := newRunner(Options{}, "", 1)
	for _, skip := range [][]string{nil, {}, {"TestA"}} {
		_, indexes := r.suiteRun(u, u.bin, nil, skip, u.wholeSuite)
		if (indexes == nil) != (skip == nil) {
			t.Errorf("skip=%#v locks=%#v", skip, indexes)
		}
	}
	for _, c := range []struct{ timeout, want time.Duration }{{freshSlack, freshSlack * retryFactor}, {freshSlack + time.Second, (slack + time.Second) * retryFactor}} {
		if got := u.retryLimit(gotool.Run{Bin: "separate.test", Timeout: c.timeout}); got != c.want {
			t.Errorf("retry(%v)=%v want %v", c.timeout, got, c.want)
		}
	}
}

func TestSurvivorLoopCountsAccumulate(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	lines, err := coverage.Parse([]byte("mode: count\np/p.go:2.1,2.9 1 3\np/p.go:3.1,3.9 1 7\n"), "p", dir)
	if err != nil {
		t.Fatal(err)
	}
	s := &mutant.Site{File: filepath.Join(dir, "p.go"), Loops: [][4]int{{2, 1, 2, 9}, {3, 1, 3, 9}}}
	if got := loopRuns(lines, s); got != 10 {
		t.Errorf("loop iterations=%d", got)
	}
}

func TestSurvivorPromotionAndKillerAtIndexZero(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name     string
		duration []time.Duration
		want     [][]int
	}{
		{"equal cost stays", []time.Duration{3, 1, 2}, [][]int{{1, 2}, {0}}},
		{"cheaper moves", []time.Duration{2, 1, 2}, [][]int{{0}, {1, 2}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			groups := [][]int{{1, 2}, {0}}
			if got := promote(groups, 0, c.duration); !reflect.DeepEqual(got, c.want) {
				t.Errorf("groups=%v", got)
			}
			if !reflect.DeepEqual(groups, [][]int{{1, 2}, {0}}) {
				t.Fatal("input groups changed")
			}
		})
	}
	u := &unit{tests: []string{"TestFirst"}, sites: []mutant.Site{{File: "p.go", Line: 3, Func: [2]int{1, 10}}}}
	u.noteKiller(0, []string{"TestFirst"})
	if got := u.killerOf(0, []int{0}); got != 0 {
		t.Errorf("killer=%d", got)
	}
	if got := u.killerOf(0, nil); got != -1 {
		t.Errorf("unselected killer=%d", got)
	}
}

func TestSurvivorBatchesSkipEmptyGroups(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := mutantScript(t, `"1 "*) `+failing("TestB")+` ;;`)
	u := scriptUnit(bin, []string{"TestA", "TestB"}, []int{1})
	r := newRunner(Options{}, "", 1)
	res := Mutant{ID: 1, Status: Lived}
	decided, _, err := r.batches(t.Context(), u, job{site: 0}, &res, [][]int{nil, {1}}, bin, []string{schemata.EnvActive + "=1"}, false)
	if err != nil || !decided || res.Status != Killed || !reflect.DeepEqual(res.KilledBy, []string{"TestB"}) {
		t.Fatalf("result=%+v decided=%t err=%v", res, decided, err)
	}
	if got := u.killerOf(0, []int{1}); got != 1 {
		t.Errorf("killer=%d", got)
	}
}

func TestSurvivorStartsFileReplacement(t *testing.T) {
	t.Parallel()
	u := &unit{work: t.TempDir()}
	path, err := startsFile(u, "suite")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("old child"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := startsFile(u, "suite")
	if err != nil || got != path {
		t.Fatalf("path=%q err=%v", got, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale record remains: %v", err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "child"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := startsFile(u, "suite"); err == nil {
		t.Fatal("nonempty directory accepted as starts file")
	}
}

func TestSurvivorExecuteLongerChargesOnlyMutants(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := writeScript(t, "echo PASS")
	for _, id := range []int{0, 7} {
		u := scriptUnit(bin, []string{"TestA"})
		run := gotool.Run{Bin: bin, Dir: u.pkg.Dir, Timeout: time.Second}
		res, err := newRunner(Options{}, "", 1).executeLonger(t.Context(), u, run, share, id)
		if err != nil || !res.Passed {
			t.Fatalf("run=%+v err=%v", res, err)
		}
		if (u.costs.total > 0) != (id != 0) {
			t.Errorf("mutant=%d total=%v", id, u.costs.total)
		}
	}
}

func TestSurvivorLaunchChoosesEligibleResidentRuns(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	bin := writeScript(t, "echo fresh")
	other := writeScript(t, "echo fresh")
	for _, c := range []struct {
		name                      string
		serving, selected, shared bool
		mutant                    int
		served                    bool
	}{
		{"eligible", true, true, true, 7, true},
		{"no selection", true, false, true, 7, false},
		{"serving disabled", false, true, true, 7, false},
		{"separate mutant binary", true, true, false, 7, false},
		{"unmutated run", true, true, true, 0, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := residentFixture(t)
			u.bin, u.serving = bin, c.serving
			run := gotool.Run{Bin: bin, Timeout: 5 * time.Second}
			if c.selected {
				run.Resident = []string{"TestPass"}
			}
			if !c.shared {
				run.Bin = other
			}
			mark := false
			res, err := u.launch(provisionally(t.Context(), &mark), run, c.mutant)
			if err != nil || !res.Passed || mark != c.served || strings.Contains(string(res.Output), "fresh") == c.served {
				t.Fatalf("run=%+v provisional=%t err=%v", res, mark, err)
			}
		})
	}
}

func TestSurvivorRecorderRejectsInvalidIDs(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	for _, c := range []struct {
		name, ids string
		valid     bool
	}{
		{"positive IDs", "1\n3\n", true}, {"zero", "0\n", false}, {"not a number", "bad\n", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			bin := writeScript(t, "printf '"+c.ids+"' > \"$GOMAGI_RECORD\"\necho PASS")
			u := scriptUnit(bin, []string{"TestA"})
			u.recorder, u.work = bin, t.TempDir()
			err := newRunner(Options{}, "", 1).record(t.Context(), u)
			if (err == nil) != c.valid || u.recorded != c.valid {
				t.Fatalf("recorded=%t err=%v", u.recorded, err)
			}
			if c.valid && (!u.changed[1] || !u.changed[3] || !u.unchanged(2)) {
				t.Errorf("changed=%v", u.changed)
			}
		})
	}
}

func TestSurvivorCoverageCountsLoopsOutsideTheSite(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	alone := coverScript(t, "PASS")
	whole := writeScript(t, "while [ $# -gt 0 ]; do [ \"$1\" = -test.coverprofile ] && profile=$2; shift; done\nprintf 'mode: count\\nexample.com/p/p.go:3.1,3.20 1 11\\nexample.com/p/p.go:9.1,9.20 1 2\\n' > \"$profile\"")
	u := scriptUnit(alone, []string{"TestA"}, nil)
	u.work = t.TempDir()
	u.sites[0] = mutant.Site{File: filepath.Join(u.pkg.Dir, "p.go"), Line: 9, Column: 2, Loops: [][4]int{{3, 1, 3, 20}}}
	r := newRunner(Options{}, "", 1)
	var mu sync.Mutex
	if clean, err := r.cover(t.Context(), u, 0, t.TempDir(), &mu, true); err != nil || !clean {
		t.Fatalf("clean=%t err=%v", clean, err)
	}
	if u.loops[0] != 7 || u.runs[0] != 0 || len(u.covering[0]) != 0 {
		t.Fatalf("loops=%v runs=%v covering=%v", u.loops, u.runs, u.covering)
	}
	// A test can exercise another loop of the same function without reaching
	// the mutation site. The whole suite later reaches both.
	u.coverBin, u.skippedAlone = whole, true
	if err := r.reachBySuite(t.Context(), u, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if u.loops[0] != 18 || u.runs[0] != 2 || !u.reach[0] {
		t.Errorf("loops=%v runs=%v reach=%v", u.loops, u.runs, u.reach)
	}
}

func TestSurvivorFindStartersRequiresPassingChildRuns(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	for _, c := range []struct {
		name              string
		child, pass, want bool
	}{
		{"passing child", true, true, true},
		{"no child", false, true, false},
		{"failing child", true, false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			parent := strconv.Itoa(os.Getpid())
			if c.child {
				parent = "different-parent"
			}
			code := "0"
			if !c.pass {
				code = "1"
			}
			bin := writeScript(t, "echo '"+parent+"' > \"$GOMAGI_CHILDLOG\"\nexit "+code)
			u := scriptUnit(bin, []string{"TestA"})
			u.work, u.started, u.starter = t.TempDir(), true, make([]bool, 1)
			if err := newRunner(Options{Workers: 1}, "", 1).findStarters(t.Context(), u); err != nil {
				t.Fatal(err)
			}
			if u.starter[0] != c.want {
				t.Errorf("starter=%t", u.starter[0])
			}
		})
	}
}

func TestSurvivorKillRequiresTheFailingTestAlone(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name             string
		matrix           bool
		failed, selected []string
		want             bool
	}{
		{"one failing test alone", false, []string{"TestA"}, []string{"TestA"}, true},
		{"other selected tests", false, []string{"TestA"}, []string{"TestA", "TestB"}, false},
		{"multiple failures", false, []string{"TestA", "TestB"}, []string{"TestA", "TestB"}, false},
		{"no failure", false, nil, nil, false},
		{"matrix needs all killers", true, []string{"TestA"}, []string{"TestA"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := newRunner(Options{Matrix: c.matrix}, "", 1).killedAlone(gotool.Result{Failed: c.failed}, gotool.Selection{Only: c.selected}.Args())
			if got != c.want {
				t.Errorf("killed alone=%t", got)
			}
		})
	}
}

func TestSurvivorLongerRunRetriesOnlyAnEndlessMutant(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("shell fixture")
	}
	for _, endless := range []bool{false, true} {
		t.Run(strconv.FormatBool(endless), func(t *testing.T) {
			t.Parallel()
			body := "echo run >> \"$(dirname \"$0\")/runs\"\n"
			if endless {
				body += fmt.Sprintf("if [ \"$GOMAGI_HIT_LIMIT\" = 100 ]; then exit %d; fi\n", schemata.ExitEndless)
			}
			bin := writeScript(t, body+"echo PASS")
			u := scriptUnit(bin, []string{"TestA"})
			r := newRunner(Options{}, "", 1)
			res, err := r.executeLonger(t.Context(), u, gotool.Run{Bin: bin, Timeout: 5 * time.Second, Env: []string{schemata.EnvHitLimit + "=100"}}, share, 7)
			if err != nil || !res.Passed {
				t.Fatalf("result=%+v err=%v", res, err)
			}
			log, err := os.ReadFile(filepath.Join(u.pkg.Dir, "runs"))
			if err != nil {
				t.Fatal(err)
			}
			want := 1
			if endless {
				want = 2
			}
			if strings.Count(string(log), "run\n") != want {
				t.Errorf("runs=%q want %d runs", log, want)
			}
		})
	}
}

// TestCriticalFilesMatchADirectoryByWhatItIs: a run from a directory
// reached through a symbolic link names the critical package by the link,
// while the files of the package may come by their real paths; both are
// in it, and the package beside it is not.
func TestCriticalFilesMatchADirectoryByWhatItIs(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("runs go list")
	}
	target := copyFixture(t, "critical")
	link := filepath.Join(t.TempDir(), "work")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	critical, err := criticalFiles(context.Background(), Options{Dir: link, Critical: []string{"./auth"}})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		file string
		want bool
	}{
		{filepath.Join(target, "auth", "auth.go"), true},
		{filepath.Join(link, "auth", "auth.go"), true},
		{filepath.Join(target, "calc", "calc.go"), false},
	}
	for _, c := range cases {
		if got := critical(c.file); got != c.want {
			t.Errorf("critical(%s) = %t, want %t", c.file, got, c.want)
		}
	}
}

// TestRunNamesAKillerPastAMegabyteOfOutput: TestAdd of testdata/noisy
// prints two megabytes before it fails, so the line that names it comes
// past the output a run keeps; every mutant it kills still names it.
func TestRunNamesAKillerPastAMegabyteOfOutput(t *testing.T) {
	t.Parallel()
	defer slot()()
	p := runFixture(t, "noisy", Options{})
	if len(p.Mutants) == 0 {
		t.Fatal("no mutants")
	}
	for _, m := range p.Mutants {
		if m.Status == Killed && !slices.Equal(m.KilledBy, []string{"TestAdd"}) {
			t.Errorf("%s:%d %s: killed by %q, want TestAdd", m.File, m.Line, m.To, m.KilledBy)
		}
	}
}

// TestOrderCoveringTrustsTheTimeTheTestsReported: on a busy machine the
// process of a test that takes no time can start slower than a test that
// sleeps a second runs, and the reported time still tells which is faster.
func TestOrderCoveringTrustsTheTimeTheTestsReported(t *testing.T) {
	t.Parallel()
	u := &unit{
		// TestSlow, TestFast, TestQuick.
		took:     []time.Duration{time.Second, 0, 0},
		duration: []time.Duration{1100 * time.Millisecond, 1500 * time.Millisecond, 20 * time.Millisecond},
		covering: [][]int{{0, 1, 2}},
	}
	u.orderCovering()
	if want := []int{2, 1, 0}; !slices.Equal(u.covering[0], want) {
		t.Errorf("covering = %v, want %v", u.covering[0], want)
	}
}

// TestOrderCoveringKeepsTheOrderOfTestsThatReportTheSameTime: the time
// the processes of two tests of no time took differs from one run to the
// next. Ordered by it, another test ran first in the next run, and a mutant
// that one test kills and the other hangs on was KILLED in one run and
// TIMED OUT in the next.
func TestOrderCoveringKeepsTheOrderOfTestsThatReportTheSameTime(t *testing.T) {
	t.Parallel()
	for _, duration := range [][]time.Duration{
		{3 * time.Millisecond, 2 * time.Millisecond, 4 * time.Millisecond},
		{2 * time.Millisecond, 4 * time.Millisecond, 3 * time.Millisecond},
		// Two milliseconds apart on either side of a round number.
		{101 * time.Millisecond, 99 * time.Millisecond, 100 * time.Millisecond},
		{99 * time.Millisecond, 101 * time.Millisecond, 199 * time.Millisecond},
	} {
		u := &unit{
			took:     []time.Duration{0, 0, 0},
			duration: duration,
			covering: [][]int{{0, 1, 2}},
		}
		u.orderCovering()
		if want := []int{0, 1, 2}; !slices.Equal(u.covering[0], want) {
			t.Errorf("with %v: covering = %v, want %v", duration, u.covering[0], want)
		}
	}
}

// TestOrderCoveringLooksOnlyAtTheTestsOfTheSite: the time of a test that
// does not cover a site lies between those of two that do. A millisecond
// more or less of it must not change which of the two runs first.
func TestOrderCoveringLooksOnlyAtTheTestsOfTheSite(t *testing.T) {
	t.Parallel()
	for _, between := range []time.Duration{100 * time.Millisecond, 101 * time.Millisecond} {
		u := &unit{
			took:     []time.Duration{0, 0, 0},
			duration: []time.Duration{199 * time.Millisecond, time.Millisecond, between},
			covering: [][]int{{0, 1}},
		}
		u.orderCovering()
		if want := []int{1, 0}; !slices.Equal(u.covering[0], want) {
			t.Errorf("with %v between: covering = %v, want %v", between, u.covering[0], want)
		}
	}
}

// TestReachedEffect: a kind whose helper the recorder notes wherever it
// runs, as a zeroed field or context, which may hold zero already, counts
// as ran; one noted only where the value differs counts as changed.
func TestReachedEffect(t *testing.T) {
	t.Parallel()
	for k, want := range map[mutant.Kind]Effect{
		mutant.ZeroFields:         EffectRan,
		mutant.NilContexts:        EffectRan,
		mutant.RemoveCalls:        EffectRan,
		mutant.NilErrors:          EffectChanged,
		mutant.ChangeNumbers:      EffectChanged,
		mutant.ReplaceComparisons: EffectChanged,
	} {
		if got := reachedEffect(k); got != want {
			t.Errorf("reachedEffect(%s) = %v, want %v", k, got, want)
		}
	}
}

// TestRunMovesAGoFileWrittenWhenTheTestsFailBeforeAnyMutant: the test
// binary writes a Go file and fails before gomagi learns its tests. The
// run fails with that, the file moves out of the package directory, and
// the note names where it went.
func TestRunMovesAGoFileWrittenWhenTheTestsFailBeforeAnyMutant(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "listwrite")
	var progress notes
	if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Observer: &progress}); err == nil {
		t.Fatalf("the run passed:\n%s", progress.String())
	}
	if _, err := os.Stat(filepath.Join(dir, "written.go")); !os.IsNotExist(err) {
		t.Errorf("the Go file the tests wrote is still in the package directory: %v\n%s", err, progress.String())
	}
	if !strings.Contains(progress.String(), "moved written.go to") {
		t.Errorf("no note names the moved file:\n%s", progress.String())
	}
}

// colliding names the fixtures whose tests collide when two copies of the
// suite run at once. Their runs check for the collision with two copies
// even when the copy beside the first run passed, so a loaded runner, on
// which that copy can start after the colliding test ended, does not turn
// their mutants into kills.
var colliding = map[string]bool{"selfcollide": true, "golist": true, "apartdep": true, "apartstate": true, "partcollide": true}

// timed keeps when each mutant finished.
type timed struct {
	notes
	mu   sync.Mutex
	when map[int]time.Time
	line map[int]int
}

func (o *timed) Finished(_ string, m Mutant) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.when[m.ID], o.line[m.ID] = time.Now(), m.Line
}

// TestRunReportsAMutantWhenTheWholeSuiteDecidedIt: a mutant the whole
// suite decides is reported then, not when the last mutant of the package
// is decided. Until it was, a package whose survivors all run the suite
// reported nothing for minutes and looked stalled.
func TestRunReportsAMutantWhenTheWholeSuiteDecidedIt(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "latesuite")
	seen := &timed{when: map[int]time.Time{}, line: map[int]int{}}
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30, WholeSuite: true, Observer: seen})
	if err != nil {
		t.Fatal(err)
	}
	lived := 0
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			if m.Status == Lived {
				lived++
			}
		}
	}
	if lived != 2 || len(seen.when) != 2 {
		t.Fatalf("%d lived with %d reports, want 2 and 2", lived, len(seen.when))
	}
	var quick, slow time.Time
	for id, line := range seen.line {
		if line == 7 {
			quick = seen.when[id]
		} else {
			slow = seen.when[id]
		}
	}
	// With one worker the suite, a second and a half, runs for the mutant
	// of Slow after it ran for the one of Quick.
	if gap := slow.Sub(quick); gap < 300*time.Millisecond {
		t.Errorf("the mutant of Quick was reported %s before the one of Slow, want over a second", gap)
	}
}

// TestRunRunsTheSuiteOnceForASurvivorWithCollidingTests: a mutant that the
// covering tests let live runs the whole suite alone, colliding tests
// included. Until it ran only that, the suite without the colliding tests
// ran for it first, on gin for every one of a thousand survivors.
func TestRunRunsTheSuiteOnceForASurvivorWithCollidingTests(t *testing.T) {
	dir := copyFixture(t, "apartsuite")
	log := filepath.Join(t.TempDir(), "ran")
	t.Setenv("APARTSUITE_LOG", log)
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 4, MemoryLimit: 1 << 30, WholeSuite: true, Observer: &progress, copyDelay: 2 * time.Second, checkCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	// Without a colliding test the suite runs once anyway.
	if p := progress.String(); !strings.Contains(p, "TestCap failed beside") {
		t.Fatalf("TestCap was not found to collide:\n%s", p)
	}
	raw, err := os.ReadFile(log) // #nosec G304 -- a file of the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	ran := map[string]int{}
	for id := range strings.FieldsSeq(string(raw)) {
		ran[id]++
	}
	lived := 0
	for _, m := range pkgs[0].Mutants {
		if m.Status != Lived {
			continue
		}
		lived++
		// TestDouble does not cover Cap, so only the suite runs it.
		if n := ran[strconv.Itoa(m.ID)]; n != 1 {
			t.Errorf("TestDouble ran %d times with the mutant at %s, want once", n, place(m))
		}
	}
	if lived != 1 {
		t.Errorf("%d mutants lived, want the boundary of Cap alone", lived)
	}
}

// TestRunSettlesACollidingTestThatStartsTheCommand: a test that builds the
// command and holds a lock runs after the other runs, and the profile of
// no test shows what the command it starts runs. Until settle counted it,
// no run held it, and the mutant only it kills lived.
func TestRunSettlesACollidingTestThatStartsTheCommand(t *testing.T) {
	dir := copyFixture(t, "builds")
	path := filepath.Join(dir, "main_test.go")
	src, err := os.ReadFile(path) // #nosec G304 -- a file of the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	held := `func TestBinary(t *testing.T) {
	if err := os.Mkdir("held", 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.Remove("held")
	time.Sleep(300 * time.Millisecond)
`
	changed := strings.Replace(string(src), "func TestBinary(t *testing.T) {\n", held, 1)
	changed = strings.Replace(changed, "import (\n", "import (\n\t\"os\"\n\t\"time\"\n", 1)
	if err := os.WriteFile(path, []byte(changed), 0o600); err != nil { // #nosec G703 -- a file of the test's own directory
		t.Fatal(err)
	}
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, Observer: &progress, copyDelay: 2 * time.Second, checkCollisions: true})
	if err != nil {
		t.Fatal(err)
	}
	if p := progress.String(); !strings.Contains(p, "TestBinary failed beside") {
		t.Fatalf("TestBinary was not found to collide:\n%s", p)
	}
	for _, m := range pkgs[0].Mutants {
		if place(m) == "13:35 ARITHMETIC_BASE" && (m.Status != Killed || !reflect.DeepEqual(m.KilledBy, []string{"TestBinary"})) {
			t.Errorf("the mutant is %v by %v, want killed by TestBinary", m.Status, m.KilledBy)
		}
	}
}

// TestRunReachesCodeOnlyTheBuiltCommandRuns: when no test calls Double in
// the test process, only the command TestBinary builds runs it. The
// profile of the test binary shows nothing there, and the mutant was NOT
// COVERED though the test fails with it.
func TestRunReachesCodeOnlyTheBuiltCommandRuns(t *testing.T) {
	t.Parallel()
	reachesTheBuiltCommand(t, Options{})
}

// TestRunWholeSuiteReachesCodeOnlyTheBuiltCommandRuns: --whole-suite did
// not look for the tests that start the command, so it measured none of
// them again and left NOT COVERED a mutant the default run kills.
func TestRunWholeSuiteReachesCodeOnlyTheBuiltCommandRuns(t *testing.T) {
	t.Parallel()
	reachesTheBuiltCommand(t, Options{WholeSuite: true})
}

func reachesTheBuiltCommand(t *testing.T, o Options) {
	t.Helper()
	dir := copyFixture(t, "builds")
	path := filepath.Join(dir, "main_test.go")
	src, err := os.ReadFile(path) // #nosec G304 -- a file of the test's own directory
	if err != nil {
		t.Fatal(err)
	}
	from := strings.Index(string(src), "func TestDouble")
	to := strings.Index(string(src), "func TestBinary")
	if from < 0 || to < from {
		t.Fatal("the fixture has no TestDouble before TestBinary")
	}
	if err := os.WriteFile(path, append(src[:from:from], src[to:]...), 0o600); err != nil { // #nosec G703 -- a file of the test's own directory
		t.Fatal(err)
	}
	o.Dir, o.Patterns, o.Workers, o.MemoryLimit = dir, []string{"."}, 2, 1<<30
	pkgs, err := Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range pkgs[0].Mutants {
		if place(m) != "13:35 ARITHMETIC_BASE" {
			continue
		}
		found = true
		if m.Status != Killed || !reflect.DeepEqual(m.KilledBy, []string{"TestBinary"}) {
			t.Errorf("the mutant is %v by %v, want killed by TestBinary", m.Status, m.KilledBy)
		}
	}
	if !found {
		t.Error("the mutant of Double is missing")
	}
}

// TestSiteCountsKeepsTheLoopsOfEachFileApart: two functions at the same
// offsets of two files are two functions. The second took the loop count
// of the first, zero when no test ran it, and a mutant in it that a long
// loop leads to was TIMED OUT at the lowest limit.
func TestSiteCountsKeepsTheLoopsOfEachFileApart(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator)+"m", "p")
	lines, err := coverage.Parse([]byte("mode: count\nexample.com/p/b.go:3.31,3.33 0 12\n"), "example.com/p", dir)
	if err != nil {
		t.Fatal(err)
	}
	site := func(name string) mutant.Site {
		return mutant.Site{File: filepath.Join(dir, name), Line: 3, Column: 45, Func: [2]int{11, 59}, Loops: [][4]int{{3, 31, 3, 33}}}
	}
	_, loops := siteCounts([]mutant.Site{site("a.go"), site("b.go")}, lines)
	if want := []int64{0, 12}; !reflect.DeepEqual(loops, want) {
		t.Errorf("loops = %v, want %v", loops, want)
	}
}
