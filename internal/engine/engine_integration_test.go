package engine

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/schemata"
)

// Each fixture runs in a fresh directory. Let the go command reuse compiled
// packages across copies and omit the debug information when it links each
// test binary. Keep inherited flags, including gomagi's own overlay, last.
func TestMain(m *testing.M) {
	if err := os.Setenv("GOFLAGS", "-trimpath -ldflags=-s "+os.Getenv("GOFLAGS")); err != nil {
		panic(err)
	}
	// The short-lived go commands and linkers can finish with fewer
	// garbage collections. Leave an explicit setting alone.
	if _, set := os.LookupEnv("GOGC"); !set {
		if err := os.Setenv("GOGC", "400"); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// Changing how gomagi runs, such as its number of workers, must not change
// the outcome of any mutant. These metamorphic relations run each fixture
// with and without an option and compare the outcomes mutant by mutant.
// The fixtures hold every behavior the relations could disturb: operators
// of each kind and an endless loop (calc), a kill only the whole suite
// makes (state), whole-suite kills next to survivors (grouped), a test that
// needs another (dependent), a test that collides with copies of itself
// (partcollide) and a colliding test another test needs (apartdep).

// copyFixture copies testdata/fixture into a new directory. A fixture runs
// several times at once, and a test of it may hold a lock file in its
// directory or a mutant of gomagi may make it write there: the repository's
// copy, outside this package and its guard, must stay as it is.
func copyFixture(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", fixture))); err != nil {
		t.Fatal(err)
	}
	return dir
}

// runs bounds the runs of the engine that the tests of this package make at
// once, as go test bounds parallel tests by GOMAXPROCS: a metamorphic test
// starts six, and with every one of them at once a four-core runner was so
// loaded that the tests that see collisions by timing missed them.
var runs = make(chan struct{}, runtime.GOMAXPROCS(0))

// slot waits for a free run of the engine and returns its release.
func slot() func() {
	runs <- struct{}{}
	return func() { <-runs }
}

// run runs gomagi on a copy of fixture with o and returns each mutant's
// status by its place and change.
func run(t *testing.T, fixture string, o Options) (map[string]Status, error) {
	t.Helper()
	mutants, err := runMutants(t, fixture, o)
	if err != nil {
		return nil, err
	}
	return byPlace(mutants), nil
}

// byPlace returns the status of each of mutants by its place and change.
func byPlace(mutants []Mutant) map[string]Status {
	got := map[string]Status{}
	for _, m := range mutants {
		got[place(m)+" "+m.To] = m.Status
	}
	return got
}

// rebuiltOnPurpose names, by fixture, place and change, the mutants the
// switched binary cannot hold by design, and why.
var rebuiltOnPurpose = map[string]string{
	"calc 9:17 ARITHMETIC_BASE /":            "a mutant of a constant expression, where no call can stand",
	"calls 80:2 REMOVE_SELECT_CASES removed": "a select without its default waits, which a switched binary cannot make it do",
	"flows 78:2 REMOVE_SELECT_CASES removed": "a select without its default waits, which a switched binary cannot make it do",
}

// checkSwitched fails t for each of mutants of fixture that a run rebuilt
// alone though the switched binary could hold it: the run is right but
// slow, which no relation on the outcomes shows, as when a rewrite stopped
// compiling and its mutants went to separate builds.
func checkSwitched(t *testing.T, fixture string, mutants []Mutant) {
	t.Helper()
	for _, m := range mutants {
		key := fixture + " " + place(m) + " " + m.To
		if _, ok := rebuiltOnPurpose[key]; m.Rebuilt && !ok {
			t.Errorf("%s was rebuilt alone, not switched", key)
		}
	}
}

// runMutants runs gomagi on a copy of fixture with o and returns the
// mutants of every package it finished.
func runMutants(t *testing.T, fixture string, o Options) ([]Mutant, error) {
	t.Helper()
	defer slot()()
	dir := copyFixture(t, fixture)
	o.Dir, o.Patterns = dir, []string{"."}
	if o.MemoryLimit == 0 {
		o.MemoryLimit = 1 << 30
	}
	o.checkCollisions = colliding[fixture]
	if o.Workers == 0 {
		o.Workers = 2
	}
	// A run whose outcome breaks a relation shows what it noted, such as
	// the collisions it saw, since the failure may not repeat.
	if o.Observer == nil {
		progress := &notes{}
		o.Observer = progress
		t.Cleanup(func() {
			if t.Failed() {
				t.Logf("notes of the run with %+v:\n%s", o, progress)
			}
		})
	}
	pkgs, err := Run(context.Background(), o)
	if err != nil {
		return nil, err
	}
	var mutants []Mutant
	for _, p := range pkgs {
		mutants = append(mutants, p.Mutants...)
	}
	return mutants, nil
}

// metamorphic runs fixture eight times, each in its own copy, and checks
// every relation on the outcomes: a second default run, --workers 1 and 4,
// --covering-only, --whole-suite, a process for every run, and the odd
// lines alone, as --diff would select them. The runs go at once, beside the
// other parallel tests, as one after another these tests took most of the
// time of every mutant of the engine that gomagi runs on itself. With
// alone, they go one after another and beside no parallel test: gomagi
// finds the tests that collide by starting a copy of the suite 50ms after
// the first run, and on a machine that busy the copy can start after the
// colliding test ended, so a collision goes unseen.
func metamorphic(t *testing.T, fixture string, alone bool) {
	t.Helper()
	if !alone {
		t.Parallel()
	}
	// The first run serves whatever the start costs on the machine, so the
	// last, which starts a process for every run, compares the two.
	// The last run compiles every mutant on its own as well, the slow way
	// the switched binary must agree with, and fails on any that does not.
	opts := []Options{{serveAlways: true}, {}, {Workers: 1}, {Workers: 4}, {SkipSuite: true}, {Include: func(_ string, line int) bool { return line%2 == 1 }}, {WholeSuite: true}, {noServe: true}, {Verify: 10000}}
	mutants := make([][]Mutant, len(opts))
	errs := make([]error, len(opts))
	var wg sync.WaitGroup
	for i, o := range opts {
		if alone {
			mutants[i], errs[i] = runMutants(t, fixture, o)
			continue
		}
		wg.Go(func() { mutants[i], errs[i] = runMutants(t, fixture, o) })
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	checkSwitched(t, fixture, mutants[1])
	got := make([]map[string]Status, len(opts))
	for i, ms := range mutants {
		got[i] = byPlace(ms)
	}
	first, second, one, four, covering, odd, whole, fresh := got[0], got[1], got[2], got[3], got[4], got[5], got[6], got[7]
	if !maps.Equal(first, second) {
		t.Errorf("the first run gives\n%v\nthe second gives\n%v", first, second)
	}
	// A run served by a test binary kept running ends as in a process of
	// its own.
	if !maps.Equal(first, fresh) {
		t.Errorf("served runs give\n%v\na process per run gives\n%v", first, fresh)
	}
	if !maps.Equal(one, four) {
		t.Errorf("--workers 1 gives\n%v\n--workers 4 gives\n%v", one, four)
	}
	// --covering-only skips the whole-suite check, and --whole-suite runs
	// it for every survivor, so each can only turn a kill of the default
	// into a survivor, or a survivor into a kill.
	if len(first) != len(covering) || len(first) != len(whole) {
		t.Fatalf("%d mutants by default, %d with --covering-only, %d with --whole-suite", len(first), len(covering), len(whole))
	}
	for m, c := range covering {
		if d := first[m]; c != d && (c != Lived || d != Killed) {
			t.Errorf("%s: %s with --covering-only, %s by default", m, c, d)
		}
	}
	for m, w := range whole {
		if d := first[m]; w != d && (d != Lived || w != Killed) {
			t.Errorf("%s: %s with --whole-suite, %s by default", m, w, d)
		}
	}
	// Whatever lines --diff keeps, their mutants end as in a run of every
	// line.
	for m, s := range odd {
		if first[m] != s {
			t.Errorf("%s: %s on odd lines only, %s in the whole run", m, s, first[m])
		}
	}
}

// Each fixture is a test of its own, so a mutation run of gomagi selects
// the one whose coverage reaches a mutant instead of all of them.

func TestRunIsMetamorphicOnCalc(t *testing.T)        { metamorphic(t, "calc", false) }
func TestRunIsMetamorphicOnState(t *testing.T)       { metamorphic(t, "state", false) }
func TestRunIsMetamorphicOnGrouped(t *testing.T)     { metamorphic(t, "grouped", false) }
func TestRunIsMetamorphicOnDependent(t *testing.T)   { metamorphic(t, "dependent", false) }
func TestRunIsMetamorphicOnPartcollide(t *testing.T) { metamorphic(t, "partcollide", true) }
func TestRunIsMetamorphicOnApartdep(t *testing.T)    { metamorphic(t, "apartdep", false) }
func TestRunIsMetamorphicOnInitserve(t *testing.T)   { metamorphic(t, "initserve", false) }

// TestRunServesNoMutantThePackageReachesAsItInitializes: initserve computes
// Sum with Plain.Add as it initializes, and its test compares Sum with
// another call. With the mutant active from the start both give -1 and the
// mutant lives; a serving process initialized the package without it, so
// there Sum is 5, the test fails, and passes again without the mutant.
func TestRunServesNoMutantThePackageReachesAsItInitializes(t *testing.T) {
	t.Parallel()
	got, err := run(t, "initserve", Options{serveAlways: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("no mutants")
	}
	for m, s := range got {
		if s != Lived {
			t.Errorf("%s: %s, want %s", m, s, Lived)
		}
	}
}

// TestRunBuildsWithoutServingWhenTestMainHandsMOn: the TestMain of handm
// passes m to runTests, which takes *testing.M, so the value that serves in
// its place does not compile there. The compiler names the file the
// rewritten TestMain went to, and the run builds the package again without
// serving, with either runTests the build tags pick.
func TestRunBuildsWithoutServingWhenTestMainHandsMOn(t *testing.T) {
	t.Parallel()
	for _, tags := range []string{"", "wrapped"} {
		t.Run("tags="+tags, func(t *testing.T) {
			t.Parallel()
			got, err := run(t, "handm", Options{Tags: tags, serveAlways: true})
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				t.Fatal("no mutants")
			}
			for m, s := range got {
				if s != Killed {
					t.Errorf("%s: %s, want %s", m, s, Killed)
				}
			}
		})
	}
}

// TestRunDoesNoMoreWorkThanItDid bounds the test binaries a run compiles
// and the test processes it starts on fixtures. Unlike time these counts do
// not depend on the machine, so a change that makes gomagi do more work,
// such as a shard that sent its mutants to one-at-a-time builds, fails here
// on any runner. Raise a bound only with the reason in the commit.
func TestRunDoesNoMoreWorkThanItDid(t *testing.T) {
	t.Parallel()
	cases := []struct {
		fixture        string
		builds, starts int
		// fresh bounds the starts where every run starts a process, as on
		// Windows.
		fresh int
	}{
		// Measured 2026-12-04, after the test binaries began to serve the
		// covering runs, which these runs force whatever the start costs
		// on the machine, and three empty starts measure that start: calc
		// 3 builds and 24 to 28 runs, grouped 3 and 25, whose few runs do
		// not repay the three, ops 3 and 24. With a process for every run
		// they start 60 to 65, 22 and 62 to 63. The bounds leave a tenth
		// for the noise of an endless-loop mutant and the scheduling. Since
		// 2026-12-13 a package that serves also runs its coverage build once
		// with no test, to keep the mutants its initialization reaches from
		// serving: one start more each, measured calc 23 to 27, grouped 25
		// to 29 and ops 25. On 2026-12-18 ops gained Mean and Step, generic
		// functions over integers and floats, and three mutants: it starts
		// 27 times served, and 71 times in five runs out of five with a
		// process for every run.
		{"calc", 3, 32, 72},
		{"grouped", 3, 29, 28},
		{"ops", 3, 31, 78},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			t.Parallel()
			dir := copyFixture(t, c.fixture)
			pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, serveAlways: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d builds, %d test runs", c.fixture, pkgs[0].Builds, pkgs[0].Runs)
			starts := c.starts
			if runtime.GOOS == "windows" {
				starts = c.fresh
			}
			if pkgs[0].Builds > c.builds || pkgs[0].Runs > starts {
				t.Errorf("%d builds and %d test runs, want at most %d and %d", pkgs[0].Builds, pkgs[0].Runs, c.builds, starts)
			}
		})
	}
}

// order records the packages in the order the observer hears of them.
type order struct {
	notes
	started []string
}

func (o *order) Started(s Start)       { o.started = append(o.started, s.ImportPath) }
func (o *order) Warned(string, string) {}

// TestRunKeepsCollidingRunsAloneAcrossPackages: the tests of overlap/a and
// overlap/c take one lock file, and each package's lived mutant would be
// killed by a run of the other package's test beside it. Packages run at
// once, so a colliding test must wait for every package, not only its own.
// It runs beside no parallel test, like the partcollide relations: on a
// machine that busy the copy that finds collisions can start after the
// colliding test ended, and c.go:/->* came out killed.
func TestRunKeepsCollidingRunsAloneAcrossPackages(t *testing.T) {
	dir := copyFixture(t, "overlap")
	var progress order
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 4, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	got := map[string]Status{}
	for _, p := range pkgs {
		paths = append(paths, p.ImportPath)
		for _, m := range p.Mutants {
			got[filepath.Base(m.File)+":"+m.From+"->"+m.To] = m.Status
		}
	}
	want := []string{"overlap/a", "overlap/b", "overlap/c"}
	if !reflect.DeepEqual(paths, want) {
		t.Errorf("results in order %v, want %v", paths, want)
	}
	// Progress follows the order the packages start, the most mutants
	// first, so the first package to start is reported while it runs.
	if started := []string{"overlap/b", "overlap/a", "overlap/c"}; !reflect.DeepEqual(progress.started, started) {
		t.Errorf("progress in order %v, want %v", progress.started, started)
	}
	for _, m := range []string{"a.go:*->/", "c.go:/->*"} {
		if got[m] != Lived {
			t.Errorf("%s is %s, want %s (all: %v)", m, got[m], Lived, got)
		}
	}
}

// TestRunMovesAGoFileAMutantWritesBeforeTheNextBuild: a mutant of straygo
// makes its test write another package's Go file into the package
// directory. Left there, it broke every separate build after it, so all the
// verified mutants disagreed as not viable, and the module stayed broken.
func TestRunMovesAGoFileAMutantWritesBeforeTheNextBuild(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "straygo")
	moved := t.TempDir()
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, Verify: 100, MoveDir: moved, Observer: &progress})
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(progress.lines, "\n"))
	}
	for _, m := range pkgs[0].Mutants {
		if m.Status == NotViable {
			t.Errorf("%s:%d %s -> %s is not viable", filepath.Base(m.File), m.Line, m.From, m.To)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "zz_other.go")); !os.IsNotExist(err) {
		t.Errorf("zz_other.go is left in the package directory: %v", err)
	}
	if _, err := os.Stat(filepath.Join(moved, "example.com", "straygo", "zz_other.go")); err != nil {
		t.Errorf("zz_other.go was not moved: %v", err)
	}
	if !strings.Contains(strings.Join(progress.lines, "\n"), "moved zz_other.go to "+filepath.Join(moved, "example.com", "straygo")) {
		t.Errorf("no note names the moved file:\n%s", strings.Join(progress.lines, "\n"))
	}
}

// TestRunNotesAPackageFailureWhenItHappens: a package that stops is named
// in the progress at once. Reported only with the results, the error of
// blnkfinance/blnk's hanging suite, with the name of the test that hung, was
// lost when the run was stopped 40 minutes later.
func TestRunNotesAPackageFailureWhenItHappens(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "mixed")
	var progress notes
	_, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, Observer: &progress})
	if err == nil {
		t.Fatal("a run with a failing suite succeeded")
	}
	want := "example.com/mixed/bad: the tests fail before any mutation (failing: TestHalf)"
	if !slices.Contains(progress.lines, want) {
		t.Errorf("the progress lacks %q:\n%s", want, strings.Join(progress.lines, "\n"))
	}
}

// TestRunLeavesOutTheSuiteOnlyForMutantsThatChangeNothing: the recorder
// sees that no test calls Clamp with 9, so the boundary mutant there
// lives without a run of the whole suite, while the mutant of Store, which
// gives another value, still runs it and dies there. The verified builds
// run every mutant through the whole suite, and must agree.
func TestRunLeavesOutTheSuiteOnlyForMutantsThatChangeNothing(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "unchanged")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, Verify: 100, MemoryLimit: 1 << 30, Observer: &progress})
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(progress.lines, "\n"))
	}
	got := map[string]Status{}
	for _, m := range pkgs[0].Mutants {
		got[place(m)+" "+m.To] = m.Status
	}
	want := map[string]Status{
		"10:7 CONDITIONALS_BOUNDARY >=": Lived,
		"10:7 CONDITIONALS_NEGATION <=": Killed,
		"19:30 ARITHMETIC_BASE /":       Killed,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	note := "1 survivors never changed a value in a run of the whole suite without a mutant; the suite did not run again for them"
	if !slices.Contains(progress.lines, note) {
		t.Errorf("the progress lacks %q:\n%s", note, strings.Join(progress.lines, "\n"))
	}
}

// TestRunTellsWhySurvivorsLived: the recorder sees that no test calls Clamp
// with 9, so the boundary mutant there never gives another value, and that
// the mutant of Tally does give another value, which no test reads. A run
// that would not build the recorder anyway, by default or with
// --covering-only, says neither: the recorder costs a build and a run of
// the suite.
func TestRunTellsWhySurvivorsLived(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name         string
		opts         Options
		clamp, tally Effect
	}{
		{"whole suite", Options{WholeSuite: true}, EffectNone, EffectChanged},
		{"default", Options{}, EffectUnknown, EffectUnknown},
		{"covering only", Options{SkipSuite: true}, EffectUnknown, EffectUnknown},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			o := c.opts
			o.Dir, o.Patterns, o.Workers, o.MemoryLimit = copyFixture(t, "effect"), []string{"."}, 2, 1<<30
			pkgs, err := Run(context.Background(), o)
			if err != nil {
				t.Fatal(err)
			}
			got := map[string]Effect{}
			for _, m := range pkgs[0].Mutants {
				if m.Status == Lived {
					got[place(m)+" "+m.To] = m.Effect
				} else if m.Effect != EffectUnknown {
					t.Errorf("%s: %v keeps the effect %v", place(m), m.Status, m.Effect)
				}
			}
			want := map[string]Effect{
				"9:7 CONDITIONALS_BOUNDARY >=": c.clamp,
				"18:35 ARITHMETIC_BASE -":      c.tally,
			}
			if !maps.Equal(got, want) {
				t.Errorf("got %v, want %v", got, want)
			}
		})
	}
}

// TestRunTellsWhyCriticalMutantsLived: with --critical, a critical package
// where a mutant lives runs the recorder, and every survivor there gets its
// reason; the removed issuer check ran and changed what the code computes.
// A survivor of another package gets none.
func TestRunTellsWhyCriticalMutantsLived(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "critical")
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, MemoryLimit: 1 << 30, Critical: []string{"./auth"}})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Effect{}
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			if m.Status == Lived {
				got[filepath.Base(m.File)+":"+place(m)] = m.Effect
			}
		}
	}
	want := map[string]Effect{
		"calc.go:7:7 CONDITIONALS_BOUNDARY": EffectUnknown,
		"auth.go:24:3 REMOVE_BLOCKS":        EffectRan,
		"auth.go:24:3 ZERO_RETURNS":         EffectRan,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRunTellsWhyCriticalMutantsLivedFromTheCache: a survivor whose outcome
// --cache-mutants takes from the last run gets its reason from the recorder
// as one that ran does, after a change that leaves the package's results
// unreusable as a whole.
func TestRunTellsWhyCriticalMutantsLivedFromTheCache(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "critical")
	opts := Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: t.TempDir(), CacheMutants: true, Critical: []string{"./auth"}}
	if _, err := Run(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	auth := filepath.Join(dir, "auth", "auth.go")
	src, err := os.ReadFile(auth) // #nosec G304 -- the copy of the fixture in this test's temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(auth, append(src, "\n// Changed after the first run.\n"...), 0o600); err != nil { // #nosec G703 -- the same file.
		t.Fatal(err)
	}
	pkgs, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]Effect{}
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			if m.Status == Lived {
				got[filepath.Base(m.File)+":"+place(m)] = m.Effect
			}
		}
	}
	want := map[string]Effect{
		"calc.go:7:7 CONDITIONALS_BOUNDARY": EffectUnknown,
		"auth.go:24:3 REMOVE_BLOCKS":        EffectRan,
		"auth.go:24:3 ZERO_RETURNS":         EffectRan,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRunCountsTheRunsOfABlockBody: a removed block counts as covered only
// when a test enters it, not when a test reaches the if around it.
func TestRunCountsTheRunsOfABlockBody(t *testing.T) {
	t.Parallel()
	got, err := run(t, "blocks", Options{Enable: []mutant.Kind{mutant.RemoveBlocks}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"10:3 REMOVE_BLOCKS if n < lo {}": Lived,
		"13:3 REMOVE_BLOCKS if n > hi {}": Killed,
		"21:3 REMOVE_BLOCKS if n < 0 {}":  NotCovered,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
}

// TestRunEmptiesLoopsAndSelectClausesAsSeparateBuildsDo: an emptied loop
// body that held one rewritten statement still builds, one that leaves its
// loop endless stops by the count, and a select clause no test checks
// lives, each with the outcome of a build of its own.
func TestRunEmptiesLoopsAndSelectClausesAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	got, err := run(t, "blocks", Options{Verify: 100, Enable: []mutant.Kind{mutant.RemoveBlocks}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"8:3 REMOVE_BLOCKS for _, x := range xs {}": Killed,
		"18:3 REMOVE_BLOCKS for n > 1 {}":           TimedOut,
		"29:3 REMOVE_BLOCKS case got := <-ch:":      Killed,
		"31:3 REMOVE_BLOCKS default:":               Lived,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
}

// TestRunRemovesAssignmentsAsSeparateBuildsDo: a removed assignment no
// test reads lives, one around a map element whose increment builds on its
// own is killed, and one that leaves a loop endless stops by the count, each
// with the outcome of a build of its own.
func TestRunRemovesAssignmentsAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	got, err := run(t, "assignments", Options{Verify: 100, Enable: []mutant.Kind{mutant.RemoveAssignments}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"20:2 REMOVE_ASSIGNMENTS removed": Killed,
		"21:2 REMOVE_ASSIGNMENTS removed": Lived,
		"31:2 REMOVE_ASSIGNMENTS removed": Killed,
		"32:2 REMOVE_ASSIGNMENTS removed": Lived,
		"33:2 REMOVE_ASSIGNMENTS removed": Lived,
		"40:3 REMOVE_ASSIGNMENTS removed": TimedOut,
		"41:3 REMOVE_ASSIGNMENTS removed": Killed,
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
}

// TestRunMakesTheBlockOfAnAssignmentLeftOut: a body of one assignment is
// REMOVE_ASSIGNMENTS' to remove, and with that kind left out REMOVE_BLOCKS
// still empties it.
func TestRunMakesTheBlockOfAnAssignmentLeftOut(t *testing.T) {
	t.Parallel()
	got, err := run(t, "statements", Options{Enable: []mutant.Kind{mutant.RemoveBlocks, mutant.RemoveAssignments}, Disable: []mutant.Kind{mutant.RemoveAssignments}})
	if err != nil {
		t.Fatal(err)
	}
	if k := "37:3 REMOVE_BLOCKS for _, x := range xs {}"; got[k] != Lived {
		t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], Lived, got)
	}
}

// TestRunRebuildsAPackageWhoseTestsFailOnlyWithTheMutantsSwitched: the
// helpers make a function larger, and a test that requires the compiler to
// inline it, as one of a hash function does, fails with no mutant active.
// gomagi then compiles the optional kinds one at a time, and when the
// tests still fail every mutant, so the tests see the original code
// around each one; it stops only when the tests fail without the helpers.
func TestRunRebuildsAPackageWhoseTestsFailOnlyWithTheMutantsSwitched(t *testing.T) {
	t.Parallel()
	for _, enable := range [][]mutant.Kind{nil, mutant.Optional} {
		progress := &notes{}
		got, err := run(t, "inlining", Options{Enable: enable, Observer: progress})
		if err != nil {
			t.Fatalf("with %v: %v\n%s", enable, err, progress)
		}
		for m, status := range got {
			if status != Killed && status != Lived {
				t.Errorf("with %v: %s is %v, want killed or lived", enable, m, status)
			}
		}
		if !strings.Contains(progress.String(), "rebuilt one at a time") {
			t.Errorf("with %v: no note of the mutants rebuilt one at a time:\n%s", enable, progress)
		}
	}
}

// TestRunSwitchesTheLiteralKindsAsSeparateBuildsDo: changed numbers,
// inverted booleans and changed strings run in the shared binary and give the outcome of a
// build of their own; the length limit no test reaches lives both ways.
func TestRunSwitchesTheLiteralKindsAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	got, err := run(t, "literals", Options{Verify: 100, Enable: []mutant.Kind{mutant.ChangeNumbers, mutant.InvertBooleans, mutant.ChangeStrings}})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"11:37 CHANGE_NUMBERS 8 + 1", "11:37 CHANGE_NUMBERS 8 - 1"} {
		if got[k] != Lived {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], Lived, got)
		}
	}
	for _, k := range []string{"5:14 INVERT_BOOLEANS false", "18:16 CHANGE_NUMBERS 3 + 1", "18:18 CHANGE_NUMBERS 100 - 1", "18:24 CHANGE_NUMBERS 30 + 1", "11:18 CHANGE_STRINGS \"gomagi\""} {
		if got[k] != Killed {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], Killed, got)
		}
	}
}

// TestRunSwitchesTheConditionKindsAsSeparateBuildsDo: forced conditions,
// dropped operands and dropped negations run in the shared binary, give
// the outcome of a build of their own, and find the case the tests leave
// out, which the default kinds miss.
func TestRunSwitchesTheConditionKindsAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	got, err := run(t, "conditions", Options{Verify: 100, Enable: []mutant.Kind{mutant.RemoveOperands, mutant.ForceConditions, mutant.RemoveNot}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"7:5 FORCE_CONDITIONS true":      Killed,
		"7:5 FORCE_CONDITIONS false":     Killed,
		"10:9 REMOVE_OPERANDS !locked":   Killed,
		"10:15 INVERT_LOGICAL ||":        Killed,
		"10:18 REMOVE_OPERANDS owner":    Lived,
		"10:18 REMOVE_NOT locked":        Killed,
		"16:14 FORCE_CONDITIONS false":   Killed,
		"16:16 CONDITIONALS_BOUNDARY <=": Killed,
		"16:16 CONDITIONALS_NEGATION >=": Killed,
		"16:28 INCREMENT_DECREMENT --":   Killed,
		"17:6 FORCE_CONDITIONS true":     Killed,
		"17:6 FORCE_CONDITIONS false":    Killed,
		"17:12 CONDITIONALS_BOUNDARY >=": Killed,
		"17:12 CONDITIONALS_NEGATION <=": Killed,
		"18:5 INCREMENT_DECREMENT --":    Killed,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRunSwitchesTheOptionalKindsAsSeparateBuildsDo: a removed call and a
// return of zero values run in the shared binary, and every one of them
// gives the outcome of a build of its own.
func TestRunSwitchesTheOptionalKindsAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	got, err := run(t, "statements", Options{Verify: 100, Enable: mutant.StatementKinds})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"15:2 REMOVE_CALLS removed":                       Killed,
		"16:2 REMOVE_CALLS removed":                       Lived,
		"19:32 REMOVE_ASSIGNMENTS removed":                Killed,
		"21:25 REMOVE_ASSIGNMENTS removed":                Lived,
		"21:32 INCREMENT_DECREMENT --":                    Lived,
		"26:3 REMOVE_BLOCKS for i, v := range b.items {}": Killed,
		"26:8 CONDITIONALS_NEGATION !=":                   Killed,
		"27:4 REMOVE_BLOCKS if v == s {}":                 Killed,
		"27:4 ZERO_RETURNS return 0, nil":                 Killed,
		"30:2 ZERO_RETURNS return 0, nil":                 Killed,
		"30:9 INVERT_NEGATIVES +":                         Lived,
		"37:3 REMOVE_ASSIGNMENTS removed":                 Lived,
		"39:2 ZERO_RETURNS return nil":                    Lived,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// TestRunSwitchesEveryOptionalKindAsSeparateBuildsDo: each switched mutant
// of every optional kind, the operator families, removed statements and
// nil errors among them, gives the outcome of a build of its own.
func TestRunSwitchesEveryOptionalKindAsSeparateBuildsDo(t *testing.T) {
	t.Parallel()
	// The kinds every run makes have tests of their own; leaving them out
	// keeps the separate builds, slow on a Windows runner, to the kinds
	// only --include-mutators makes, which the four fixtures hold.
	var always []mutant.Kind
	for _, k := range mutant.Kinds {
		if !slices.Contains(mutant.Optional, k.Kind) {
			always = append(always, k.Kind)
		}
	}
	// Each fixture builds its mutants one by one, so they run side by
	// side. Cleanup runs once all four have.
	var mu sync.Mutex
	seen := map[mutant.Kind]bool{}
	t.Cleanup(func() {
		for _, k := range mutant.Optional {
			if !seen[k] {
				t.Errorf("no fixture has a mutant of %s", k)
			}
		}
	})
	for _, fixture := range []string{"ops", "statements", "flows", "calls"} {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			mutants, err := runMutants(t, fixture, Options{Verify: 10000, Enable: mutant.Optional, Disable: always})
			if err != nil {
				t.Fatalf("%s: %v", fixture, err)
			}
			mu.Lock()
			for _, m := range mutants {
				seen[m.Kind] = true
			}
			mu.Unlock()
			// --verify compares the outcomes only, so it cannot see a
			// rewrite that did not compile and sent its mutants to
			// separate builds.
			checkSwitched(t, fixture, mutants)
		})
	}
}

// TestRunKillsEveryMutantOfTheCallsFixture: the tests of the calls fixture
// check every place a kind of its own changes, so a mutant that lived would
// be one switched or built wrong: a negated condition, a forced return, a
// detached context, a removed break or continue, min and max or a library
// call swapped, a buffered channel or an empty slice. Every mutant is
// switched at run time: one rebuilt alone would mean the rewritten source
// did not compile, as when the empty slice of a named type returned as
// []byte, or min of a type another package does not export, was spelled
// wrong.
func TestRunKillsEveryMutantOfTheCallsFixture(t *testing.T) {
	t.Parallel()
	kinds := []mutant.Kind{mutant.NegateConditions, mutant.TrueReturns, mutant.DetachContexts, mutant.RemoveLoopCtrl, mutant.SwapMinMax, mutant.SwapCalls, mutant.BufferChannels, mutant.EmptyReturns}
	var always []mutant.Kind
	for _, k := range mutant.Kinds {
		if !slices.Contains(kinds, k.Kind) {
			always = append(always, k.Kind)
		}
	}
	mutants, err := runMutants(t, "calls", Options{Enable: kinds, Disable: always})
	if err != nil {
		t.Fatal(err)
	}
	checkSwitched(t, "calls", mutants)
	seen := map[mutant.Kind]int{}
	for _, m := range mutants {
		seen[m.Kind]++
		if m.Status != Killed {
			t.Errorf("%s %s: %s, want KILLED", place(m), m.To, m.Status)
		}
	}
	for _, k := range kinds {
		if seen[k] == 0 {
			t.Errorf("no mutant of %s", k)
		}
	}
}

// TestRunOnCodeWrittenInRareWays runs the odd fixture with every kind and
// every mutant verified against a build of its own. The fixture hides
// int, bool, true and false behind parameters, joins values of a boolean
// type of its own with && and ||, adds values of a type parameter that
// allows strings, computes what a case of a select sends, reads a field
// before the call that changes it, and counts in a variable nothing
// reads. Each of these used to send mutants to separate builds, report
// one that tests ran as NOT COVERED, or give another outcome than the
// mutant compiled alone.
func TestRunOnCodeWrittenInRareWays(t *testing.T) {
	t.Parallel()
	mutants, err := runMutants(t, "odd", Options{Verify: 10000, Enable: mutant.Optional})
	if err != nil {
		t.Fatal(err)
	}
	// Lines 68 and 77 are the two whose mutants a helper cannot hold: the
	// read before the call, and the only use of a variable. Line 86
	// returns a variable that nothing else reads.
	const ahead, tally, offer, positive = 68, 77, 49, 86
	seen := map[int]bool{}
	for _, m := range mutants {
		seen[m.Line] = true
		switch {
		case m.Line == ahead && m.Kind == mutant.ArithmeticBase && !m.Rebuilt:
			t.Errorf("%s %s was switched: a helper reads c.n before Next runs", place(m), m.To)
		case m.Line == tally && m.Kind == mutant.RemoveSelfAssignments && m.Status != NotViable:
			t.Errorf("%s %s is %s, want NOT VIABLE: it leaves seen unused", place(m), m.To, m.Status)
		case m.Line == positive && m.Kind == mutant.NilErrors && m.Status != Killed:
			t.Errorf("%s %s is %s, want KILLED by TestPositive", place(m), m.To, m.Status)
		case m.Line == offer && m.Status == NotCovered:
			t.Errorf("%s %s %s is NOT COVERED, but TestOffer runs the select", m.Kind, place(m), m.To)
		case m.Line < ahead && m.Rebuilt && m.Kind != mutant.RemoveNot && m.Kind != mutant.RemoveOperands && m.Kind != mutant.ForceConditions &&
			m.Kind != mutant.NegateConditions && m.Kind != mutant.InvertBooleans && m.Kind != mutant.TrueReturns && m.Kind != mutant.ZeroReturns:
			// The kinds named force a boolean of the type Level, which no
			// helper returns.
			t.Errorf("%s %s %s was rebuilt alone, not switched", m.Kind, place(m), m.To)
		}
	}
	for _, line := range []int{ahead, tally, offer, positive} {
		if !seen[line] {
			t.Errorf("no mutant on line %d", line)
		}
	}
}

// TestRunStopsAGotoLoopByTheCount: a mutant that makes a loop written with
// a label and goto endless stops by the count of the loop's iterations, as
// one that makes a for statement endless does, and does not wait for the
// time limit.
func TestRunStopsAGotoLoopByTheCount(t *testing.T) {
	t.Parallel()
	var n notes
	// A step of 0 leaves the loop where it is, and the mutant itself runs
	// once, before the loop. An i-- in Steps would run three hundred million
	// times before its own count stopped it, so that kind is left out.
	got, err := run(t, "gotoloop", Options{Observer: &n, Enable: []mutant.Kind{mutant.ChangeNumbers}, Disable: []mutant.Kind{mutant.IncrementDecrement}})
	if err != nil {
		t.Fatal(err)
	}
	if k := "7:24 CHANGE_NUMBERS 1 - 1"; got[k] != TimedOut {
		t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], TimedOut, got)
	}
	// A loop that ends is not stopped, however often it comes back: the
	// count allows a hundred times the iterations of a run without a mutant.
	if k := "24:7 CONDITIONALS_BOUNDARY <="; got[k] != Killed {
		t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], Killed, got)
	}
	// Nor is a function that comes to a label once a call, called two
	// million times: n < 0 -> n <= 0 skips adding a zero, and n%2 == 1 ->
	// n%2 != 1 halves 1 to 0.
	for k, w := range map[string]Status{"36:7 CONDITIONALS_BOUNDARY <=": Lived, "45:9 CONDITIONALS_NEGATION !=": Killed} {
		if got[k] != w {
			t.Errorf("%s: got %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
	all := n.String()
	if !strings.Contains(all, "stopped as endless loops") {
		t.Errorf("no run stopped by the count:\n%s", all)
	}
	if strings.Contains(all, "hit the time limit") {
		t.Errorf("a run waited for the time limit:\n%s", all)
	}
}

// TestRunCountsWhatGoTestWouldWhenTestMainHidesTheResult: a TestMain that
// drops the result of m.Run() and calls os.Exit(0) leaves go test passing
// whatever the tests find, so its mutants live, in the shared binary as in
// a build of their own.
func TestRunCountsWhatGoTestWouldWhenTestMainHidesTheResult(t *testing.T) {
	t.Parallel()
	got, err := run(t, "hidemain", Options{Verify: 100})
	if err != nil {
		t.Fatal(err)
	}
	if k := "5:35 ARITHMETIC_BASE -"; got[k] != Lived || len(got) != 1 {
		t.Errorf("got %v, want only %s to live", got, k)
	}
}

// TestRunLetsLiveAMutantThatOnlyFailsOnWhatEarlierRunsLeft: a serving
// process keeps the package variables earlier runs wrote. A mutant that
// empties Reset fails TestAdd there and passes it in a process of its own,
// where the total starts at zero, as it does under go test.
func TestRunLetsLiveAMutantThatOnlyFailsOnWhatEarlierRunsLeft(t *testing.T) {
	t.Parallel()
	got, err := run(t, "resetstate", Options{Enable: []mutant.Kind{mutant.RemoveCalls, mutant.RemoveAssignments}})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"11:10 ARITHMETIC_BASE /":         Killed,
		"16:8 INVERT_ASSIGNMENTS -=":      Killed,
		"16:8 REMOVE_SELF_ASSIGNMENTS =":  Lived,
		"16:2 REMOVE_ASSIGNMENTS removed": Killed,
		"22:2 REMOVE_CALLS removed":       Lived,
		"26:2 REMOVE_ASSIGNMENTS removed": Lived,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// TestRunLetsLiveAMutantThatOnlyFailsOnWhatItsTestLeft: the test of
// leftstate counts its runs in a package variable of the test file and
// calls Add and Sub with the count. Under go test the count is zero and
// both mutants live. A serving process runs the test once for each mutant,
// and the second run used to fail with the mutant and pass without it.
func TestRunLetsLiveAMutantThatOnlyFailsOnWhatItsTestLeft(t *testing.T) {
	t.Parallel()
	got, err := run(t, "leftstate", Options{Workers: 1, serveAlways: true})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Status{
		"10:11 ARITHMETIC_BASE -": Lived,
		"15:11 ARITHMETIC_BASE +": Lived,
	}
	if !maps.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

// TestRunPassesTheMutantToAProcessWithItsOwnEnvironment: the test of
// ownenv starts its binary again with cmd.Env holding one variable, and
// only that process calls Double with a value that tells the mutant
// apart. It used to run without the mutant, which lived. A serving process
// passes nothing, and the mutant that lives there runs again in a process
// of its own.
func TestRunPassesTheMutantToAProcessWithItsOwnEnvironment(t *testing.T) {
	t.Parallel()
	if schemata.PassDir() != gotool.PassDir() || schemata.EnvParent != gotool.EnvParent {
		t.Fatalf("the rewritten package reads %s in %s, and gomagi sets %s and removes from %s",
			schemata.EnvParent, schemata.PassDir(), gotool.EnvParent, gotool.PassDir())
	}
	for name, o := range map[string]Options{"a process per run": {Workers: 1}, "a serving process": {Workers: 1, serveAlways: true}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := run(t, "ownenv", o)
			if err != nil {
				t.Fatal(err)
			}
			if want := map[string]Status{"7:11 ARITHMETIC_BASE /": Killed}; !maps.Equal(got, want) {
				t.Errorf("got  %v\nwant %v", got, want)
			}
		})
	}
}

// TestRunStopsAMutantCompiledOnItsOwnByItsMemory: where gomagi does not
// read the memory of a test process, as outside Linux, a binary compiled
// for one mutant has to watch its own. The mutant of growalone appends
// without end and used to grow until the time limit.
func TestRunStopsAMutantCompiledOnItsOwnByItsMemory(t *testing.T) {
	t.Parallel()
	mutants, err := runMutants(t, "growalone", Options{MemoryLimit: 64 << 20, noWatch: true, Disable: []mutant.Kind{mutant.ConditionalsNegation, mutant.InvertAssignments}})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(mutants, func(m Mutant) bool { return m.Rebuilt })
	if i < 0 || mutants[i].Line != 6 || mutants[i].To != "-" {
		t.Fatalf("got %+v, want the mutant of step compiled on its own", mutants)
	}
	if m := mutants[i]; m.Status != Killed || !m.OutOfMemory {
		t.Errorf("status %s, out of memory %t, want KILLED by the memory limit", m.Status, m.OutOfMemory)
	}
}
