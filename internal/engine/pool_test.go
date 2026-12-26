package engine

import (
	"context"
	"errors"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPoolNeverHandsOutMoreSlotsThanItHas(t *testing.T) {
	t.Parallel()
	const slots = 3
	p := newPool(slots)
	var running, most atomic.Int64
	var wg sync.WaitGroup
	for k := range 40 {
		wg.Go(func() {
			if err := p.acquire(context.Background(), k%4, share); err != nil {
				t.Error(err)
				return
			}
			n := running.Add(1)
			for m := most.Load(); n > m && !most.CompareAndSwap(m, n); m = most.Load() {
			}
			time.Sleep(time.Millisecond)
			running.Add(-1)
			p.release(share)
		})
	}
	wg.Wait()
	if most.Load() > slots {
		t.Errorf("%d holders at once, want at most %d", most.Load(), slots)
	}
	if p.free != slots*share {
		t.Errorf("%d parts free at the end, want %d", p.free, slots*share)
	}
}

// waiting returns how many callers wait for a slot of p.
func waiting(p *pool) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.waiting)
}

// TestPoolServesTheLowestRankFirst: the package that started first gets
// the next free worker, whatever order the waiters came in, and waiters of
// one rank keep their order.
func TestPoolServesTheLowestRankFirst(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	if err := p.acquire(context.Background(), 0, share); err != nil {
		t.Fatal(err)
	}
	type arrival struct{ rank, seq int }
	var mu sync.Mutex
	var order []arrival
	var wg sync.WaitGroup
	for seq, rank := range []int{5, 2, 9, 2, 1} {
		wg.Go(func() {
			if err := p.acquire(context.Background(), rank, share); err != nil {
				t.Error(err)
				return
			}
			mu.Lock()
			order = append(order, arrival{rank, seq})
			mu.Unlock()
			p.release(share)
		})
		for waiting(p) < seq+1 {
			time.Sleep(time.Millisecond)
		}
	}
	p.release(share)
	wg.Wait()
	want := []arrival{{1, 4}, {2, 1}, {2, 3}, {5, 0}, {9, 2}}
	if !reflect.DeepEqual(order, want) {
		t.Errorf("served %v, want %v", order, want)
	}
}

func TestPoolLeavesNoSlotTakenWhenTheContextEnds(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	if err := p.acquire(context.Background(), 0, share); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error)
	go func() { done <- p.acquire(ctx, 1, 1) }()
	for waiting(p) == 0 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire returned %v, want %v", err, context.Canceled)
	}
	p.release(share)
	if p.free != share || waiting(p) != 0 {
		t.Errorf("free %d, waiting %d; want %d free and none waiting", p.free, waiting(p), share)
	}
}

func TestNilPoolDoesNotBound(t *testing.T) {
	t.Parallel()
	var p *pool
	for range 3 {
		if err := p.acquire(context.Background(), 0, share); err != nil {
			t.Fatal(err)
		}
	}
	p.release(share)
}

// TestPoolFitsSmallParts: runs whose tests mostly wait take a part of a
// worker each, so one worker holds share of them at once, and a whole
// worker waits until every part is back.
func TestPoolFitsSmallParts(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	for range share {
		if err := p.acquire(context.Background(), 0, 1); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error)
	go func() { done <- p.acquire(context.Background(), 0, share) }()
	for waiting(p) == 0 {
		time.Sleep(time.Millisecond)
	}
	for k := range share {
		select {
		case err := <-done:
			t.Fatalf("a whole worker started with %d parts still taken (%v)", share-k, err)
		default:
		}
		p.release(1)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if p.free != 0 {
		t.Errorf("%d parts free, want 0", p.free)
	}
}

// TestSequenceKeepsThePackageOrder: packages that run at once report in the
// order of the packages, each package's calls in the order it made them.
func TestSequenceKeepsThePackageOrder(t *testing.T) {
	t.Parallel()
	var got notes
	s := newSequence(&got, 3)
	say := func(i int, line string) { s.call(i, func(o Observer) { o.Note(line) }) }
	say(2, "c1")
	say(1, "b1")
	say(0, "a1")
	say(2, "c2")
	s.finish(2)
	say(0, "a2")
	s.finish(0)
	say(1, "b2")
	s.finish(1)
	if want := "a1\na2\nb1\nb2\nc1\nc2"; got.String() != want {
		t.Errorf("got\n%s\nwant\n%s", got.String(), want)
	}
	if strings.Count(got.String(), "\n") != 5 {
		t.Errorf("a call was repeated or lost:\n%s", got.String())
	}
}

func TestPartsFollowTheProcessorTime(t *testing.T) {
	t.Parallel()
	ms := time.Millisecond
	u := &unit{
		full: 1000 * ms, fullCPU: 50 * ms,
		duration: []time.Duration{1000 * ms, 100 * ms, 100 * ms, 0},
		cpu:      []time.Duration{10 * ms, 100 * ms, 0, 5 * ms},
	}
	cases := []struct {
		name    string
		workers int
		indexes []int
		want    int
	}{
		{"a test that sleeps takes one part", 4, []int{0}, 1},
		{"a test that computes takes a whole worker", 4, []int{1}, share},
		{"a selection takes its share of the time", 4, []int{0, 1}, 1 + (share*110-1)/1100},
		{"the suite takes what the suite used", 4, nil, 1},
		{"an unknown time takes a whole worker", 4, []int{2}, share},
		{"one worker runs one process at a time", 1, []int{0}, share},
		{"two workers share them", 2, []int{0}, 1},
		// 100ms of 200ms is half a processor: four parts, rounded up only
		// when the division leaves a rest.
		{"the times of a selection add up", 4, []int{1, 2}, share / 2},
		{"a test that took no time takes a whole worker", 4, []int{3}, share},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := newRunner(Options{Workers: c.workers}, "", 1).parts(u, c.indexes); got != c.want {
				t.Errorf("parts = %d, want %d", got, c.want)
			}
		})
	}
}

// TestPoolDropsACanceledWaiterBehindAnother: a waiter whose context ends
// leaves the queue without taking parts, whoever waits before it.
func TestPoolDropsACanceledWaiterBehindAnother(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	if err := p.acquire(context.Background(), 0, share); err != nil {
		t.Fatal(err)
	}
	first := make(chan error)
	go func() { first <- p.acquire(context.Background(), 0, share) }()
	for waiting(p) == 0 {
		time.Sleep(time.Millisecond)
	}
	ctx, cancel := context.WithCancel(context.Background())
	second := make(chan error)
	go func() { second <- p.acquire(ctx, 1, 1) }()
	for waiting(p) == 1 {
		time.Sleep(time.Millisecond)
	}
	cancel()
	if err := <-second; !errors.Is(err, context.Canceled) {
		t.Fatalf("acquire returned %v, want %v", err, context.Canceled)
	}
	if waiting(p) != 1 {
		t.Errorf("%d waiting after the second waiter left, want 1", waiting(p))
	}
	p.release(share)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if p.free != 0 || waiting(p) != 0 {
		t.Errorf("free %d, waiting %d; want none free and none waiting", p.free, waiting(p))
	}
}

// TestPoolWakesTheWaitersBehindACanceledFirstOne: a waiter that fits the
// free parts but waits behind a larger one gets them as soon as the larger
// one gives up, not at the next release, which may come much later.
func TestPoolWakesTheWaitersBehindACanceledFirstOne(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	if err := p.acquire(context.Background(), 0, share); err != nil {
		t.Fatal(err)
	}
	p.release(1) // one part free, too few for the first waiter
	large, cancel := context.WithCancel(context.Background())
	first := make(chan error, 1)
	go func() { first <- p.acquire(large, 0, share) }()
	// The small waiter must queue behind the large one.
	for {
		p.mu.Lock()
		n := len(p.waiting)
		p.mu.Unlock()
		if n == 1 {
			break
		}
		runtime.Gosched()
	}
	small := make(chan error, 1)
	go func() { small <- p.acquire(context.Background(), 0, 1) }()
	for {
		p.mu.Lock()
		n := len(p.waiting)
		p.mu.Unlock()
		if n == 2 {
			break
		}
		runtime.Gosched()
	}
	cancel()
	if err := <-first; err == nil {
		t.Fatal("the canceled waiter got its parts")
	}
	select {
	case err := <-small:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the waiter that fits the free part still waits after the one before it gave up")
	}
}

// TestPoolHandsANewFirstWaiterTheFreeParts: a waiter that goes before the
// ones already waiting used to wait for the next release though the free
// parts were enough for it, which left part of a worker idle.
func TestPoolHandsANewFirstWaiterTheFreeParts(t *testing.T) {
	t.Parallel()
	p := newPool(1)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := p.acquire(ctx, 0, share-2); err != nil {
		t.Fatal(err)
	}
	later := make(chan error, 1)
	go func() { later <- p.acquire(ctx, 5, share) }()
	for {
		p.mu.Lock()
		n := len(p.waiting)
		p.mu.Unlock()
		if n == 1 {
			break
		}
		select {
		case err := <-later:
			t.Fatalf("the waiter of rank 5 returned %v before it was seen waiting", err)
		case <-time.After(time.Millisecond):
		}
	}
	short, stop := context.WithTimeout(ctx, 500*time.Millisecond)
	defer stop()
	if err := p.acquire(short, 1, 2); err != nil {
		t.Fatalf("a waiter of a lower rank that fits the free parts got %v", err)
	}
	p.release(2)
	p.release(share - 2)
	if err := <-later; err != nil {
		t.Fatal(err)
	}
}
