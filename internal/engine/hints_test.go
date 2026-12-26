package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

func TestHintsNameWhatTookTheTimeAndTheTestsTraits(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests:    []string{"TestFast", "TestSleep", "TestPort", "TestOrder"},
		duration: []time.Duration{10 * time.Millisecond, 10 * time.Second, time.Second, time.Second},
		collides: []bool{false, false, true, false},
		flaky:    []string{"TestFast", "TestOrder"},
		broken:   []string{"TestOrder"},
	}
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	sel := func(names ...string) gotool.Run { return gotool.Run{Args: gotool.Selection{Only: names}.Args()} }
	for range 6 {
		u.charge(sel("TestFast", "TestSleep"), 1, ago(10*time.Second))
	}
	u.charge(sel("TestFast"), 2, ago(time.Second))
	u.charge(gotool.Run{Resident: []string{"TestFast"}}, 3, ago(40*time.Second))
	mutants := []Mutant{{ID: 1, Status: Lived}, {ID: 2, Status: Killed}, {ID: 3, File: "/m/p/p.go", Line: 7, Column: 2, Status: TimedOut}}
	got := u.hints(mutants)
	var kinds []HintKind
	for _, h := range got {
		kinds = append(kinds, h.Kind)
	}
	want := []HintKind{HintSlowTest, HintBlocking, HintColliding, HintFlaky, HintOrder}
	if strings.Join(toStrings(kinds), " ") != strings.Join(toStrings(want), " ") {
		t.Fatalf("kinds %v, want %v", kinds, want)
	}
	// TestSleep took almost all of the six runs it shared with TestFast.
	// TestFast took more than 20% too, in the run of the mutant that
	// blocked, but it is not slow alone, so it is not named.
	if len(got[0].Tests) != 1 || got[0].Tests[0] != "TestSleep" || !strings.Contains(got[0].Text, "6 runs of 10s") {
		t.Errorf("slow test hint %+v", got[0])
	}
	if !strings.Contains(got[1].Text, "p.go:7:2") {
		t.Errorf("blocking hint %q", got[1].Text)
	}
	if got[3].Tests[0] != "TestFast" || len(got[3].Tests) != 1 {
		t.Errorf("a test that no longer runs is not flaky as well: %v", got[3].Tests)
	}
}

func TestHintsAreQuietWhenNothingStandsOut(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB"}, duration: []time.Duration{time.Second, time.Second}, collides: []bool{false, false}}
	for id := range 20 {
		u.charge(gotool.Run{Args: gotool.Selection{Only: []string{"TestA", "TestB"}}.Args()}, id+1, time.Now().Add(-time.Second))
	}
	if got := u.hints(nil); len(got) != 0 {
		t.Errorf("hints %+v, want none for tests that each took half of 20s", got)
	}
}

func toStrings(kinds []HintKind) []string {
	out := make([]string, len(kinds))
	for i, k := range kinds {
		out[i] = string(k)
	}
	return out
}

func TestHintsThresholds(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                string
		spent, total, alone time.Duration
		want                bool
	}{
		{"below minimum", 10*time.Second - time.Nanosecond, 20 * time.Second, 4 * time.Second, false},
		{"at minimum and share", 10 * time.Second, 50 * time.Second, 4 * time.Second, true},
		{"below share", 10 * time.Second, 50*time.Second + time.Second, 4 * time.Second, false},
		{"below slow ratio", 10 * time.Second, 50 * time.Second, 4*time.Second - time.Nanosecond, false},
		{"above thresholds", 20 * time.Second, 50 * time.Second, 5 * time.Second, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestFast", "TestMiddle", "TestSlow"}, duration: []time.Duration{time.Second, time.Second, c.alone}, costs: costs{total: c.total, tests: map[string]*testCost{"TestSlow": {spent: c.spent, runs: 2}}}}
			got := u.hints(nil)
			if (len(got) == 1) != c.want {
				t.Fatalf("hints = %+v, want hint %t", got, c.want)
			}
			if c.want && (got[0].Spent != c.spent || got[0].Kind != HintSlowTest) {
				t.Errorf("hint = %+v", got[0])
			}
		})
	}
}

func TestHintsSortAndLimitSlowTests(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestC", "TestB", "TestD", "TestFast"}, duration: []time.Duration{4005 * time.Millisecond, 4 * time.Second, 4 * time.Second, 4 * time.Second, time.Second}, excluded: []bool{true, true, true, true, false}, costs: costs{total: 100 * time.Second, tests: map[string]*testCost{"TestD": {spent: 20 * time.Second, runs: 2}, "TestC": {spent: 20 * time.Second, runs: 3}, "TestB": {spent: 20 * time.Second, runs: 4}, "TestA": {spent: 25 * time.Second, runs: 5}}, mutants: map[int]time.Duration{7: 30 * time.Second, 8: time.Second, 9: 5 * time.Second}}}
	got := u.hints([]Mutant{{ID: 7, File: "p.go", Line: 3, Column: 4, Status: TimedOut}, {ID: 8, Status: Killed}, {ID: 9, File: "q.go", Line: 5, Column: 6, Status: TimedOut}})
	want := []string{"p.go:3:4, q.go:5:6: mutants blocked until the time limit, 35% of the mutants' time", "TestA: 5 runs of 4.01s, 25% of the mutants' time", "TestB: 4 runs of 4s, 20% of the mutants' time", "TestC: 3 runs of 4s, 20% of the mutants' time"}
	if len(got) != len(want) {
		t.Fatalf("hints = %+v", got)
	}
	for i, text := range want {
		if got[i].Text != text {
			t.Errorf("hint %d = %q, want %q", i, got[i].Text, text)
		}
	}
}

func TestHintPlacesAndPlural(t *testing.T) {
	t.Parallel()
	ms := []Mutant{{File: "a.go", Line: 1, Column: 2}, {File: "b.go", Line: 3, Column: 4}, {File: "c.go", Line: 5, Column: 6}, {File: "d.go", Line: 7, Column: 8}, {File: "e.go", Line: 9, Column: 10}}
	want := []string{"", "a.go:1:2", "a.go:1:2, b.go:3:4", "a.go:1:2, b.go:3:4, c.go:5:6", "a.go:1:2, b.go:3:4, c.go:5:6 and 1 more", "a.go:1:2, b.go:3:4, c.go:5:6 and 2 more"}
	for n, text := range want {
		if got := places(ms[:n]); got != text {
			t.Errorf("places(%d) = %q, want %q", n, got, text)
		}
	}
	for n, text := range []string{"many", "one", "many"} {
		if got := plural(make([]string, n), "one", "many"); got != text {
			t.Errorf("plural(%d) = %q, want %q", n, got, text)
		}
	}
}

func TestChargeDistributesElapsedTime(t *testing.T) {
	t.Parallel()
	for _, resident := range []bool{false, true} {
		u := &unit{tests: []string{"TestA", "TestB"}, duration: []time.Duration{time.Second, 3 * time.Second}}
		run := gotool.Run{Args: gotool.Selection{Only: []string{"TestA", "TestB"}}.Args()}
		if resident {
			run.Resident = []string{"TestA", "TestB"}
		}
		for range 2 {
			u.charge(run, 7, time.Now().Add(-time.Second))
		}
		c := &u.costs
		if c.total < 2*time.Second || c.mutants[7] != c.total {
			t.Fatalf("total %v, mutant %v", c.total, c.mutants[7])
		}
		for name, fraction := range map[string]float64{"TestA": 0.25, "TestB": 0.75} {
			got := c.tests[name]
			want := time.Duration(float64(c.total) * fraction)
			if got.runs != 2 || got.spent < want-2 || got.spent > want+2 {
				t.Errorf("%s = %+v, want 2 runs and %v", name, got, want)
			}
		}
	}
	for _, names := range [][]string{nil, {"TestUnknown"}} {
		u := &unit{}
		u.charge(gotool.Run{Resident: names}, 1, time.Now().Add(-time.Second))
		if len(u.costs.tests) != 0 || u.costs.mutants[1] != u.costs.total || u.costs.total < time.Second {
			t.Errorf("unattributed run = %+v", &u.costs)
		}
	}
}

func TestSlowWarningsNameTestsThatMayRunLong(t *testing.T) {
	t.Parallel()
	three := mutant.Site{Mutants: make([]mutant.Mutant, 3)}
	u := &unit{
		tests:    []string{"TestFast", "TestMiddle", "TestSlow", "TestAlsoSlow", "TestQuick"},
		duration: []time.Duration{10 * time.Millisecond, 20 * time.Millisecond, 10 * time.Second, 5 * time.Second, 30 * time.Millisecond},
		sites:    []mutant.Site{three, three, {Mutants: make([]mutant.Mutant, 1)}},
		// TestSlow may run for all six mutants of the first two sites;
		// TestAlsoSlow is slow too, but may run for one mutant only.
		covering: [][]int{{0, 2}, {1, 2}, {0, 3}},
	}
	got := u.slowWarnings(nil)
	want := []string{"TestSlow takes 10s and may run for 6 mutants, about 1m. Speed it up, or pass --diff origin/main to mutate only changed lines."}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings\n%q\nwant\n%q", got, want)
	}
	// A run that mutates only changed lines already is not told to.
	u.narrowed = true
	got = u.slowWarnings(nil)
	want = []string{"TestSlow takes 10s and may run for 6 mutants, about 1m. Speed it up to shorten the run."}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings of a run with --diff\n%q\nwant\n%q", got, want)
	}
}

func TestSlowWarningsAreQuietWhenNothingStandsOut(t *testing.T) {
	t.Parallel()
	many := mutant.Site{Mutants: make([]mutant.Mutant, 100)}
	cases := []struct {
		name     string
		duration []time.Duration
	}{
		{"tests that all take as long", []time.Duration{10 * time.Second, 10 * time.Second, 10 * time.Second}},
		{"a slow test that adds up to little", []time.Duration{time.Millisecond, time.Millisecond, 500 * time.Millisecond}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB", "TestC"}, duration: c.duration, sites: []mutant.Site{many}, covering: [][]int{{0, 1, 2}}}
			if got := u.slowWarnings(nil); len(got) != 0 {
				t.Errorf("warnings %q, want none", got)
			}
		})
	}
}

func TestRoughly(t *testing.T) {
	t.Parallel()
	for d, want := range map[time.Duration]string{
		// A test of a third of a second that runs for thousands of mutants
		// is worth a warning, and "takes 0s" told nothing.
		310 * time.Millisecond:    "310ms",
		4 * time.Microsecond:      "0ms",
		999600 * time.Microsecond: "1s",
		1500 * time.Millisecond:   "2s",
		59 * time.Second:          "59s",
		// What rounds to a full minute or hour is written as one.
		59600 * time.Millisecond: "1m",
		3599 * time.Second:       "1.0h",
		90 * time.Second:         "2m",
		33 * time.Minute:         "33m",
		150 * time.Minute:        "2.5h",
	} {
		if got := roughly(d); got != want {
			t.Errorf("roughly(%s) = %q, want %q", d, got, want)
		}
	}
}

func TestSlowWarningsCountTheSuiteThatSurvivorsRun(t *testing.T) {
	t.Parallel()
	// TestSlow covers three of twenty mutants: 30s alone, but when every
	// survivor runs the whole suite, or TestSlow with it as a test that
	// starts a process, it may run for all twenty, and again for the three
	// it covers.
	sites := []mutant.Site{{Mutants: make([]mutant.Mutant, 3)}, {Mutants: make([]mutant.Mutant, 17)}}
	tests := []string{"TestA", "TestB", "TestSlow"}
	duration := []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Second}
	covering := [][]int{{0, 2}, {1}}
	want := "TestSlow takes 10s and may run for 23 mutants, about 4m. Speed it up, or pass --diff origin/main to mutate only changed lines."
	cases := []struct {
		name string
		u    *unit
		want []string
	}{
		{"covering tests only", &unit{tests: tests, duration: duration, sites: sites, covering: covering}, nil},
		{"whole suite", &unit{tests: tests, duration: duration, sites: sites, covering: covering, wholeSuite: true}, []string{want}},
		{"a test that starts a process", &unit{tests: tests, duration: duration, sites: sites, covering: covering, starter: []bool{false, false, true}}, []string{want}},
		// No test reaches the seventeen mutants of the second site, so they
		// run no suite: TestSlow runs for the three it covers, twice.
		{"mutants no test reaches", &unit{tests: tests, duration: duration, sites: sites, covering: [][]int{{0, 2}, {}}, wholeSuite: true}, []string{"TestSlow takes 10s and may run for 6 mutants, about 1m. Speed it up, or pass --diff origin/main to mutate only changed lines."}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := c.u.slowWarnings(nil); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Errorf("warnings %q, want %q", got, c.want)
			}
		})
	}
}

func TestReachedElsewhereCountsTheMutantsOfOtherPackages(t *testing.T) {
	t.Parallel()
	two := []mutant.Mutant{{ID: 1}, {ID: 2}}
	p := &load.Package{ImportPath: "m/p", Sites: []mutant.Site{{Mutants: two}, {Mutants: two}, {Mutants: []mutant.Mutant{{ID: 5}}}, {Mutants: two}}}
	r := &runner{byPath: map[string]*load.Package{"m/p": p}, reach: map[string]*testerReach{"m/q": {
		usable: true,
		// Test 1 ran the first two sites alone; only the whole suite, so
		// every test, ran the third and the site of m/r; no test ran the
		// fourth.
		sites: map[string][][]testRun{"m/p": {{{test: 1, runs: 3}}, {{test: 1, runs: 1}, {test: 0, runs: 2}}, nil, nil}},
		suite: map[string][]testRun{"m/p": {{}, {}, {runs: 4}, {}}, "m/r": {{runs: 1}}},
	}}}
	r.byPath["m/r"] = &load.Package{ImportPath: "m/r", Sites: []mutant.Site{{Mutants: two}}}
	u := &unit{pkg: &load.Package{ImportPath: "m/q"}, tests: []string{"TestA", "TestB", "TestC"}}
	if got, want := r.reachedElsewhere(u), []int{5, 7, 3}; !slices.Equal(got, want) {
		t.Errorf("reachedElsewhere = %v, want %v", got, want)
	}
	// When what the tests reached alone cannot be used, survivors run the
	// whole suite: every test counts the seven mutants reached at all.
	r.reach["m/q"].usable = false
	if got, want := r.reachedElsewhere(u), []int{7, 7, 7}; !slices.Equal(got, want) {
		t.Errorf("reachedElsewhere of an unusable reach = %v, want %v", got, want)
	}
	// A shard runs one mutant in Count, so about that share of them.
	r.opts.Shard = Shard{Index: 1, Count: 4}
	if got, want := r.reachedElsewhere(u), []int{2, 2, 2}; !slices.Equal(got, want) {
		t.Errorf("reachedElsewhere of one shard in four = %v, want %v", got, want)
	}
	if got := r.reachedElsewhere(&unit{pkg: &load.Package{ImportPath: "m/none"}, tests: []string{"TestA"}}); !slices.Equal(got, []int{0}) {
		t.Errorf("reachedElsewhere of a package that links none = %v", got)
	}
}

func TestSlowWarningsCountTheRunsForOtherPackages(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests:    []string{"TestA", "TestB", "TestSlow"},
		duration: []time.Duration{10 * time.Millisecond, 10 * time.Millisecond, 10 * time.Second},
		sites:    []mutant.Site{{Mutants: make([]mutant.Mutant, 2)}},
		covering: [][]int{{0, 2}},
	}
	got := u.slowWarnings([]int{0, 3, 197})
	want := []string{"TestSlow takes 10s and may run for 199 mutants, about 33m. Speed it up, or pass --diff origin/main to mutate only changed lines."}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("warnings\n%q\nwant\n%q", got, want)
	}
}

// warnings records what reaches the observer, in order.
type warnings struct{ got []string }

func (w *warnings) Note(string)              {}
func (w *warnings) Started(s Start)          { w.got = append(w.got, "started "+s.ImportPath) }
func (w *warnings) Warned(path, text string) { w.got = append(w.got, "warned "+path+": "+text) }
func (w *warnings) Finished(string, Mutant)  {}

func TestWarnReachesTheObserverBeforeThePackagesAhead(t *testing.T) {
	t.Parallel()
	var w warnings
	r := &runner{seq: newSequence(&w, 2)}
	u := &unit{rank: 1, pkg: &load.Package{ImportPath: "m/later"}}
	// Package 0 is still running, so the start of package 1 waits, but its
	// warning does not.
	r.warn(u, []string{"TestSlow takes 10s"})
	r.started(u, Start{ImportPath: "m/later"})
	if want := []string{"warned m/later: TestSlow takes 10s"}; !slices.Equal(w.got, want) {
		t.Fatalf("before package 0 ends got %q, want %q", w.got, want)
	}
	r.seq.finish(0)
	if want := []string{"warned m/later: TestSlow takes 10s", "started m/later"}; !slices.Equal(w.got, want) {
		t.Errorf("after package 0 ends got %q, want %q", w.got, want)
	}
}

// TestTesterWarningsReachTheResult: a package measured only for the tests
// of others warns at once, and its warning joins its result, which has no
// mutants, so the Markdown report shows it too.
func TestTesterWarningsReachTheResult(t *testing.T) {
	t.Parallel()
	var w warnings
	r := &runner{seq: newSequence(&w, 1)}
	r.warnTester(&unit{pkg: &load.Package{ImportPath: "m/tester"}}, []string{"TestSlow takes 10s"})
	if want := []string{"warned m/tester: TestSlow takes 10s"}; !slices.Equal(w.got, want) {
		t.Fatalf("observer got %q, want %q", w.got, want)
	}
	results := []Package{{ImportPath: "m/target"}, {ImportPath: "m/tester"}}
	r.addTesterWarnings(results)
	if results[0].Warnings != nil || !slices.Equal(results[1].Warnings, []string{"TestSlow takes 10s"}) {
		t.Errorf("warnings %q and %q, want none and the tester's", results[0].Warnings, results[1].Warnings)
	}
}

// TestAdvisedFitsCachedWarningsToTheRun: a result from the cache may come
// from a run with --diff or from one without, and its warning takes the
// advice of the run that reads it.
func TestAdvisedFitsCachedWarningsToTheRun(t *testing.T) {
	t.Parallel()
	whole := "TestSlow takes 10s and may run for 6 mutants, about 1m. " + adviceWhole
	narrowed := "TestSlow takes 10s and may run for 6 mutants, about 1m. " + adviceNarrowed
	other := "something else"
	if got := advised([]string{whole, other}, true); !slices.Equal(got, []string{narrowed, other}) {
		t.Errorf("for a run with --diff: %q", got)
	}
	if got := advised([]string{narrowed, whole}, false); !slices.Equal(got, []string{whole, whole}) {
		t.Errorf("for a run of every line: %q", got)
	}
	if got := advised(nil, true); len(got) != 0 {
		t.Errorf("no warnings: %q", got)
	}
}

// TestRunsByTestCountsTheSuiteRunsOfASiteOnlyTheSuiteReaches: a mutant
// there runs every test of the package, the slow ones too.
func TestRunsByTestCountsTheSuiteRunsOfASiteOnlyTheSuiteReaches(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests: []string{"TestA", "TestB"}, duration: []time.Duration{time.Millisecond, time.Second},
		covering: [][]int{{0}, nil}, reach: []bool{false, true},
		sites: []mutant.Site{{Mutants: make([]mutant.Mutant, 1)}, {Mutants: make([]mutant.Mutant, 3)}},
	}
	runs, total := u.runsByTest(nil)
	if want := []int{4, 3}; !slices.Equal(runs, want) {
		t.Errorf("runs %v, want %v", runs, want)
	}
	if want := 4*time.Millisecond + 3*time.Second; total != want {
		t.Errorf("total %v, want %v", total, want)
	}
}
