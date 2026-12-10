package engine

import (
	"context"
	"errors"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/coverage"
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

func TestLinkedTo(t *testing.T) {
	t.Parallel()
	pkgs := []load.Package{
		{ImportPath: "m/p", ModuleDir: "/m"},
		{ImportPath: "m/q", ModuleDir: "/m"},
		{ImportPath: "m/r", ModuleDir: "/m"},
		{ImportPath: "o/s", ModuleDir: "/o"},
	}
	l := &testerList{done: make(chan struct{}), testers: []gotool.TestDeps{
		{ImportPath: "m/p", ModuleDir: "/m", Deps: []string{"fmt", "m/r", "m/p", "o/s", "m/q", "m/x"}},
		{ImportPath: "m/q", ModuleDir: "/m", Deps: []string{"fmt"}},
	}}
	close(l.done)
	r := &runner{testers: l, byPath: map[string]*load.Package{}}
	for i := range pkgs {
		r.byPath[pkgs[i].ImportPath] = &pkgs[i]
	}
	// Itself, a package without mutants and one of another module are left
	// out.
	if got, want := r.linkedTo(t.Context(), &pkgs[0]), []string{"m/q", "m/r"}; !slices.Equal(got, want) {
		t.Errorf("linkedTo(m/p) = %v, want %v", got, want)
	}
	if got := r.linkedTo(t.Context(), &pkgs[1]); len(got) != 0 {
		t.Errorf("linkedTo(m/q) = %v, want none", got)
	}
	if got := (&runner{}).linkedTo(t.Context(), &pkgs[0]); len(got) != 0 {
		t.Errorf("linkedTo without go list = %v, want none", got)
	}
}

func TestReachedNeedsTheTestsOfEverySite(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		started     bool
		suiteFailed bool
		want        bool
	}{
		{name: "measured", want: true},
		{name: "started a process", started: true},
		{name: "suite failed with coverage", suiteFailed: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := &runner{}
			u := &unit{pkg: &load.Package{ImportPath: "m/q"}, linked: []string{"m/p"}, tests: []string{"TestA"}, duration: make([]time.Duration, 1), started: c.started}
			if c.suiteFailed {
				r.addSuiteReach(u, nil, false)
			}
			r.finishReach(u)
			if got := r.reached("m/q") != nil; got != c.want {
				t.Errorf("reached = %v, want %v", got, c.want)
			}
		})
	}
	if (&runner{}).reached("m/q") != nil {
		t.Error("reached a package whose tests never ran")
	}
}

func TestCoveringJobs(t *testing.T) {
	t.Parallel()
	p := &load.Package{ImportPath: "m/p", Sites: []mutant.Site{
		{Line: 1, Mutants: []mutant.Mutant{{ID: 1}}},
		{Line: 2, Mutants: []mutant.Mutant{{ID: 2}, {ID: 3}}},
		{Line: 3, Mutants: []mutant.Mutant{{ID: 4}}},
	}}
	reach := &testerReach{
		tests:    []string{"TestSlow", "TestQuick", "TestNone"},
		duration: []time.Duration{3 * time.Second, time.Second, time.Second},
		sites: map[string][][]testRun{"m/p": {
			{{test: 0, runs: 1}},
			{{test: 0, runs: 2, loops: 5}, {test: 1, runs: 3, loops: 7}},
			nil,
		}},
	}
	// The survivors are 3 and 4: the site of 4 no test of q ran.
	u := &unit{pkg: p, sites: survivorSites(p.Sites, []int{3, 4})}
	got := coveringJobs(u, p, reach)
	want := []elsewhereJob{{
		site: 0, id: 3, only: []string{"TestQuick", "TestSlow"}, runs: 5, loops: 12,
		timeout: 4*time.Second*timeoutFactor + freshSlack,
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coveringJobs = %+v, want %+v", got, want)
	}
	// The whole suite reached the site of 4: it runs the whole suite.
	reach.full = 9 * time.Second
	reach.suite = map[string][]testRun{"m/p": {{}, {}, {runs: 4, loops: 2}}}
	got = coveringJobs(u, p, reach)
	want = append(want, elsewhereJob{site: 1, id: 4, runs: 4, loops: 2, timeout: 9*time.Second*timeoutFactor + freshSlack})
	if !reflect.DeepEqual(got, want) {
		t.Errorf("coveringJobs with the suite = %+v, want %+v", got, want)
	}
}

func TestAddSuiteReachKeepsOnlySitesNoTestRanAlone(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	p := &load.Package{ImportPath: "m/p", Dir: dir, Sites: []mutant.Site{
		{File: file, Line: 2, Column: 1, AnchorLine: 2, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 1}}},
		{File: file, Line: 3, Column: 1, AnchorLine: 3, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 2}}},
		{File: file, Line: 4, Column: 1, AnchorLine: 4, AnchorColumn: 1, Mutants: []mutant.Mutant{{ID: 3}}},
	}}
	r := &runner{byPath: map[string]*load.Package{"m/p": p}}
	u := &unit{pkg: &load.Package{ImportPath: "m/q"}, linked: []string{"m/p"}}
	alone, err := coverage.ParseEach([]byte("mode: count\nm/p/p.go:2.1,2.9 1 3\n"), map[string]string{"m/p": dir})
	if err != nil {
		t.Fatal(err)
	}
	r.addReach(u, 0, alone)
	suite, err := coverage.ParseEach([]byte("mode: count\nm/p/p.go:2.1,2.9 1 5\nm/p/p.go:3.1,3.9 1 7\n"), map[string]string{"m/p": dir})
	if err != nil {
		t.Fatal(err)
	}
	r.addSuiteReach(u, suite, true)
	got := r.reach["m/q"]
	if want := [][]testRun{{{test: 0, runs: 3}}, nil, nil}; !reflect.DeepEqual(got.sites["m/p"], want) {
		t.Errorf("sites = %+v, want %+v", got.sites["m/p"], want)
	}
	if want := []testRun{{}, {runs: 7}, {}}; !reflect.DeepEqual(got.suite["m/p"], want) {
		t.Errorf("suite = %+v, want %+v", got.suite["m/p"], want)
	}
}

func TestMarkKillsCountsAMutantOnce(t *testing.T) {
	t.Parallel()
	res := &Package{ImportPath: "m/p", Mutants: []Mutant{{ID: 1, Status: Lived}, {ID: 2, Status: NotCovered}}}
	var progress notes
	r := &runner{opts: Options{Observer: &progress}}
	first := elsewherePair{t: gotool.TestDeps{ImportPath: "m/a"}, kills: map[int][]string{1: {"TestA"}}}
	second := elsewherePair{t: gotool.TestDeps{ImportPath: "m/b"}, kills: map[int][]string{1: {"TestB"}, 2: {"TestB"}}, err: errors.New("boom")}
	if n := r.markKills(res, first) + r.markKills(res, second); n != 2 {
		t.Errorf("marked %d, want 2", n)
	}
	want := []Mutant{
		{ID: 1, Status: Killed, KilledBy: []string{"TestA"}, KilledIn: "m/a"},
		{ID: 2, Status: Killed, KilledBy: []string{"TestB"}, KilledIn: "m/b"},
	}
	if !reflect.DeepEqual(res.Mutants, want) {
		t.Errorf("mutants = %+v, want %+v", res.Mutants, want)
	}
	if note := "m/p: the survivors did not run with the tests of m/b: boom"; !slices.Contains(progress.lines, note) {
		t.Errorf("the progress lacks %q: %v", note, progress.lines)
	}
}
