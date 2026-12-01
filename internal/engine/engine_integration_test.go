package engine

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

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

func outcomes(t *testing.T, fixture string, o Options) map[string]Status {
	t.Helper()
	dir := copyFixture(t, fixture)
	o.Dir, o.Patterns, o.MemoryLimit = dir, []string{"."}, 1<<30
	if o.Workers == 0 {
		o.Workers = 2
	}
	pkgs, err := Run(context.Background(), o)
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

// metamorphic runs fixture six times and checks every relation on the
// outcomes: a second default run, --workers 1 and 4, --covering-only, and
// the odd lines alone, as --diff would select them.
func metamorphic(t *testing.T, fixture string) {
	t.Helper()
	t.Parallel()
	first := outcomes(t, fixture, Options{})
	if second := outcomes(t, fixture, Options{}); !maps.Equal(first, second) {
		t.Errorf("the first run gives\n%v\nthe second gives\n%v", first, second)
	}
	one, four := outcomes(t, fixture, Options{Workers: 1}), outcomes(t, fixture, Options{Workers: 4})
	if !maps.Equal(one, four) {
		t.Errorf("--workers 1 gives\n%v\n--workers 4 gives\n%v", one, four)
	}
	// --covering-only skips the whole-suite check, so it can only turn a
	// kill into a survivor.
	covering := outcomes(t, fixture, Options{SkipSuite: true})
	if len(first) != len(covering) {
		t.Fatalf("%d mutants with the whole suite, %d with --covering-only", len(first), len(covering))
	}
	for m, c := range covering {
		if w := first[m]; c != w && (c != Lived || w != Killed) {
			t.Errorf("%s: %s with --covering-only, %s with the whole suite", m, c, w)
		}
	}
	// Whatever lines --diff keeps, their mutants end as in a run of every
	// line.
	odd := outcomes(t, fixture, Options{Include: func(_ string, line int) bool { return line%2 == 1 }})
	for m, s := range odd {
		if first[m] != s {
			t.Errorf("%s: %s on odd lines only, %s in the whole run", m, s, first[m])
		}
	}
}

// Each fixture is a test of its own, so a mutation run of gomagi selects
// the one whose coverage reaches a mutant instead of all of them.

func TestRunIsMetamorphicOnCalc(t *testing.T)        { metamorphic(t, "calc") }
func TestRunIsMetamorphicOnState(t *testing.T)       { metamorphic(t, "state") }
func TestRunIsMetamorphicOnGrouped(t *testing.T)     { metamorphic(t, "grouped") }
func TestRunIsMetamorphicOnDependent(t *testing.T)   { metamorphic(t, "dependent") }
func TestRunIsMetamorphicOnPartcollide(t *testing.T) { metamorphic(t, "partcollide") }
func TestRunIsMetamorphicOnApartdep(t *testing.T)    { metamorphic(t, "apartdep") }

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
	}{
		// Measured 2026-12-01: calc 3 builds and 38 to 40 runs (its
		// endless-loop mutant and the scheduling move a run or two), grouped
		// 2 and 17, ops 3 and 42. The bounds leave a tenth for that noise.
		{"calc", 3, 44},
		{"grouped", 2, 19},
		{"ops", 3, 46},
	}
	for _, c := range cases {
		t.Run(c.fixture, func(t *testing.T) {
			t.Parallel()
			dir := copyFixture(t, c.fixture)
			pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30})
			if err != nil {
				t.Fatal(err)
			}
			t.Logf("%s: %d builds, %d test runs", c.fixture, pkgs[0].Builds, pkgs[0].Runs)
			if pkgs[0].Builds > c.builds || pkgs[0].Runs > c.starts {
				t.Errorf("%d builds and %d test runs, want at most %d and %d", pkgs[0].Builds, pkgs[0].Runs, c.builds, c.starts)
			}
		})
	}
}
