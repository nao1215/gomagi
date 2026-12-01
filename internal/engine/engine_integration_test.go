package engine

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// The outcome of a mutant has no oracle, but changing how gomagi runs must
// not change it. These metamorphic relations run each fixture twice, once
// with the option changed, and compare the outcomes mutant by mutant.

// metamorphicFixtures hold every behavior the relations could disturb:
// operators of each kind and an endless loop (calc), a kill only the whole
// suite makes (state), whole-suite groups that split (grouped), a test that
// needs another (dependent), a test that collides with copies of itself
// (partcollide) and a colliding test another test needs (apartdep).
var metamorphicFixtures = []string{"calc", "state", "grouped", "dependent", "partcollide", "apartdep"}

// copyFixture copies the sources of testdata/fixture into a new directory:
// partcollide holds a lock file in its directory, and a fixture runs
// several times at once, here and in other tests.
func copyFixture(t *testing.T, fixture string) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join("..", "..", "testdata", fixture)
	entries, err := os.ReadDir(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if name := e.Name(); name == "go.mod" || filepath.Ext(name) == ".go" {
			b, err := os.ReadFile(filepath.Join(src, name)) // #nosec G304 -- a fixture of this repository.
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil { // #nosec G703 -- a name read from the fixture directory.
				t.Fatal(err)
			}
		}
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

func TestRunGivesTheSameOutcomesWithAnyNumberOfWorkers(t *testing.T) {
	t.Parallel()
	for _, fixture := range metamorphicFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			one := outcomes(t, fixture, Options{Workers: 1})
			four := outcomes(t, fixture, Options{Workers: 4})
			if !maps.Equal(one, four) {
				t.Errorf("--workers 1 gives\n%v\n--workers 4 gives\n%v", one, four)
			}
		})
	}
}

func TestRunGivesTheSameOutcomesTwice(t *testing.T) {
	t.Parallel()
	for _, fixture := range metamorphicFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			first := outcomes(t, fixture, Options{})
			second := outcomes(t, fixture, Options{})
			if !maps.Equal(first, second) {
				t.Errorf("the first run gives\n%v\nthe second gives\n%v", first, second)
			}
		})
	}
}

// TestRunCoveringOnlyKillsNoMoreThanTheWholeSuite: --covering-only skips the
// whole-suite check, so it can only turn a kill into a survivor.
func TestRunCoveringOnlyKillsNoMoreThanTheWholeSuite(t *testing.T) {
	t.Parallel()
	for _, fixture := range metamorphicFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			whole := outcomes(t, fixture, Options{})
			covering := outcomes(t, fixture, Options{SkipSuite: true})
			if len(whole) != len(covering) {
				t.Fatalf("%d mutants with the whole suite, %d with --covering-only", len(whole), len(covering))
			}
			for m, c := range covering {
				w := whole[m]
				if c != w && (c != Lived || w != Killed) {
					t.Errorf("%s: %s with --covering-only, %s with the whole suite", m, c, w)
				}
			}
		})
	}
}

// TestRunGivesASubsetOfLinesTheirWholeRunOutcomes: --diff keeps the sites
// on changed lines; whatever lines it keeps, their mutants end as they do
// in a run of every line.
func TestRunGivesASubsetOfLinesTheirWholeRunOutcomes(t *testing.T) {
	t.Parallel()
	for _, fixture := range metamorphicFixtures {
		t.Run(fixture, func(t *testing.T) {
			t.Parallel()
			whole := outcomes(t, fixture, Options{})
			odd := outcomes(t, fixture, Options{Include: func(_ string, line int) bool { return line%2 == 1 }})
			for m, s := range odd {
				if whole[m] != s {
					t.Errorf("%s: %s on odd lines only, %s in the whole run", m, s, whole[m])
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
	}{
		// Measured 2026-12-01: calc 3 builds and 38 to 40 runs (its
		// endless-loop mutant and the scheduling move a run or two), grouped
		// 2 and 19, ops 3 and 42. The bounds leave a tenth for that noise.
		{"calc", 3, 44},
		{"grouped", 2, 21},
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
