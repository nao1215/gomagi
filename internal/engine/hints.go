package engine

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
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
		return fmt.Sprintf("%d%% of the mutants' time", int(100*float64(d)/float64(total)+0.5))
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
			Text: fmt.Sprintf("%s: %d runs of %s, %s", name, t.runs, alone.Round(10*time.Millisecond), share(t.spent)),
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
	slices.SortFunc(slow, func(a, b Hint) int {
		return cmp.Or(cmp.Compare(b.Spent, a.Spent), strings.Compare(a.Tests[0], b.Tests[0]))
	})
	out = append(out, slow[:min(len(slow), hintSlowTests)]...)
	if matters(blocked) {
		out = append(out, Hint{
			Kind: HintBlocking, Mutants: blocking, Spent: blocked,
			Text: fmt.Sprintf("%s: mutants blocked until the time limit, %s", places(blocking), share(blocked)),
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
			Text: fmt.Sprintf("%s: %s beside a second copy of the suite, so %s runs go one at a time",
				listOrNone(colliding), plural(colliding, "fails", "fail"), plural(colliding, "its", "their")),
		})
	}
	if len(flaky) > 0 {
		out = append(out, Hint{
			Kind: HintFlaky, Tests: flaky,
			Text: fmt.Sprintf("%s: failed without a mutant, then passed; %s kills count only when repeated", listOrNone(flaky), plural(flaky, "its", "their")),
		})
	}
	if len(broken) > 0 {
		out = append(out, Hint{
			Kind: HintOrder, Tests: broken,
			Text: listOrNone(broken) + ": failed without a mutant after other tests, and stopped running",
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

// warnMinimum is the least test time a slow test may come to, run at its
// usual speed for every mutant that can reach it, to be warned of before
// the mutants run.
const warnMinimum = time.Minute

// slowWarnings names, before u's mutants run, the tests that may take most
// of their time: each is slow next to the package's median test, as a slow
// test hint requires, and run at its usual speed for every mutant that can
// reach it, it would take at least warnMinimum and hintShare of what all
// the tests would. It is an estimate: a faster test that kills a mutant
// first saves the run, and a mutant that blocks or a run a load slowed
// costs more.
//
// elsewhere counts, by test, the mutants of other packages the test ran,
// whose survivors it runs for too.
func (u *unit) slowWarnings(elsewhere []int) []string {
	excluded := u.excluded
	if excluded == nil {
		excluded = make([]bool, len(u.duration))
	}
	median := medianRun(u.duration, excluded)
	runs, total := u.runsByTest(elsewhere)
	type slow struct {
		test int
		cost time.Duration
	}
	var found []slow
	for i, d := range u.duration {
		cost := time.Duration(runs[i]) * d
		if d < hintSlower*median || cost < warnMinimum || float64(cost) < hintShare*float64(total) {
			continue
		}
		found = append(found, slow{i, cost})
	}
	slices.SortFunc(found, func(a, b slow) int {
		return cmp.Or(cmp.Compare(b.cost, a.cost), strings.Compare(u.tests[a.test], u.tests[b.test]))
	})
	advice := adviceWhole
	if u.narrowed {
		advice = adviceNarrowed
	}
	var out []string
	for _, f := range found[:min(len(found), hintSlowTests)] {
		out = append(out, fmt.Sprintf("%s takes %s and may run for %d mutants, about %s. %s",
			u.tests[f.test], roughly(u.duration[f.test]), runs[f.test], roughly(f.cost), advice))
	}
	return out
}

// The advice that ends the warning about a slow test: in a run of every
// line, and in one that mutates only some, as with --diff.
const (
	adviceWhole    = "Speed it up, or pass --diff origin/main to mutate only changed lines."
	adviceNarrowed = "Speed it up to shorten the run."
)

// advised returns warnings, which may come from the cache of a run of the
// other sort, with the advice of this run.
func advised(warnings []string, narrowed bool) []string {
	from, to := adviceNarrowed, adviceWhole
	if narrowed {
		from, to = to, from
	}
	if len(warnings) == 0 {
		return warnings
	}
	out := make([]string, len(warnings))
	for i, w := range warnings {
		out[i] = w
		if rest, ok := strings.CutSuffix(w, from); ok {
			out[i] = rest + to
		}
	}
	return out
}

// runsByTest counts, by test of u, the mutants it may run for: those it
// covers, the mutants of other packages it reached, elsewhere, and when a
// survivor of the covering tests runs the whole suite, or the tests that
// start a process, every mutant some test reaches, once more. total is
// what all those runs take at the tests' usual speed.
func (u *unit) runsByTest(elsewhere []int) (runs []int, total time.Duration) {
	runs = make([]int, len(u.tests))
	copy(runs, elsewhere)
	reached, suiteOnly := 0, 0
	for s, tests := range u.covering {
		switch {
		case u.suiteOnlySite(s):
			suiteOnly += len(u.sites[s].Mutants)
		case len(tests) > 0:
			reached += len(u.sites[s].Mutants)
		}
		for _, i := range tests {
			runs[i] += len(u.sites[s].Mutants)
		}
	}
	for i := range runs {
		// A mutant at a site only the suite reaches runs every test.
		runs[i] += suiteOnly
		if u.wholeSuite || i < len(u.starter) && u.starter[i] {
			runs[i] += reached
		}
		total += time.Duration(runs[i]) * u.duration[i]
	}
	return runs, total
}

// roughly writes d in milliseconds under a second, in seconds under a
// minute, in whole minutes under an hour, and in hours to a tenth past
// that, each rounded first, so 59.6s is 1m and not 60s.
func roughly(d time.Duration) string {
	switch {
	case d.Round(time.Millisecond) < time.Second:
		return fmt.Sprintf("%dms", d.Round(time.Millisecond).Milliseconds())
	case d.Round(time.Second) < time.Minute:
		return fmt.Sprintf("%ds", int(d.Round(time.Second).Seconds()))
	case d.Round(time.Minute) < time.Hour:
		return fmt.Sprintf("%dm", int(d.Round(time.Minute).Minutes()))
	default:
		return fmt.Sprintf("%.1fh", d.Hours())
	}
}

// reachedElsewhere counts, by test of u, the mutants of other packages at
// the sites the test ran alone, and at those only the whole suite ran.
// When what the tests reached alone cannot be used, a survivor runs the
// whole suite, so every test counts every site the tests reached.
func (r *runner) reachedElsewhere(u *unit) []int {
	out := make([]int, len(u.tests))
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	t := r.reach[u.pkg.ImportPath]
	if t == nil {
		return out
	}
	paths := slices.Collect(maps.Keys(t.sites))
	for path := range t.suite {
		if t.sites[path] == nil {
			paths = append(paths, path)
		}
	}
	for _, path := range paths {
		if p := r.byPath[path]; p != nil {
			addReached(out, p, t.sites[path], t.suite[path], !t.usable)
		}
	}
	// The sites are those of the whole run; a shard runs one mutant in
	// Count of them.
	if n := r.opts.Shard.Count; n > 1 {
		for i := range out {
			out[i] = (out[i] + n - 1) / n
		}
	}
	return out
}

// addReached adds to out, by test, the mutants of p at the sites the test
// ran alone, sites, and at those only the whole suite ran, suite; with
// whole, at every site any of them reached, for every test.
func addReached(out []int, p *load.Package, sites [][]testRun, suite []testRun, whole bool) {
	for s := range p.Sites {
		n := len(p.Sites[s].Mutants)
		alone := s < len(sites) && len(sites[s]) > 0
		switch {
		case whole && alone:
			for i := range out {
				out[i] += n
			}
		case alone:
			for _, tr := range sites[s] {
				if tr.test < len(out) {
					out[tr.test] += n
				}
			}
		case s < len(suite) && suite[s].runs > 0:
			for i := range out {
				out[i] += n
			}
		}
	}
}
