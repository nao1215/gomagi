package engine

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
)

// stallAfter is how long a run goes without a mutant finishing before a
// note names what is still running. Every run of a mutant has a time limit
// far below it on a package with fast tests, so such a spell points at a
// build, a file move or a test binary that does not end, which the note
// then names: a CI job killed for its time says nothing else.
const stallAfter = time.Minute

// stall keeps what a run has going, by package, and when a mutant last
// finished.
type stall struct {
	mu       sync.Mutex
	next     int64
	running  map[int64]activity
	finish   time.Time
	reported time.Time
}

// activity is one thing a run waits on: a build, a test process, a file
// move or a wait for a worker.
type activity struct {
	pkg, what string
	since     time.Time
}

func newStall(start time.Time) *stall {
	return &stall{running: map[int64]activity{}, finish: start}
}

// begin records that pkg started what at now and returns the key end takes.
func (s *stall) begin(pkg, what string, now time.Time) int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next++
	s.running[s.next] = activity{pkg: pkg, what: what, since: now}
	return s.next
}

// end records that the activity begin returned key for is over.
func (s *stall) end(key int64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.running, key)
}

// finished records that a mutant finished at now; a nil stall, as in the
// tests that build a runner by hand, records nothing.
func (s *stall) finished(now time.Time) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.finish = now
}

// check returns the note to write at now, if no mutant finished for
// stallAfter and no note was written in that time: what is running, oldest
// first, and for how long.
func (s *stall) check(now time.Time) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.finish) < stallAfter || now.Sub(s.reported) < stallAfter {
		return "", false
	}
	s.reported = now
	quiet := now.Sub(s.finish).Round(time.Second)
	if len(s.running) == 0 {
		return fmt.Sprintf("no mutant finished in the last %s; nothing gomagi started is running", quiet), true
	}
	acts := make([]activity, 0, len(s.running))
	for _, a := range s.running {
		acts = append(acts, a)
	}
	slices.SortFunc(acts, func(a, b activity) int {
		return cmp.Or(a.since.Compare(b.since), strings.Compare(a.pkg, b.pkg), strings.Compare(a.what, b.what))
	})
	parts := make([]string, len(acts))
	for i, a := range acts {
		parts[i] = fmt.Sprintf("%s: %s for %s", a.pkg, a.what, now.Sub(a.since).Round(time.Second))
	}
	return fmt.Sprintf("no mutant finished in the last %s; still running: %s", quiet, strings.Join(parts, "; ")), true
}

// watch checks every interval and writes check's note through note, until
// done is closed.
func (s *stall) watch(done <-chan struct{}, every time.Duration, note func(string)) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case now := <-tick.C:
			if line, ok := s.check(now); ok {
				note(line)
			}
		}
	}
}
