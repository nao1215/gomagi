package engine

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/nao1215/gomagi/internal/coverage"
	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/schemata"
)

// A package's tests are not the only ones that can catch its mutants: the
// tests of a package that imports it run its code too. Once every package
// has run, the mutants its own tests let live or never reached run with the
// tests of each other package the patterns name whose test binary links it,
// and those tests may kill them. The coverage build of such a package
// instruments the packages it links as well, so the runs that measure its
// tests one by one also tell which of them reach each of those sites; a
// survivor then runs only these tests, as a mutant does in its own package.

// testerList is go list's answer on the test binaries of the patterns,
// which arrives while the packages load.
type testerList struct {
	done    chan struct{}
	testers []gotool.TestDeps
	err     error
}

// listTesters starts go list on the test binaries of o's patterns. It
// returns nil when no survivor runs with the tests of another package.
func listTesters(ctx context.Context, o Options) *testerList {
	if o.SkipSuite {
		return nil
	}
	l := &testerList{done: make(chan struct{})}
	go func() {
		defer close(l.done)
		l.testers, l.err = gotool.ListTestDeps(ctx, o.Dir, o.Patterns, o.Tags)
	}()
	return l
}

// wait returns go list's answer once it arrives; nothing when l is nil.
func (l *testerList) wait(ctx context.Context) ([]gotool.TestDeps, error) {
	if l == nil {
		return nil, nil
	}
	select {
	case <-l.done:
		return l.testers, l.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// testerReach is what the coverage runs of one package's tests reached in
// the other packages its test binary links: each test alone, and the whole
// suite when a test failed or skipped something alone.
type testerReach struct {
	// tests and duration are the package's top-level tests and how long
	// each took alone, full how long the whole suite took.
	tests    []string
	duration []time.Duration
	full     time.Duration
	// usable reports whether sites and suite together name the tests that
	// reach every site: not when the whole suite failed with coverage, or
	// starts a process that runs the package where no test does alone.
	usable, broken bool
	// sites holds, by the import path of a linked package, the tests that
	// ran each of its sites alone, in the order of the package's Sites.
	sites map[string][][]testRun
	// suite holds, the same way, how often the whole suite ran each site
	// that no test ran alone.
	suite map[string][]testRun
}

// linkedTo returns, sorted, the packages with mutants other than p whose
// code p's test binary links from p's module; none when go list failed,
// which elsewhere then notes.
func (r *runner) linkedTo(ctx context.Context, p *load.Package) []string {
	testers, err := r.testers.wait(ctx)
	if err != nil {
		return nil
	}
	var out []string
	for _, t := range testers {
		if t.ImportPath != p.ImportPath {
			continue
		}
		for _, d := range t.Deps {
			if q := r.byPath[d]; q != nil && q.ImportPath != p.ImportPath && q.ModuleDir == p.ModuleDir {
				out = append(out, d)
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// coverDirs maps the import path of u's package and of each package its
// tests link to the directory of its files.
func (r *runner) coverDirs(u *unit) map[string]string {
	dirs := map[string]string{u.pkg.ImportPath: u.pkg.Dir}
	for _, path := range u.linked {
		dirs[path] = r.byPath[path].Dir
	}
	return dirs
}

// addReach records which sites of the packages u's tests link test i ran,
// from what each holds of every package. A site the test is already known
// to run keeps what it has, so a second measurement of the test only adds.
func (r *runner) addReach(u *unit, i int, each map[string]coverage.Executed) {
	if len(u.linked) == 0 {
		return
	}
	reached := make(map[string][][]testRun, len(u.linked))
	for _, path := range u.linked {
		counts, loops := siteCounts(r.byPath[path].Sites, each[path])
		runs := make([][]testRun, len(counts))
		for s, n := range counts {
			if n > 0 {
				runs[s] = []testRun{{test: i, runs: n, loops: loops[s]}}
			}
		}
		reached[path] = runs
	}
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	t := r.reachOf(u.pkg.ImportPath)
	for path, runs := range reached {
		if t.sites[path] == nil {
			t.sites[path] = make([][]testRun, len(runs))
		}
		for s, tr := range runs {
			if len(tr) > 0 && !slices.ContainsFunc(t.sites[path][s], func(r testRun) bool { return r.test == i }) {
				t.sites[path][s] = append(t.sites[path][s], tr...)
			}
		}
	}
}

// reachOf returns what the tests of the package path reached, creating it;
// the caller holds reachMu.
func (r *runner) reachOf(path string) *testerReach {
	if r.reach == nil {
		r.reach = map[string]*testerReach{}
	}
	t := r.reach[path]
	if t == nil {
		t = &testerReach{sites: map[string][][]testRun{}, suite: map[string][]testRun{}}
		r.reach[path] = t
	}
	return t
}

// addSuiteReach records which sites of the packages u's tests link the
// whole suite ran, from what each holds of every package, when no test ran
// them alone; passed false records that the suite failed instead.
func (r *runner) addSuiteReach(u *unit, each map[string]coverage.Executed, passed bool) {
	if len(u.linked) == 0 {
		return
	}
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	t := r.reachOf(u.pkg.ImportPath)
	if !passed {
		t.broken = true
		return
	}
	for _, path := range u.linked {
		counts, loops := siteCounts(r.byPath[path].Sites, each[path])
		suite := make([]testRun, len(counts))
		for s, n := range counts {
			if n > 0 && (s >= len(t.sites[path]) || len(t.sites[path][s]) == 0) {
				suite[s] = testRun{runs: n, loops: loops[s]}
			}
		}
		t.suite[path] = suite
	}
}

// finishReach records u's tests and whether its coverage runs name the
// tests that reach every site of the linked packages.
func (r *runner) finishReach(u *unit) {
	if len(u.linked) == 0 {
		return
	}
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	t := r.reachOf(u.pkg.ImportPath)
	t.tests, t.duration, t.full = slices.Clone(u.tests), slices.Clone(u.duration), u.full
	t.usable = !u.started && !t.broken
}

// reached returns what the tests of the package path reached when it names
// the tests that reach every site, nil otherwise.
func (r *runner) reached(path string) *testerReach {
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	if t := r.reach[path]; t != nil && t.usable {
		return t
	}
	return nil
}

// measureTester measures the tests of the package path one by one with
// coverage, as its own run does, when that run did not: none of its
// mutants are in this run, as --diff, --exclude or --shard can leave a
// package, or its result came from the cache without what its tests reach.
// The survivors of the packages they link then run only the tests that
// reach them. When the tests cannot be measured, the survivors run the
// whole suite, as suiteJobs has them.
func (r *runner) measureTester(ctx context.Context, path string, execs bool) {
	r.reachMu.Lock()
	_, known := r.reach[path]
	r.reachMu.Unlock()
	p := r.loaded[path]
	if known || p == nil {
		return
	}
	// Every package has finished, so its notes go out at once.
	u := &unit{rank: len(r.loaded), pool: r.pool, stall: r.stall, pkg: p, original: map[string]string{}, narrowed: r.opts.Include != nil}
	u.work = testerWork(r.tmp, elsewhereSeq.Add(1))
	if err := os.MkdirAll(u.work, 0o750); err != nil {
		return
	}
	defer gotool.RemoveAll(u.work) //nolint:errcheck // the work directory is removed at the end anyway.
	coverErr, err := r.buildCover(ctx, u)
	if err != nil || <-coverErr != nil || len(u.linked) == 0 {
		return
	}
	if _, err := os.Stat(u.coverBin); err != nil {
		return
	}
	u.bin = u.coverBin
	tests, err := r.listTests(ctx, u)
	if err != nil {
		return
	}
	covdata, err := u.startMeasure(tests)
	if err != nil {
		return
	}
	if r.measureEach(ctx, u, execs, covdata) != nil {
		return
	}
	// The suite did not run on its own; the tests together stand for it,
	// or the suite that ran for the commands they build where that took
	// longer, as it does when a test skips alone.
	var alone time.Duration
	for i := range u.tests {
		alone += u.duration[i]
	}
	u.full = max(u.full, alone)
	r.finishReach(u)
	r.warnTester(u, u.slowWarnings(r.reachedElsewhere(u)))
}

// hasFiles reports whether dir holds anything. A directory that cannot be
// read counts as empty.
func hasFiles(dir string) bool {
	wrote, err := os.ReadDir(dir)
	return err == nil && len(wrote) > 0
}

// measureEach measures what each test of u reaches, alone, by the whole
// suite, and in the commands the tests build.
func (r *runner) measureEach(ctx context.Context, u *unit, execs bool, covdata string) error {
	var mu sync.Mutex
	again, err := r.coverEach(ctx, u, covdata, &mu)
	if err != nil {
		return err
	}
	if err := r.coverAlone(ctx, u, again, covdata, &mu); err != nil {
		return err
	}
	if err := r.reachBySuite(ctx, u, covdata); err != nil {
		return err
	}
	return r.coverBuilt(ctx, u, execs, covdata, &mu)
}

// coverBuilt measures what the commands that the tests of u build with the
// go command run, where there are any. The run of a package with mutants
// learns of them from the processes that hold the rewritten package, which
// a package measured only for its tests does not have. So the whole suite
// runs once with -cover in GOFLAGS, and where a command then wrote what it
// ran, each test is measured so, as coverStarted does for the tests that
// start a process. A suite that does not pass so changes nothing.
func (r *runner) coverBuilt(ctx context.Context, u *unit, execs bool, covdata string, mu *sync.Mutex) error {
	if !execs {
		// Nothing of the run that the tests link imports os/exec.
		return nil
	}
	profile, children := filepath.Join(u.work, "cover-built-suite.out"), filepath.Join(covdata, "built-suite")
	if err := os.MkdirAll(children, 0o750); err != nil {
		return err
	}
	flags := gotool.WithCover(os.Getenv("GOFLAGS"))
	release := r.hold(false)
	res, err := u.execute(ctx, gotool.Run{
		Bin: u.coverBin, Dir: u.pkg.Dir, Timeout: startTimeout, Env: []string{"GOCOVERDIR=" + children, "GOFLAGS=" + flags}, TempRoot: r.tests,
		Args: gotool.Selection{Timeout: suiteLimit, CoverProfile: profile}.Args(),
	}, share, 0)
	release()
	if err != nil || !res.Passed {
		return err
	}
	u.full = res.Elapsed
	if !hasFiles(children) {
		return nil
	}
	for i := range u.starter {
		u.starter[i] = !u.excluded[i]
	}
	if err := r.coverStarted(ctx, u, covdata, mu); err != nil {
		return err
	}
	// What a command ran only in the whole suite, as for a test that
	// skips alone, runs the whole suite.
	if b, err := readProfile(ctx, profile, children); err == nil {
		if each, err := coverage.ParseEach(b, r.coverDirs(u)); err == nil {
			r.addSuiteReach(u, each, true)
		}
	}
	return nil
}

// warnTester sends the warnings of u, a package measured only for the
// tests of others, and keeps them for its result.
func (r *runner) warnTester(u *unit, warnings []string) {
	if len(warnings) == 0 {
		return
	}
	r.warn(u, warnings)
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	if r.testerWarnings == nil {
		r.testerWarnings = map[string][]string{}
	}
	r.testerWarnings[u.pkg.ImportPath] = warnings
}

// addTesterWarnings adds to results the warnings of the packages measured
// only for the tests of others. It runs once those runs end, as they read
// results.
func (r *runner) addTesterWarnings(results []Package) {
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	for i := range results {
		results[i].Warnings = append(results[i].Warnings, r.testerWarnings[results[i].ImportPath]...)
	}
}

// cachedReach is a testerReach as the cache keeps it. Which sites a package
// has depends on the flags of a run, so each holds its sites by siteKey.
type cachedReach struct {
	Tests    []string
	Duration []time.Duration
	Full     time.Duration
	Usable   bool
	// Sites holds, by the import path of a linked package and then by
	// siteKey, the runs of each of its sites.
	Sites map[string]map[string]cachedSite
}

// cachedSite is what the tests ran of one site: Alone each test that ran
// it alone, Suite the whole suite when no test did.
type cachedSite struct {
	Alone []cachedRun `json:",omitempty"`
	Suite *cachedRun  `json:",omitempty"`
}

// cachedRun is a testRun as the cache keeps it.
type cachedRun struct {
	Test        int `json:",omitempty"`
	Runs, Loops int64
}

// siteKey names s by what decides which runs reach it: its place, the part
// of it coverage counts and the loops of its function.
func siteKey(moduleDir string, s *mutant.Site) string {
	return fmt.Sprintf("%s:%d:%d:%d:%d:%v:%v", relTo(moduleDir, s.File), s.Line, s.Column, s.AnchorLine, s.AnchorColumn, s.Body, s.Loops)
}

// cacheReach returns what u's tests reached of the packages they link, as
// the cache keeps it; nil when they link none.
func (r *runner) cacheReach(u *unit) *cachedReach {
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	t := r.reach[u.pkg.ImportPath]
	if t == nil || len(u.linked) == 0 {
		return nil
	}
	c := &cachedReach{Tests: t.tests, Duration: t.duration, Full: t.full, Usable: t.usable, Sites: map[string]map[string]cachedSite{}}
	for _, path := range u.linked {
		q := r.byPath[path]
		sites := make(map[string]cachedSite, len(q.Sites))
		for s := range q.Sites {
			var cs cachedSite
			if s < len(t.sites[path]) {
				for _, tr := range t.sites[path][s] {
					cs.Alone = append(cs.Alone, cachedRun{Test: tr.test, Runs: tr.runs, Loops: tr.loops})
				}
			}
			if suite := t.suite[path]; s < len(suite) && suite[s].runs > 0 {
				cs.Suite = &cachedRun{Runs: suite[s].runs, Loops: suite[s].loops}
			}
			sites[siteKey(q.ModuleDir, &q.Sites[s])] = cs
		}
		c.Sites[path] = sites
	}
	return c
}

// restoreReach records what the tests of u's package reached, from c, a
// result of the cache. It records nothing when c lacks a site of a package
// the tests link, as when an earlier run had other flags; measureTester
// then measures the tests if a survivor needs them.
func (r *runner) restoreReach(ctx context.Context, u *unit, c *cachedReach) {
	if c == nil {
		return
	}
	t := &testerReach{tests: c.Tests, duration: c.Duration, full: c.Full, usable: c.Usable, sites: map[string][][]testRun{}, suite: map[string][]testRun{}}
	for _, path := range r.linkedTo(ctx, u.pkg) {
		q, stored := r.byPath[path], c.Sites[path]
		alone, suite := make([][]testRun, len(q.Sites)), make([]testRun, len(q.Sites))
		for s := range q.Sites {
			cs, ok := stored[siteKey(q.ModuleDir, &q.Sites[s])]
			if !ok {
				return
			}
			for _, cr := range cs.Alone {
				alone[s] = append(alone[s], testRun{test: cr.Test, runs: cr.Runs, loops: cr.Loops})
			}
			if cs.Suite != nil {
				suite[s] = testRun{runs: cs.Suite.Runs, loops: cs.Suite.Loops}
			}
		}
		t.sites[path], t.suite[path] = alone, suite
	}
	r.reachMu.Lock()
	defer r.reachMu.Unlock()
	if r.reach == nil {
		r.reach = map[string]*testerReach{}
	}
	r.reach[u.pkg.ImportPath] = t
}

// elsewhere runs the survivors of results with the tests of the other
// packages the patterns name, and marks those these tests kill. A package
// whose tests cannot run for them is noted and left out; nothing here fails
// the run.
func (r *runner) elsewhere(ctx context.Context, results []Package) {
	if r.opts.SkipSuite {
		return
	}
	var targets []int
	for i := range results {
		if p := r.byPath[results[i].ImportPath]; p != nil && len(survivors(results[i], p)) > 0 {
			targets = append(targets, i)
		}
	}
	if len(targets) == 0 {
		return
	}
	testers, err := r.testers.wait(ctx)
	if err != nil {
		r.opts.Observer.Note("the survivors did not run with the tests of other packages: " + err.Error())
		return
	}
	byTester := map[string][]elsewherePair{}
	for _, i := range targets {
		r.addPairs(byTester, i, linking(testers, r.byPath[results[i].ImportPath]))
	}
	groups := slices.Sorted(maps.Keys(byTester))
	err = r.runPairs(ctx, results, groups, byTester)
	r.addTesterWarnings(results)
	if err != nil {
		return
	}
	// A mutant that the tests of several packages kill counts once, for
	// the first of them by import path, as the notes come in that order.
	killed := 0
	for _, path := range groups {
		for _, pr := range byTester[path] {
			killed += r.markKills(&results[pr.res], pr)
		}
	}
	if killed > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d mutants that the tests of their own package let live or never reached were killed by the tests of another package", killed))
	}
	if n := r.elsewhereTimedOut.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d runs of survivors with the tests of another package hit the time limit; they kill nothing", n))
	}
}

// elsewherePair is one package's survivors, results[res], to run with the
// tests of t, and what came of it: the tests that killed each mutant, by
// ID, or why they did not run.
type elsewherePair struct {
	res   int
	t     gotool.TestDeps
	kills map[int][]string
	err   error
	// Testers of the same package hand off its confirmed kills in import
	// path order. The first has no before, the last no after.
	before, after chan map[int]bool
}

// addPairs links the testers of results[i] in import path order. Each can
// leave its kills for the next even if that tester is busy with another
// package, or the context ends before it starts.
func (r *runner) addPairs(byTester map[string][]elsewherePair, i int, linked []gotool.TestDeps) {
	var before chan map[int]bool
	for k, t := range linked {
		var after chan map[int]bool
		if !r.opts.allTesters && k+1 < len(linked) {
			after = make(chan map[int]bool, 1)
		}
		byTester[t.ImportPath] = append(byTester[t.ImportPath], elsewherePair{res: i, t: t, before: before, after: after})
		before = after
	}
}

// guardWork is the directory under tmp for the copies of the files of
// group g's package. It is apart from testerWork, which a measurement
// removes when it is done.
func guardWork(tmp string, g int) string {
	return filepath.Join(tmp, "guard"+strconv.Itoa(g))
}

// testerWork is the work directory under tmp of the measurement numbered
// seq of a tester.
func testerWork(tmp string, seq int64) string {
	return filepath.Join(tmp, "tester"+strconv.FormatInt(seq, 10))
}

// runPairs runs the pairs of byTester, a group per package whose tests
// run, groups in the order given. The groups go side by side, each running
// the survivors of one package at a time: the guard of a directory must not
// undo what other runs there are writing, and the guards of two packages'
// directories leave each other's files alone.
func (r *runner) runPairs(ctx context.Context, results []Package, groups []string, byTester map[string][]elsewherePair) error {
	return parallel(ctx, len(groups), len(groups), func(_, g int) error {
		pairs := byTester[groups[g]]
		// What the tests of the group's package write into its directory
		// goes when the group is done, from the runs that measure them on.
		t := pairs[0].t
		guard, err := r.guardDir(guardWork(r.tmp, g), t.Dir, t.ImportPath)
		if err == nil {
			r.measureTester(ctx, groups[g], byTester[groups[g]][0].t.Execs)
		}
		for k := range pairs {
			pr := &pairs[k]
			pr.err = err
			r.runPair(ctx, results[pr.res], pr)
			if ctx.Err() != nil {
				break
			}
		}
		if err != nil {
			return ctx.Err()
		}
		if _, err := guard.undo(); err != nil {
			r.opts.Observer.Note(fmt.Sprintf("%s: could not undo what its tests wrote into its directory: %v", t.ImportPath, err))
		}
		return ctx.Err()
	})
}

// runPair waits only for earlier testers of res, holding no worker. Every
// wait is for a smaller import path, so there is no cycle. Even a tester
// whose guard failed passes the earlier kills on to the next one.
func (r *runner) runPair(ctx context.Context, res Package, pr *elsewherePair) {
	var killed map[int]bool
	if pr.before != nil {
		select {
		case killed = <-pr.before:
		case <-ctx.Done():
			return
		}
	}
	if pr.err == nil {
		pr.kills, pr.err = r.cachedElsewhere(ctx, r.byPath[res.ImportPath], res, pr.t, killed)
	}
	if pr.after != nil {
		if killed == nil {
			killed = make(map[int]bool)
		}
		for id := range pr.kills {
			killed[id] = true
		}
		pr.after <- killed
	}
}

// markKills marks the mutants of res that pr killed and no other tests
// killed before, notes why pr did not run, and returns how many it marked.
func (r *runner) markKills(res *Package, pr elsewherePair) int {
	if pr.err != nil {
		r.opts.Observer.Note(fmt.Sprintf("%s: the survivors did not run with the tests of %s: %v", res.ImportPath, pr.t.ImportPath, pr.err))
	}
	n := 0
	for i := range res.Mutants {
		m := &res.Mutants[i]
		if by, ok := pr.kills[m.ID]; ok && m.Status != Killed {
			m.Status, m.KilledBy, m.KilledIn = Killed, by, pr.t.ImportPath
			n++
		}
	}
	return n
}

// survivors returns the IDs of the mutants of res, the result of p, that
// its tests let live or never reached: those the shared binary switches,
// and those compiled one at a time where coverage tells which tests reach
// them. A constant expression and the initializer of a package variable
// have no coverage block, so every test of every importer would run for
// each such mutant with a binary of its own, and they are left out.
func survivors(res Package, p *load.Package) []int {
	var ids []int
	alone := aloneReached(p)
	for _, m := range res.Mutants {
		if (m.Status == Lived || m.Status == NotCovered) && (!m.Rebuilt || alone[m.ID]) {
			ids = append(ids, m.ID)
		}
	}
	return ids
}

// aloneReached returns the IDs of the mutants of p, when it is not nil,
// whose sites cannot be switched and are neither a constant expression nor
// the initializer of a package variable.
func aloneReached(p *load.Package) map[int]bool {
	ids := map[int]bool{}
	if p == nil {
		return ids
	}
	for i := range p.Sites {
		if s := &p.Sites[i]; !s.Constant && !s.Init {
			for _, m := range s.Mutants {
				ids[m.ID] = true
			}
		}
	}
	return ids
}

// linking returns the testers, other than p's own, whose test binaries
// link p from its module, in the order of their import paths.
func linking(testers []gotool.TestDeps, p *load.Package) []gotool.TestDeps {
	var out []gotool.TestDeps
	for _, t := range testers {
		if t.ImportPath != p.ImportPath && t.ModuleDir == p.ModuleDir && slices.Contains(t.Deps, p.ImportPath) {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b gotool.TestDeps) int { return strings.Compare(a.ImportPath, b.ImportPath) })
	return out
}

// elsewhereSeq numbers the work directories of killElsewhere.
var elsewhereSeq atomic.Int64

// killElsewhere runs the survivors of res, the result of p, with the tests
// of t and returns the tests that killed each it killed, by mutant ID.
func (r *runner) killElsewhere(ctx context.Context, p *load.Package, res Package, t gotool.TestDeps, only []int, killed map[int]bool) (elsewhereOutcome, error) {
	ids := survivors(res, p)
	if only != nil {
		ids = slices.DeleteFunc(ids, func(id int) bool { return !slices.Contains(only, id) })
	}
	if len(ids) == 0 {
		return elsewhereOutcome{complete: true}, nil
	}
	u := &unit{pool: r.pool, stall: r.stall, pkg: p, sites: survivorSites(p.Sites, ids, rebuiltIDs(res)), original: map[string]string{}, logInputs: r.opts.CacheDir != ""}
	u.work = filepath.Join(r.tmp, "elsewhere"+strconv.FormatInt(elsewhereSeq.Add(1), 10))
	defer gotool.RemoveAll(u.work) //nolint:errcheck // the work directory is removed at the end anyway.
	var jobs []elsewhereJob
	var err error
	if reach := r.reached(t.ImportPath); reach != nil {
		jobs = coveringJobs(u, p, reach)
	} else if jobs, err = r.suiteJobs(ctx, u, t); err != nil {
		return elsewhereOutcome{}, err
	}
	// Keep the switched sources unchanged. Only the runs are redundant,
	// and only while an earlier tester still kills these mutants. A later
	// run reading this pair from the cache must reconsider them.
	if len(killed) > 0 {
		jobs = slices.DeleteFunc(jobs, func(j elsewhereJob) bool {
			if !killed[j.id] {
				return false
			}
			u.again = append(u.again, j.id)
			return true
		})
	}
	if len(jobs) == 0 {
		return elsewhereOutcome{again: u.again, complete: true}, nil
	}
	bin, err := r.buildElsewhere(ctx, u, t)
	if err != nil {
		return elsewhereOutcome{}, err
	}
	// The tests that fail beside a copy of their suite run last, one run
	// at a time, so no worker waits for them while other runs are left.
	by, err := r.runElsewhereJobs(ctx, u, t, bin, jobs)
	slices.Sort(u.again)
	out := elsewhereOutcome{kills: map[int][]string{}, inputs: u.inputs, again: slices.Compact(u.again), complete: !u.inputsLost}
	for i, j := range jobs {
		if by[i] != nil {
			out.kills[j.id] = by[i]
		}
	}
	return out, err
}

// runElsewhereJobs runs jobs with the tests of t and returns the tests
// that killed the mutant of each, nil where none did.
func (r *runner) runElsewhereJobs(ctx context.Context, u *unit, t gotool.TestDeps, bin string, jobs []elsewhereJob) ([][]string, error) {
	by := make([][]string, len(jobs))
	later := make([]bool, len(jobs))
	err := parallel(ctx, max(r.opts.Workers, 1), len(jobs), func(_, i int) error {
		viable, err := r.buildOne(ctx, u, t, &jobs[i], i)
		if err != nil || !viable {
			return err
		}
		by[i], later[i], err = r.runElsewhereShared(ctx, u, t, bin, jobs[i])
		if !later[i] {
			dropOne(&jobs[i])
		}
		return err
	})
	for i := range jobs {
		if err != nil {
			break
		}
		if later[i] {
			by[i], err = r.runElsewhereAlone(ctx, u, t, bin, jobs[i])
			dropOne(&jobs[i])
		}
	}
	return by, err
}

// elsewhereOutcome is what came of running a package's survivors with the
// tests of another package: the tests that killed each mutant they
// killed, by mutant ID, what those runs read, the mutants to run again
// rather than read from the cache, as a run of theirs hit its time limit
// or lost what it read, and whether what the runs read is all known, so
// the outcome may be stored.
type elsewhereOutcome struct {
	kills    map[int][]string
	inputs   testInputs
	again    []int
	complete bool
}

// elsewhereJob is one survivor to run with the tests of another package:
// the tests to run, none for all of them, how often they ran its site and
// its function's loops without it, and how long they may take with it.
//
// one is the binary of those tests compiled with only this mutant, for a
// mutant the shared binary cannot switch; empty otherwise.
type elsewhereJob struct {
	site, id    int
	only        []string
	runs, loops int64
	timeout     time.Duration
	one         string
}

// buildOne compiles the tests of t with only the mutant of j, the i-th job,
// applied when the shared binary cannot switch it, and sets j.one. It
// reports false when the mutant does not compile there.
func (r *runner) buildOne(ctx context.Context, u *unit, t gotool.TestDeps, j *elsewhereJob, i int) (bool, error) {
	site := &u.sites[j.site]
	k := slices.IndexFunc(site.Mutants, func(m mutant.Mutant) bool { return m.ID == j.id })
	if !site.Fallback || k < 0 {
		return true, nil
	}
	dir := filepath.Join(u.work, "one"+strconv.Itoa(i))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return false, fmt.Errorf("create work directory: %w", err)
	}
	// The binary has no runtime of the shared one to watch its memory.
	applied, err := schemata.WithGuard(mutant.Apply(u.pkg.Sources[site.File], site, site.Mutants[k]))
	if err != nil {
		return false, err
	}
	src := filepath.Join(dir, filepath.Base(site.File))
	if err := os.WriteFile(src, applied, 0o600); err != nil {
		return false, fmt.Errorf("write mutant source: %w", err)
	}
	overlayFile := filepath.Join(dir, overlayName)
	if err := gotool.WriteOverlay(overlayFile, gotool.Overlay{site.File: src}); err != nil {
		return false, err
	}
	bin := gotool.TestBinary(dir, t.ImportPath)
	err = u.build(ctx, gotool.BuildOptions{ModuleDir: t.ModuleDir, ImportPath: t.ImportPath, Output: bin, OverlayFile: overlayFile, Tags: r.opts.Tags})
	if _, failed := errors.AsType[*gotool.BuildError](err); failed {
		_ = gotool.RemoveAll(dir) //nolint:errcheck // the work directory is removed at the end anyway.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	j.one = bin
	return true, nil
}

// dropOne removes the binary compiled for j alone, with its directory.
func dropOne(j *elsewhereJob) {
	if j.one != "" {
		_ = gotool.RemoveAll(filepath.Dir(j.one)) //nolint:errcheck // the work directory is removed at the end anyway.
	}
}

// rebuiltIDs returns the IDs of the mutants of res compiled one at a time.
func rebuiltIDs(res Package) map[int]bool {
	ids := map[int]bool{}
	for _, m := range res.Mutants {
		if m.Rebuilt {
			ids[m.ID] = true
		}
	}
	return ids
}

// coveringJobs returns the jobs of u's survivors that a test measured in
// reach ran, each with only the tests that ran its site, the quickest
// first. u's sites are those of p with only the survivors left.
func coveringJobs(u *unit, p *load.Package, reach *testerReach) []elsewhereJob {
	of := map[int]int{}
	for s := range p.Sites {
		for _, m := range p.Sites[s].Mutants {
			of[m.ID] = s
		}
	}
	var jobs []elsewhereJob
	for s := range u.sites {
		o := of[u.sites[s].Mutants[0].ID]
		var ran []testRun
		if alone := reach.sites[p.ImportPath]; o < len(alone) {
			ran = alone[o]
		}
		if len(ran) == 0 {
			// A site only the whole suite reached runs the whole suite.
			if suite := reach.suite[p.ImportPath]; o < len(suite) && suite[o].runs > 0 {
				for _, m := range u.sites[s].Mutants {
					jobs = append(jobs, elsewhereJob{site: s, id: m.ID, runs: suite[o].runs, loops: suite[o].loops, timeout: reach.full*timeoutFactor + freshSlack})
				}
			}
			continue
		}
		ran = slices.SortedFunc(slices.Values(ran), func(a, b testRun) int { return cmp.Compare(reach.duration[a.test], reach.duration[b.test]) })
		j := elsewhereJob{site: s, timeout: freshSlack}
		for _, tr := range ran {
			j.only = append(j.only, reach.tests[tr.test])
			j.runs += tr.runs
			j.loops += tr.loops
			j.timeout += reach.duration[tr.test] * timeoutFactor
		}
		for _, m := range u.sites[s].Mutants {
			j.id = m.ID
			jobs = append(jobs, j)
		}
	}
	return jobs
}

// suiteJobs returns the jobs of u's survivors that the whole suite of t
// reaches, each to run that whole suite, when the tests of t were not
// measured one by one.
func (r *runner) suiteJobs(ctx context.Context, u *unit, t gotool.TestDeps) ([]elsewhereJob, error) {
	lines, full, err := r.reachElsewhere(ctx, u, t)
	if err != nil || full == 0 {
		return nil, err
	}
	var jobs []elsewhereJob
	for s := range u.sites {
		n := siteRuns(lines, &u.sites[s])
		if n == 0 {
			continue
		}
		for _, m := range u.sites[s].Mutants {
			jobs = append(jobs, elsewhereJob{site: s, id: m.ID, runs: n, loops: loopRuns(lines, &u.sites[s]), timeout: full*timeoutFactor + freshSlack})
		}
	}
	return jobs, nil
}

// survivorSites returns the sites of sites with only the mutants ids names,
// leaving out the sites with none. Only the sites of the mutants rebuilt
// names stay out of the shared binary.
func survivorSites(sites []mutant.Site, ids []int, rebuilt map[int]bool) []mutant.Site {
	var out []mutant.Site
	for _, s := range sites {
		kept := slices.DeleteFunc(slices.Clone(s.Mutants), func(m mutant.Mutant) bool { return !slices.Contains(ids, m.ID) })
		if len(kept) > 0 {
			s.Mutants, s.Fallback = kept, rebuilt[kept[0].ID]
			out = append(out, s)
		}
	}
	return out
}

// reachElsewhere runs the tests of t without a mutant, with u's package
// instrumented, and returns which of its lines they ran and how long they
// took; no time when they do not pass, and then no mutant runs with them.
func (r *runner) reachElsewhere(ctx context.Context, u *unit, t gotool.TestDeps) (coverage.Executed, time.Duration, error) {
	dir := filepath.Join(u.work, "cover")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, 0, fmt.Errorf("create work directory: %w", err)
	}
	bin := gotool.TestBinary(dir, t.ImportPath)
	if err := u.build(ctx, gotool.BuildOptions{ModuleDir: t.ModuleDir, ImportPath: t.ImportPath, Output: bin, Tags: r.opts.Tags, Cover: true, CoverPkg: u.pkg.ImportPath}); err != nil {
		return nil, 0, err
	}
	if _, err := os.Stat(bin); errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	}
	profile, children := filepath.Join(dir, "cover.out"), filepath.Join(dir, "children")
	if err := os.MkdirAll(children, 0o750); err != nil {
		return nil, 0, fmt.Errorf("create work directory: %w", err)
	}
	res, _, err := r.runElsewhereOnce(ctx, u, gotool.Run{
		Bin: bin, Dir: t.Dir, Env: []string{"GOCOVERDIR=" + children}, Timeout: startTimeout,
		Args: gotool.Selection{CoverProfile: profile, Timeout: suiteLimit}.Args(),
	}, 0)
	if err != nil {
		return nil, 0, err
	}
	if !res.Passed {
		return nil, 0, errors.New("they do not pass without a mutant")
	}
	lines, err := readCoverage(ctx, u, profile, children)
	if err != nil {
		return nil, 0, err
	}
	return lines, max(res.Elapsed, time.Millisecond), nil
}

// buildElsewhere compiles the tests of t with u's survivors switched in
// its package and returns the binary.
func (r *runner) buildElsewhere(ctx context.Context, u *unit, t gotool.TestDeps) (string, error) {
	dir := filepath.Join(u.work, "switched")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", fmt.Errorf("create work directory: %w", err)
	}
	overlay, err := writeSources(u, filepath.Join(u.work, "src"), schemata.WithRuntime, nil)
	if err != nil {
		return "", err
	}
	overlayFile := filepath.Join(dir, overlayName)
	if err := gotool.WriteOverlay(overlayFile, overlay); err != nil {
		return "", err
	}
	bin := gotool.TestBinary(dir, t.ImportPath)
	return bin, u.build(ctx, gotool.BuildOptions{ModuleDir: t.ModuleDir, ImportPath: t.ImportPath, Output: bin, Tags: r.opts.Tags, OverlayFile: overlayFile})
}

// runElsewhere runs the tests of t that j names with j's mutant switched
// on in bin and returns the tests that killed it, nil when none did. A kill
// counts only when the failing tests fail with the mutant again and then
// pass without it, as a kill in the mutant's own package counts only when
// it repeats; a run that hits a limit kills nothing here. Tests that fail
// once and pass when repeated may have hidden a test after them, so the
// tests j names run once more before the mutant lives.
//
// Tests that fail beside a copy of their suite run one at a time. Beside a
// copy for another mutant such a test fails, and fails again, and passes
// without the mutant once the copy ended, which looked like a kill. Of the
// tests j names only those wait, after the others found no kill.
func (r *runner) runElsewhere(ctx context.Context, u *unit, t gotool.TestDeps, bin string, j elsewhereJob) ([]string, error) {
	kills, later, err := r.runElsewhereShared(ctx, u, t, bin, j)
	if err != nil || !later {
		return kills, err
	}
	return r.runElsewhereAlone(ctx, u, t, bin, j)
}

// runElsewhereShared runs the tests of j that may run beside other runs
// and reports whether tests that must run alone are left for
// runElsewhereAlone: there are some and no kill was found yet.
func (r *runner) runElsewhereShared(ctx context.Context, u *unit, t gotool.TestDeps, bin string, j elsewhereJob) (kills []string, later bool, err error) {
	c := r.collidingOf(t.ImportPath)
	shared, _, hasShared, hasAlone := c.split(j.only)
	if !hasShared {
		return nil, hasAlone, nil
	}
	if c != nil {
		c.mu.RLock()
		defer c.mu.RUnlock()
	}
	kills, err = r.runElsewhereTests(ctx, u, t, bin, j, shared)
	return kills, hasAlone && kills == nil && err == nil, err
}

// runElsewhereAlone runs the tests of j that fail beside other test
// processes, while no other run of their package's tests is under way.
func (r *runner) runElsewhereAlone(ctx context.Context, u *unit, t gotool.TestDeps, bin string, j elsewhereJob) ([]string, error) {
	c := r.collidingOf(t.ImportPath)
	_, alone, _, hasAlone := c.split(j.only)
	if !hasAlone {
		return nil, nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return r.runElsewhereTests(ctx, u, t, bin, j, alone)
}

// runElsewhereTests is runElsewhere for the tests only names of those j
// names, all of them when it names none.
func (r *runner) runElsewhereTests(ctx context.Context, u *unit, t gotool.TestDeps, bin string, j elsewhereJob, only []string) ([]string, error) {
	env := append(overlayEnv(bin),
		schemata.EnvActive+"="+strconv.Itoa(j.id),
		schemata.EnvHitLimit+"="+strconv.FormatInt(hitLimit(j.runs), 10),
		schemata.EnvMemoryLimit+"="+strconv.FormatUint(r.opts.MemoryLimit, 10),
	)
	if len(u.sites[j.site].Loops) > 0 {
		env = append(env, schemata.EnvLoopLimit+"="+strconv.FormatInt(hitLimit(j.loops), 10))
	}
	// A mutant compiled alone runs in its own binary, which holds it
	// whatever the environment says; bin runs the tests without it.
	with := bin
	if j.one != "" {
		with, env = j.one, append(overlayEnv(j.one), r.aloneEnv()...)
	}
	timeout := j.timeout
	// A run that hit its time limit kills nothing. When a busy machine may
	// have slowed it, the mutant runs again next time rather than come from
	// the cache; one that blocked or spun would only time out again.
	once := func(run gotool.Run, mutant int) (gotool.Result, error) {
		res, slowed, err := r.runElsewhereOnce(ctx, u, run, mutant)
		if err == nil && slowed {
			u.inputsMu.Lock()
			u.again = append(u.again, j.id)
			u.inputsMu.Unlock()
		}
		return res, err
	}
	// selected runs the tests names alone, with mutant or, for 0, without.
	selected := func(names []string, mutant int) (gotool.Result, error) {
		runBin, runEnv := with, env
		if mutant == 0 {
			runBin, runEnv = bin, overlayEnv(bin)
		}
		return once(gotool.Run{Bin: runBin, Dir: t.Dir, Env: runEnv, Timeout: timeout, Args: gotool.Selection{Only: names}.Args()}, mutant)
	}
	// --matrix names every test that kills, so no failure ends the run.
	all := func() (gotool.Result, error) {
		return once(gotool.Run{Bin: with, Dir: t.Dir, Env: env, Timeout: timeout, Args: gotool.Selection{Only: only, FailFast: !r.opts.Matrix}.Args()}, j.id)
	}
	return killsElsewhere(only, all, selected, j.id)
}

// killsElsewhere returns the tests of only that kill mutant: all runs
// them with it, and selected runs the tests it names alone, with the
// mutant it names or, for 0, without one.
func killsElsewhere(only []string, all func() (gotool.Result, error), selected func([]string, int) (gotool.Result, error), mutant int) ([]string, error) {
	// together holds the tests that failed in the first run and passed
	// alone: failing again in the second, they fail on what the tests
	// before them left behind, and the run without a mutant is of them all.
	var together []string
	for range 2 {
		res, err := all()
		if err == nil && crashed(res) {
			return crashKills(only, all, selected, mutant)
		}
		if err != nil || !failedByTests(res) {
			return nil, err
		}
		failed := slices.Compact(slices.Sorted(slices.Values(res.Failed)))
		check := only
		if !slices.Equal(failed, together) {
			repeat, err := selected(failed, mutant)
			if err != nil {
				return nil, err
			}
			if !failedByTests(repeat) {
				together = failed
				continue
			}
			check = failed
		}
		without, err := selected(check, 0)
		if err != nil || !without.Passed {
			return nil, err
		}
		return failed, nil
	}
	return nil, nil
}

// crashed reports whether res ended its process without a test that
// failed, by something other than a guard or the clock: a panic outside
// the goroutine of a test, or an exit, which print no line that names one.
func crashed(res gotool.Result) bool {
	return !res.Passed && !res.TimedOut && !res.OutOfMemory && len(res.Failed) == 0 &&
		res.ExitCode != schemata.ExitEndless && res.ExitCode != schemata.ExitMemory
}

// crashKills returns the tests of only that kill mutant after a run of
// them all that crashed: those that end the process, or fail, twice when
// run alone with it, as a failure that names a test must repeat too. When
// none does, the tests may crash only together, and all of them kill if
// their crash repeats. Either way they must pass together without the
// mutant. With no test named there is none to run alone, and the crash
// kills nothing.
func crashKills(only []string, all func() (gotool.Result, error), run func(names []string, mutant int) (gotool.Result, error), mutant int) ([]string, error) {
	var by []string
	for _, name := range only {
		again, err := repeats(func() (gotool.Result, error) { return run([]string{name}, mutant) })
		if err != nil {
			return nil, err
		}
		if again {
			by = append(by, name)
		}
	}
	if len(by) == 0 {
		if len(only) == 0 {
			return nil, nil
		}
		if res, err := all(); err != nil || !crashed(res) {
			return nil, err
		}
		by = only
	}
	without, err := run(by, 0)
	if err != nil || !without.Passed {
		return nil, err
	}
	return by, nil
}

// repeats reports whether run ends its process or fails twice in a row.
func repeats(run func() (gotool.Result, error)) (bool, error) {
	for range 2 {
		res, err := run()
		if err != nil || (!crashed(res) && !failedByTests(res)) {
			return false, err
		}
	}
	return true, nil
}

// runElsewhereOnce runs one test process on a worker of the pool. When
// the process hit its time limit, it also reports whether a busy machine
// may have slowed it.
func (r *runner) runElsewhereOnce(ctx context.Context, u *unit, run gotool.Run, mutant int) (gotool.Result, bool, error) {
	res, err := r.runElsewhereProcess(ctx, u, run, mutant)
	if err != nil || !res.TimedOut {
		return res, false, err
	}
	// The limit comes from runs on a quieter machine, as in execute: a run
	// a busy one slowed gets retryFactor times it, and one that timed out
	// even so is counted, since it kills nothing.
	slowed := r.slowedByLoad(res, run.Timeout)
	if slowed {
		run.Timeout *= retryFactor
		if res, err = r.runElsewhereProcess(ctx, u, run, mutant); err != nil || !res.TimedOut {
			return res, false, err
		}
		slowed = r.slowedByLoad(res, run.Timeout)
	}
	r.elsewhereTimedOut.Add(1)
	return res, slowed, nil
}

// runElsewhereProcess runs one test process for runElsewhereOnce, with
// mutant active, 0 for none, logging what its tests read when the cache
// is on, as a run of the package's own tests does.
func (r *runner) runElsewhereProcess(ctx context.Context, u *unit, run gotool.Run, mutant int) (gotool.Result, error) {
	if err := u.acquire(ctx, share); err != nil {
		return gotool.Result{}, err
	}
	defer u.pool.release(share)
	defer u.track("tests of another package")()
	run.Memory, run.TempRoot = r.opts.MemoryLimit, r.tests
	return u.launch(ctx, run, mutant)
}
