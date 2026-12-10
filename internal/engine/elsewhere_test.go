package engine

import (
	"context"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

// runElsewhereFixture runs the elsewhere fixture, whose package limit has
// survivors that the tests of price, which imports it, kill, and returns
// limit's mutants by place and change with the package each was killed in.
func runElsewhereFixture(t *testing.T, skipSuite bool) (map[string]string, []string) {
	t.Helper()
	defer slot()()
	dir := copyFixture(t, "elsewhere")
	var progress notes
	pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./..."}, Workers: 2, MemoryLimit: 1 << 30, SkipSuite: skipSuite, Observer: &progress})
	if err != nil {
		t.Fatalf("%v\n%s", err, strings.Join(progress.lines, "\n"))
	}
	got := map[string]string{}
	for _, p := range pkgs {
		if p.ImportPath != "example.com/elsewhere/limit" {
			continue
		}
		for _, m := range p.Mutants {
			got[place(m)+" "+m.To] = strings.TrimSpace(string(m.Status) + " " + m.KilledIn + " " + strings.Join(m.KilledBy, ","))
		}
	}
	return got, progress.lines
}

func TestRunKillsSurvivorsWithTheTestsOfAnImporter(t *testing.T) {
	t.Parallel()
	got, progress := runElsewhereFixture(t, false)
	want := map[string]string{
		// Sum(0, 0) is 0 with a subtraction too; price's tests add others.
		"8:11 ARITHMETIC_BASE -": "KILLED example.com/elsewhere/price TestDiscount",
		// No test of limit calls Floor; price's tests do, and a floor at
		// the same value gives the same price.
		"14:7 CONDITIONALS_BOUNDARY <=": "NOT COVERED",
		"14:7 CONDITIONALS_NEGATION >=": "KILLED example.com/elsewhere/price TestDiscount",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	note := "2 mutants that the tests of their own package let live or never reached were killed by the tests of another package"
	if !slices.Contains(progress, note) {
		t.Errorf("the progress lacks %q:\n%s", note, strings.Join(progress, "\n"))
	}
}

func TestRunLeavesOtherPackagesOutWithCoveringOnly(t *testing.T) {
	t.Parallel()
	got, _ := runElsewhereFixture(t, true)
	want := map[string]string{
		"8:11 ARITHMETIC_BASE -":        "LIVED",
		"14:7 CONDITIONALS_BOUNDARY <=": "NOT COVERED",
		"14:7 CONDITIONALS_NEGATION >=": "NOT COVERED",
	}
	if !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSurvivors(t *testing.T) {
	t.Parallel()
	res := Package{Mutants: []Mutant{
		{ID: 1, Status: Lived},
		{ID: 2, Status: Killed},
		{ID: 3, Status: NotCovered},
		{ID: 4, Status: Lived, Rebuilt: true},
		{ID: 5, Status: TimedOut},
		{ID: 6, Status: NotViable},
	}}
	if got, want := survivors(res), []int{1, 3}; !slices.Equal(got, want) {
		t.Errorf("survivors = %v, want %v", got, want)
	}
}

func TestSurvivorSites(t *testing.T) {
	t.Parallel()
	sites := []mutant.Site{
		{Line: 1, Fallback: true, Mutants: []mutant.Mutant{{ID: 1}, {ID: 2}}},
		{Line: 2, Mutants: []mutant.Mutant{{ID: 3}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 4}, {ID: 5}}},
	}
	got := survivorSites(sites, []int{2, 5})
	want := []mutant.Site{
		{Line: 1, Mutants: []mutant.Mutant{{ID: 2}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 5}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("survivorSites = %+v, want %+v", got, want)
	}
	if len(sites[0].Mutants) != 2 {
		t.Errorf("survivorSites changed its input: %+v", sites[0])
	}
}

func TestLinking(t *testing.T) {
	t.Parallel()
	p := &load.Package{ImportPath: "m/p", ModuleDir: "/m"}
	testers := []gotool.TestDeps{
		{ImportPath: "m/z", ModuleDir: "/m", Deps: []string{"m/p"}},
		{ImportPath: "m/p", ModuleDir: "/m", Deps: []string{"m/p"}},
		{ImportPath: "m/q", ModuleDir: "/m", Deps: []string{"fmt"}},
		{ImportPath: "o/a", ModuleDir: "/o", Deps: []string{"m/p"}},
		{ImportPath: "m/a", ModuleDir: "/m", Deps: []string{"fmt", "m/p"}},
	}
	var got []string
	for _, t := range linking(testers, p) {
		got = append(got, t.ImportPath)
	}
	if want := []string{"m/a", "m/z"}; !slices.Equal(got, want) {
		t.Errorf("linking = %v, want %v", got, want)
	}
}
