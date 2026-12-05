package engine

import (
	"cmp"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
)

// HintKind names what a hint is about.
type HintKind string

// The kinds of hint, each about the tests rather than the code under test.
const (
	// HintSlowTest is a test that took a large share of the mutants' runs.
	HintSlowTest HintKind = "slow-test"
	// HintBlocking is mutants that ran until the time limit.
	HintBlocking HintKind = "blocking-mutants"
	// HintColliding is tests that fail beside another copy of their suite.
	HintColliding HintKind = "colliding-tests"
	// HintFlaky is tests that failed without a mutant and then passed.
	HintFlaky HintKind = "flaky-tests"
	// HintOrder is tests that fail without a mutant after other tests.
	HintOrder HintKind = "order-dependent-tests"
)

// Hint is one thing a change to a package's tests would improve, in a line
// a person or a program can act on.
type Hint struct {
	Kind HintKind
	// Tests are the top-level tests the hint is about.
	Tests []string
	// Mutants are the mutants the hint is about.
	Mutants []Mutant
	// Spent is the run time the hint accounts for, zero when it is not
	// about time.
	Spent time.Duration
	// Text says it in one line, without the package.
	Text string
}

// A hint about time is given only when what it names took at least
// hintShare of the time the mutants' runs took, and at least hintMinimum.
const (
	hintShare   = 0.2
	hintMinimum = 10 * time.Second
	// hintSlower is how many times as long as the package's median test a
	// test takes alone to be named slow: tests that all take about as long
	// share the time evenly, and none stands out.
	hintSlower = 4
	// hintSlowTests is the most slow tests a package names.
	hintSlowTests = 3
	// hintListed is the most mutants a hint lists in its text.
	hintListed = 3
)

// costs is what the runs of a package's mutants took, charged to the tests
// they ran and to the mutants.
type costs struct {
	mu      sync.Mutex
	total   time.Duration
	tests   map[string]*testCost
	mutants map[int]time.Duration
}

// testCost is what one test's runs took.
type testCost struct {
	spent time.Duration
	runs  int
}

// charge adds a run of mutant that started at start. A run of several tests is
// charged to each in proportion to how long it takes alone; a run of the
// whole suite to no test.
func (u *unit) charge(run gotool.Run, mutant int, start time.Time) {
	spent := time.Since(start)
	names := run.Resident
	if names == nil {
		names, _ = gotool.Selected(run.Args)
	}
	var whole time.Duration
	alone := make([]time.Duration, len(names))
	for k, name := range names {
		if i := slices.Index(u.tests, name); i >= 0 {
			alone[k] = u.duration[i]
			whole += alone[k]
		}
	}
	c := &u.costs
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.tests == nil {
		c.tests, c.mutants = map[string]*testCost{}, map[int]time.Duration{}
	}
	c.total += spent
	c.mutants[mutant] += spent
	for k, name := range names {
		if whole == 0 {
			break
		}
		t := c.tests[name]
		if t == nil {
			t = &testCost{}
			c.tests[name] = t
		}
		t.spent += time.Duration(float64(spent) * float64(alone[k]) / float64(whole))
		t.runs++
	}
}

// hints returns what a change to u's tests would improve, given the
// outcomes of its mutants: the tests that took the most time and the
// mutants that ran until the limit first, then the tests that collide,
// fail and pass, or depend on other tests.
func (u *unit) hints(mutants []Mutant) []Hint {
	var out []Hint
	c := &u.costs
	c.mu.Lock()
	total := c.total
	matters := func(d time.Duration) bool {
		return d >= hintMinimum && float64(d) >= hintShare*float64(total)
	}
	share := func(d time.Duration) string {
		return fmt.Sprintf("%s in all, %d%% of the time the mutants' runs took", d.Round(time.Second), int(100*float64(d)/float64(total)+0.5))
	}
	excluded := u.excluded
	if excluded == nil {
		excluded = make([]bool, len(u.duration))
	}
	median := medianRun(u.duration, excluded)
	var slow []Hint
	for name, t := range c.tests {
		alone := time.Duration(0)
		if i := slices.Index(u.tests, name); i >= 0 {
			alone = u.duration[i]
		}
		if !matters(t.spent) || alone < hintSlower*median {
			continue
		}
		slow = append(slow, Hint{
			Kind: HintSlowTest, Tests: []string{name}, Spent: t.spent,
			Text: fmt.Sprintf("%s ran %d times, %s; it takes %s alone", name, t.runs, share(t.spent), alone.Round(10*time.Millisecond)),
		})
	}
	var blocking []Mutant
	var blocked time.Duration
	for _, m := range mutants {
		if m.Status == TimedOut {
			blocking = append(blocking, m)
			blocked += c.mutants[m.ID]
		}
	}
	c.mu.Unlock()
	slices.SortFunc(slow, func(a, b Hint) int { return cmp.Or(cmp.Compare(b.Spent, a.Spent), strings.Compare(a.Tests[0], b.Tests[0])) })
	out = append(out, slow[:min(len(slow), hintSlowTests)]...)
	if matters(blocked) {
		out = append(out, Hint{
			Kind: HintBlocking, Mutants: blocking, Spent: blocked,
			Text: fmt.Sprintf("the mutants at %s ran until the time limit, %s; a test that stops waiting sooner would fail them sooner", places(blocking), share(blocked)),
		})
	}
	slices.SortStableFunc(out, func(a, b Hint) int { return cmp.Compare(b.Spent, a.Spent) })
	var colliding []string
	for i, hit := range u.collides {
		if hit {
			colliding = append(colliding, u.tests[i])
		}
	}
	u.flakyMu.Lock()
	flaky, broken := slices.Clone(u.flaky), slices.Clone(u.broken)
	u.flakyMu.Unlock()
	flaky = slices.DeleteFunc(flaky, func(name string) bool { return slices.Contains(broken, name) })
	if len(colliding) > 0 {
		out = append(out, Hint{
			Kind: HintColliding, Tests: colliding,
			Text: fmt.Sprintf("%s %s beside another copy of the suite and %s alone, so the runs with %s go one at a time; a shared port, file or environment variable does this",
				listOrNone(colliding), plural(colliding, "fails", "fail"), plural(colliding, "passes", "pass"), plural(colliding, "it", "them")),
		})
	}
	if len(flaky) > 0 {
		out = append(out, Hint{
			Kind: HintFlaky, Tests: flaky,
			Text: fmt.Sprintf("%s failed without a mutant and then passed; a kill by %s counts only when it repeats", listOrNone(flaky), plural(flaky, "it", "them")),
		})
	}
	if len(broken) > 0 {
		out = append(out, Hint{
			Kind: HintOrder, Tests: broken,
			Text: fmt.Sprintf("%s kept failing without a mutant after other tests and no longer ran; %s on what an earlier test leaves behind", listOrNone(broken), plural(broken, "it depends", "they depend")),
		})
	}
	return out
}

// places lists where the first mutants of ms are, and how many more there
// are.
func places(ms []Mutant) string {
	var at []string
	for _, m := range ms[:min(len(ms), hintListed)] {
		at = append(at, fmt.Sprintf("%s:%d:%d", filepath.Base(m.File), m.Line, m.Column))
	}
	s := strings.Join(at, ", ")
	if n := len(ms) - hintListed; n > 0 {
		s += fmt.Sprintf(" and %d more", n)
	}
	return s
}

// plural returns one when names holds a single name, many otherwise.
func plural(names []string, one, many string) string {
	if len(names) == 1 {
		return one
	}
	return many
}
