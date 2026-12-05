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
