package engine

import (
	"context"
	"slices"
	"sync"
)

// share is how many parts of a worker a test process or a build takes: a
// whole worker, or fewer parts for a process whose tests mostly wait.
const share = 8

// pool hands out the parts of the workers that bound how much the test
// processes and builds of every package run at once. A waiter with a lower
// rank goes first, so the package that started first keeps the workers it
// can use and the packages after it fill the ones it leaves idle.
type pool struct {
	mu      sync.Mutex
	free    int
	waiting []*waiter
}

type waiter struct {
	rank, parts int
	ready       chan struct{}
}

// newPool returns the pool of the given number of workers.
func newPool(workers int) *pool {
	return &pool{free: workers * share}
}

// acquire waits until parts, between 1 and share, are free and takes them.
// It returns ctx's error, holding nothing, when ctx ends first. A nil pool
// has room for every caller.
func (p *pool) acquire(ctx context.Context, rank, parts int) error {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	if p.free >= parts && len(p.waiting) == 0 {
		p.free -= parts
		p.mu.Unlock()
		return nil
	}
	w := &waiter{rank: rank, parts: parts, ready: make(chan struct{})}
	// Waiters of one rank keep their arrival order.
	at, _ := slices.BinarySearchFunc(p.waiting, rank+1, func(w *waiter, r int) int { return w.rank - r })
	p.waiting = slices.Insert(p.waiting, at, w)
	// w may have gone before a waiter that the free parts are too few for.
	p.handOut()
	p.mu.Unlock()
	select {
	case <-w.ready:
		return nil
	case <-ctx.Done():
	}
	p.mu.Lock()
	if i := slices.Index(p.waiting, w); i >= 0 {
		p.waiting = slices.Delete(p.waiting, i, i+1)
		// The waiters behind w may fit the free parts that w did not.
		p.handOut()
		p.mu.Unlock()
		return ctx.Err()
	}
	// The parts arrived together with the end of ctx; pass them on.
	p.mu.Unlock()
	p.release(parts)
	return ctx.Err()
}

// release returns parts, handing them to the waiters in order while the
// first of them fits.
func (p *pool) release(parts int) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.free += parts
	p.handOut()
}

// handOut hands the free parts to the waiters in order while the first of
// them fits. p.mu is held.
func (p *pool) handOut() {
	for len(p.waiting) > 0 && p.free >= p.waiting[0].parts {
		w := p.waiting[0]
		p.waiting = p.waiting[1:]
		p.free -= w.parts
		close(w.ready)
	}
}

// sequence passes the observer calls of packages that run at the same time
// on in the order the packages start: the calls of the first unfinished
// package go straight through, and those of a later package wait until every
// package before it has finished. Following the order of the import paths
// instead held every line back until the end of a run whose first package,
// having few mutants, started last.
type sequence struct {
	mu     sync.Mutex
	obs    Observer
	next   int
	queued [][]func(Observer)
	done   []bool
}

func newSequence(obs Observer, packages int) *sequence {
	return &sequence{obs: obs, queued: make([][]func(Observer), packages), done: make([]bool, packages)}
}

// call makes the observer call f for the package at index.
func (s *sequence) call(index int, f func(Observer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if index == s.next {
		f(s.obs)
		return
	}
	s.queued[index] = append(s.queued[index], f)
}

// direct makes the observer call f now, whatever package is next: a note
// about the whole run must not wait for a package that does not end.
func (s *sequence) direct(f func(Observer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f(s.obs)
}

// finish marks the package at index finished and passes on the calls of the
// packages after it that may now go through.
func (s *sequence) finish(index int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done[index] = true
	for s.next < len(s.done) && s.done[s.next] {
		s.next++
		if s.next < len(s.done) {
			for _, f := range s.queued[s.next] {
				f(s.obs)
			}
			s.queued[s.next] = nil
		}
	}
}
