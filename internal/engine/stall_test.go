package engine

import (
	"context"
	"strings"
	"testing"
	"time"
)

// TestStallNamesWhatRunsWhenNothingFinishes: after a quiet spell the note
// names every activity still going, oldest first, with how long it has
// gone, and leaves out the ones that ended; a mutant that finishes resets
// the spell, and the note does not repeat until another spell passes.
func TestStallNamesWhatRunsWhenNothingFinishes(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := newStall(start)
	build := s.begin("example.com/a", "build", start)
	run := s.begin("example.com/b", "mutant 3", start.Add(10*time.Second))
	ended := s.begin("example.com/a", "tests without a mutant", start.Add(5*time.Second))
	s.end(ended)

	if line, ok := s.check(start.Add(stallAfter - time.Second)); ok {
		t.Errorf("a note before the spell passed: %q", line)
	}
	line, ok := s.check(start.Add(stallAfter + 10*time.Second))
	if !ok {
		t.Fatal("no note after the spell passed")
	}
	want := "no mutant finished in the last 1m10s; still running: example.com/a: build for 1m10s; example.com/b: mutant 3 for 1m0s"
	if line != want {
		t.Errorf("note\n%q\nwant\n%q", line, want)
	}
	if line, ok := s.check(start.Add(stallAfter + 20*time.Second)); ok {
		t.Errorf("the note repeated within a spell: %q", line)
	}

	s.end(build)
	s.finished(start.Add(2 * stallAfter))
	if line, ok := s.check(start.Add(2*stallAfter + stallAfter/2)); ok {
		t.Errorf("a note right after a mutant finished: %q", line)
	}
	line, ok = s.check(start.Add(3*stallAfter + time.Second))
	if !ok || !strings.HasSuffix(line, "still running: example.com/b: mutant 3 for 2m51s") || strings.Contains(line, "build") {
		t.Errorf("second note %q, %v; want only mutant 3", line, ok)
	}
	s.end(run)
}

// TestStallSaysWhenNothingRuns: a spell with nothing going on is named as
// such, since gomagi itself then waits on nothing it started.
func TestStallSaysWhenNothingRuns(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	s := newStall(start)
	line, ok := s.check(start.Add(stallAfter))
	if !ok || line != "no mutant finished in the last 1m0s; nothing gomagi started is running" {
		t.Errorf("note %q, %v", line, ok)
	}
}

// TestStallWatchWritesTheNoteAndStops: the watcher writes the note once a
// spell has passed and returns when the run closes done.
func TestStallWatchWritesTheNoteAndStops(t *testing.T) {
	t.Parallel()
	s := newStall(time.Now().Add(-2 * stallAfter))
	s.begin("example.com/a", "build", time.Now().Add(-2*stallAfter))
	notes := make(chan string, 1)
	done := make(chan struct{})
	returned := make(chan struct{})
	go func() {
		s.watch(done, time.Millisecond, func(line string) { notes <- line })
		close(returned)
	}()
	select {
	case line := <-notes:
		if !strings.Contains(line, "still running: example.com/a: build for 2m0s") {
			t.Errorf("note %q", line)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("no note")
	}
	close(done)
	select {
	case <-returned:
	case <-time.After(10 * time.Second):
		t.Fatal("watch did not return after done closed")
	}
}

// TestCountedNotesEachMutantOfACheck: --verify builds mutants one at a time
// after the shared run, thousands of them in a large package. Each that
// ends is a mutant that finished, or the run looks stalled for as long as
// the check takes.
func TestCountedNotesEachMutantOfACheck(t *testing.T) {
	t.Parallel()
	start := time.Now().Add(-2 * stallAfter)
	r := &runner{stall: newStall(start)}
	run := r.counted(func(context.Context, *unit, int, job) (Mutant, error) { return Mutant{}, nil })
	if _, err := run(context.Background(), nil, 0, job{}); err != nil {
		t.Fatal(err)
	}
	if line, ok := r.stall.check(time.Now()); ok {
		t.Errorf("a note right after a checked mutant ended: %q", line)
	}
}
