package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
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
