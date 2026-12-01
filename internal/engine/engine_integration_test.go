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

func outcomes(t *testing.T, fixture string, o Options) map[string]Status {
	t.Helper()
	// A copy of the sources per run: partcollide holds a lock file in its
	// directory, and the fixture runs several times at once, here and in
	// other tests.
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
			if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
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
