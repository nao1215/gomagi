// Package engine runs mutation testing on the packages a user names.
//
// For each package it compiles one test binary that holds every switchable
// mutant (package schemata), records which lines each top-level test
// executes, and then runs each mutant against only the tests that reach it.
// A mutant that survives those tests is run once more against the whole
// suite before it is reported as lived, so narrowing the tests never hides a
// kill. Sites that cannot be switched at run time are compiled one mutant at
// a time, the way gremlins does it.
package engine

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sort"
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

// Status is the outcome of one mutant.
type Status string

// The mutant outcomes. The strings are the gremlins ones.
const (
	// Killed means a test failed with the mutant active.
	Killed Status = "KILLED"
	// Lived means every test passed with the mutant active.
	Lived Status = "LIVED"
	// NotCovered means no test executes the mutated line.
	NotCovered Status = "NOT COVERED"
	// TimedOut means the tests did not finish within the time limit.
	TimedOut Status = "TIMED OUT"
	// NotViable means the mutated package does not compile.
	NotViable Status = "NOT VIABLE"
)

// Observer receives the progress of Run. Run makes one call at a time, even
// while several mutants run at once.
type Observer interface {
	// Note is one line about a package, such as a test that fails alone.
	Note(line string)
	// Started reports that the mutants of a package start to run.
	Started(s Start)
	// Warned names a test of the package importPath that may take most of
	// the run. It comes as soon as the tests are timed, before the calls
	// of the packages ahead in order.
	Warned(importPath, text string)
	// Finished reports a mutant that ran, in the order the runs end. A
	// mutant that is not covered or does not compile is not run and only
	// appears in the result.
	Finished(importPath string, m Mutant)
}

// Start describes a package whose mutants start to run; Mutants is 0 for a
// package without any.
type Start struct {
	ImportPath string
	// Module is the path of the module that holds the package.
	Module string
	// Mutants counts the mutants of the package, Rebuilt those compiled one
	// at a time; Tests counts its top-level tests.
	Mutants, Rebuilt, Tests int
	// Build and Coverage are the times the package took to compile and to
	// have each test's coverage measured.
	Build, Coverage time.Duration
}

type discard struct{}

func (discard) Note(string)             {}
func (discard) Started(Start)           {}
func (discard) Warned(string, string)   {}
func (discard) Finished(string, Mutant) {}

// Shard selects one of Count parts of the mutants, numbered from 1, which
// take the mutants of each package in turn. The parts follow the import
// path of a package and the source order of its mutants, so runs over the
// same code select the same mutants.
type Shard struct {
	Index int
	Count int
}

// Options configures Run.
type Options struct {
	// Dir is the directory package patterns are resolved from.
	Dir string
	// Patterns are go package patterns, such as ./shell or ./...
	Patterns []string
	// Tags are build tags, comma separated.
	Tags string
	// Workers is how many test binaries run at the same time. On Linux a
	// binary whose tests used little processor time without a mutant counts
	// as a part of one, so up to eight times as many of those run at once;
	// with one worker every binary runs alone.
	Workers int
	// Include, when set, keeps only the sites it accepts by file and line.
	Include func(file string, line int) bool
	// Disable lists the kinds of mutant to leave out.
	Disable []mutant.Kind
	// Enable lists the kinds of mutant.Optional to make; the others of
	// them are left out.
	Enable []mutant.Kind
	// Critical lists the patterns, resolved from Dir like Patterns, of the
	// packages to test hardest, such as those that refuse callers. In their
	// files every kind of mutant.StatementKinds is made even when Enable
	// leaves it out, unless Disable lists it, every mutant is marked Critical, and
	// a survivor gets a reason. A pattern that names no package fails the
	// run.
	Critical []string
	// Observer receives the progress; nil discards it.
	Observer Observer
	// SkipSuite reports a mutant that the covering tests let live as lived
	// without running the whole suite. It is faster and can miss a kill by a
	// test whose coverage was not recorded, such as a child process.
	SkipSuite bool
	// WholeSuite runs the whole suite for every mutant the covering tests
	// let live. Without it, and without SkipSuite, only a package whose
	// tests start a process that holds it, or whose tests do not all run
	// alone, does: elsewhere the covering tests are every test that can
	// reach the mutant.
	WholeSuite bool
	// Matrix runs every covering test of a mutant instead of stopping at the
	// first failure, so KilledBy lists every test that kills it.
	Matrix bool
	// noServe starts a process for every run, as before the test binaries
	// served runs; the tests compare the two.
	noServe bool
	// noWatch leaves the memory of the test processes unread, as on a
	// system where gomagi cannot read it, so the tests can show what stops
	// a growing mutant there.
	noWatch bool
	// serveAlways keeps the test binaries serving whatever their start
	// costs, so the tests that count the processes a run starts do not
	// depend on the machine.
	serveAlways bool
	// copyDelay holds back the start of the copy of the suite beside its
	// first run, as a loaded machine or a scan of a new executable does on
	// Windows, so the tests can show what a late copy misses.
	copyDelay time.Duration
	// checkCollisions runs the two copies of the suite even when the copy
	// beside the first run passed, which a late copy can do though the
	// suite collides. The tests whose fixtures collide set it, so a loaded
	// runner does not decide their outcomes; runs leave it off for speed.
	checkCollisions bool
	// allTesters runs each survivor with every importer even after one
	// killed it, so tests can compare the two ways of running them.
	allTesters bool
	// Verify is how many switched mutants per package are compiled again on
	// their own to check that the shared binary gave the same outcome.
	Verify int
	// CacheDir, when set, holds the results of packages by a hash of
	// everything that can change them; a package whose hash is stored is
	// reported from there without building or running anything.
	CacheDir string
	// Output, when set, is the file the caller writes its report to. A
	// report inside a package directory is left out of the package's key,
	// or each run would change the key of the next.
	Output string
	// CacheMutants, with CacheDir, keeps the outcome of each mutant of a
	// package whose result is not stored by what the mutant depends on, and
	// runs only the mutants of which some of that changed.
	CacheMutants bool
	// MoveDir is where Go files that mutants write into a package directory
	// are moved, under the import path of the package; empty means a
	// directory named after the time of the run in the user's cache
	// directory, or in the temporary directory without one.
	MoveDir string
	// Shard, when Count is set, keeps every Count-th mutant starting at the
	// Index-th, so Count runs with Index 1 to Count share the work.
	Shard Shard
	// MemoryLimit stops a test process that holds more than this many bytes,
	// 0 for no limit. On Linux the resident memory of the process is polled;
	// elsewhere only the Go heap is checked, from inside the test binary.
	MemoryLimit uint64
}

// Mutant is the result for one mutant.
type Mutant struct {
	ID     int
	Kind   mutant.Kind
	File   string
	Line   int
	Column int
	// EndLine and EndColumn locate the exclusive end of a described expression
	// or statement. For an operator, From gives the exact token instead.
	EndLine, EndColumn int
	From               string
	To                 string
	Status             Status
	// KilledBy lists the top-level tests that failed.
	KilledBy []string
	// KilledIn is the import path of the package whose tests killed the
	// mutant when they are not those of its own package, which let it
	// live or never reached it; empty otherwise.
	KilledIn string
	// CoveredBy lists, sorted, the top-level tests whose coverage reaches
	// the mutant's line without a mutant; empty for a mutant that did not
	// run.
	CoveredBy []string
	// Rebuilt reports that the mutant was compiled on its own instead of
	// being switched inside the shared binary.
	Rebuilt bool
	// SuiteOnly reports that the tests covering the line let the mutant
	// live and the rest of the suite killed it.
	SuiteOnly bool
	// OutOfMemory reports that the mutant was killed by the memory limit
	// rather than by a failing test.
	OutOfMemory bool
	// Critical reports that the mutant is in a package Options.Critical
	// names.
	Critical bool
	// Effect tells, for a survivor of the shared binary, what the recorder
	// saw its operator do in one run of its package's tests without a
	// mutant. Only a mutant that lived keeps it.
	Effect Effect
}

// Effect is what the recorder saw a mutant's operator do in a run of the
// whole suite without a mutant.
type Effect int

const (
	// EffectUnknown means the recorder did not run for the mutant: it
	// was compiled on its own, --covering-only left the suite out, the
	// recorder did not compile, or the mutant died.
	EffectUnknown Effect = iota
	// EffectNone means the operator never gave another value, nor, for a
	// mutant noted whenever it runs, ran at all.
	EffectNone
	// EffectChanged means the operator gave another value at least once.
	EffectChanged
	// EffectRan means the tests ran the mutant's place, for a kind the
	// recorder notes whenever it runs, as what it changes is what runs
	// rather than one value: an emptied block, a removed call, a zeroed
	// return, a changed break, && turned to ||.
	EffectRan
)

// reachedEffect is the Effect of a mutant of kind k the recorder noted.
func reachedEffect(k mutant.Kind) Effect {
	switch k {
	case mutant.RemoveCalls, mutant.RemoveStatements, mutant.RunNow, mutant.BreakRanges, mutant.IgnoreRecovers, mutant.RemoveSelectCases, mutant.RemoveBlocks, mutant.ZeroReturns, mutant.RemoveAssignments, mutant.InvertLoopCtrl, mutant.InvertLogical,
		// The recorder notes a zeroed field or context wherever it runs,
		// whether or not the value was zero already.
		mutant.ZeroFields, mutant.NilContexts,
		// A detached context, another function called, a buffer and a
		// removed break are noted wherever they run, as are min and max.
		mutant.DetachContexts, mutant.SwapCalls, mutant.BufferChannels, mutant.RemoveLoopCtrl, mutant.SwapMinMax,
		// A new empty slice or map differs from any returned one in its
		// capacity or in which map a write reaches.
		mutant.EmptyReturns:
		return EffectRan
	case mutant.ArithmeticBase, mutant.ConditionalsBoundary, mutant.ConditionalsNegation, mutant.IncrementDecrement, mutant.InvertNegatives,
		mutant.InvertAssignments, mutant.RemoveSelfAssignments, mutant.InvertBitwise, mutant.InvertBitwiseAssignments,
		// A forced condition or operand and a dropped ! are noted only
		// where the value they give differs from the original's.
		mutant.RemoveOperands, mutant.ForceConditions, mutant.RemoveNot, mutant.InvertBooleans, mutant.ChangeNumbers, mutant.ChangeStrings, mutant.NilErrors,
		mutant.ReplaceArithmetic, mutant.ReplaceComparisons, mutant.ReplaceBitwise, mutant.ForceLoops, mutant.UnwrapErrors,
		mutant.NegateConditions, mutant.TrueReturns:
	}
	return EffectChanged
}

// Package is the result for one package.
type Package struct {
	ImportPath string
	// Module is the path of the module that holds the package.
	Module string
	Dir    string
	Tests  int
	// TestNames are the top-level tests, examples and fuzz targets of the
	// package, in the order the test binary lists them.
	TestNames []string
	Mutants   []Mutant
	Build     time.Duration
	Coverage  time.Duration
	Mutation  time.Duration
	// Builds and Runs count the test binaries compiled and the test
	// processes started, coverage runs included.
	Builds, Runs int
	// Hints are what a change to the package's tests would improve.
	Hints []Hint
	// Warnings name the tests that may take most of the mutants' time, as
	// the observer got them before the mutants ran.
	Warnings []string `json:",omitempty"`
}

// startTimeout bounds runs whose length is not yet known.
const startTimeout = 10 * time.Minute

// suiteLimit is the -test.timeout of the suite without a mutant: shorter
// than startTimeout, so the binary itself stops and names the tests that
// were still running.
const suiteLimit = startTimeout - time.Minute

// timeoutFactor multiplies the time the selected tests took without a
// mutant to get the limit for a run with one. The limit only catches a
// mutant that blocks: one that loops stops itself by its run count.
const timeoutFactor = 10

// slack is added to every computed time limit, so process start-up and a
// busy machine are not mistaken for an endless loop. A binary compiled for
// one mutant gets freshSlack instead: the first start of a new executable
// can take seconds, as when Windows scans it.
const (
	slack      = 2 * time.Second
	freshSlack = 10 * time.Second
)

// maxRewriteAttempts bounds how often a rewritten package is recompiled after
// moving the sites a compiler error names to the one-at-a-time path.
const maxRewriteAttempts = 16

// Run mutates every package o names and returns one result per package it
// finished. A package that fails is left out of the results and its error is
// joined into the returned error; the other packages still run.
func Run(ctx context.Context, o Options) ([]Package, error) {
	if o.Workers < 1 {
		o.Workers = 1
	}
	if o.Observer == nil {
		o.Observer = discard{}
	}
	keep := load.Filter{Lines: o.Include}
	if len(o.Critical) > 0 {
		critical, err := criticalFiles(ctx, o)
		if err != nil {
			return nil, err
		}
		keep.Critical = critical
	}
	if len(o.Disable) > 0 {
		keep.Kinds = func(k mutant.Kind) bool { return !slices.Contains(o.Disable, k) }
		keep.Disabled = o.Disable
	}
	// An optional kind left out is not made at all, so another kind that
	// would make the same mutant makes it instead.
	keep.Optional = slices.DeleteFunc(slices.Clone(o.Enable), func(k mutant.Kind) bool { return slices.Contains(o.Disable, k) })
	keep.CriticalKinds = slices.DeleteFunc(slices.Clone(mutant.StatementKinds), func(k mutant.Kind) bool { return slices.Contains(o.Disable, k) })
	// go list answers while the packages load; a run that ends first stops it.
	listing, stopListing := context.WithCancel(ctx)
	defer stopListing()
	testers := listTesters(listing, o)
	pkgs, err := loadPackages(ctx, o, keep)
	if err != nil {
		return nil, err
	}
	slices.SortFunc(pkgs, func(a, b load.Package) int { return strings.Compare(a.ImportPath, b.ImportPath) })
	tmp, tests, err := workDirs()
	if err != nil {
		return nil, err
	}
	defer gotool.RemoveAll(tmp)   //nolint:errcheck // best-effort cleanup of a private temporary directory.
	defer gotool.RemoveAll(tests) //nolint:errcheck // best-effort cleanup of a private temporary directory.
	r := newRunner(o, tmp, len(pkgs))
	r.tests = tests
	r.testers = testers
	r.index(pkgs)
	if err := r.openCache(ctx); err != nil {
		return nil, err
	}
	r.ownWork(tmp, tests)
	sites := make([][]mutant.Site, len(pkgs))
	for i := range pkgs {
		sites[i] = r.shard(pkgs[i].Sites, pkgs[i].ImportPath)
	}
	stop := make(chan struct{})
	go r.stall.watch(stop, stallAfter/6, func(line string) { r.seq.direct(func(o Observer) { o.Note(line) }) })
	done, errs, finished := r.all(ctx, pkgs, sites)
	close(stop)
	results, failures := collect(ctx, pkgs, done, errs, finished)
	if ctx.Err() == nil {
		r.elsewhere(ctx, results)
	}
	keepEffectOfSurvivors(results)
	if ctx.Err() != nil {
		return results, ctx.Err()
	}
	r.noteRetries()
	return results, errors.Join(blameRemovedWork(tmp, failures)...)
}

// loadPackages loads the packages of o's patterns. No package has started
// yet, so the note on a stall cannot name this wait: a load that takes a
// minute says so on its own.
func loadPackages(ctx context.Context, o Options, keep load.Filter) ([]load.Package, error) {
	loaded := make(chan struct{})
	defer close(loaded)
	go func() {
		select {
		case <-loaded:
		case <-time.After(stallAfter):
			o.Observer.Note("loading the packages with go list has taken a minute and goes on")
		}
	}()
	return load.Packages(ctx, o.Dir, o.Patterns, o.Tags, keep)
}

// ownWork counts the two work directories as gomagi's own. With the
// temporary directory inside a package they are no part of that package.
func (r *runner) ownWork(dirs ...string) {
	for _, dir := range dirs {
		if dir = resolved(dir); dir != "" {
			r.own = append(r.own, dir)
		}
	}
}

// workDirs makes the two directories of a run in the temporary directory:
// one for the test binaries and other files gomagi makes, and one apart from
// it for the temporary directories of the test runs.
func workDirs() (tmp, tests string, err error) {
	tmp, err = os.MkdirTemp("", "gomagi-")
	if err != nil {
		return "", "", fmt.Errorf("create work directory: %w", err)
	}
	tests, err = os.MkdirTemp("", "gomagi-tests-")
	if err != nil {
		return "", "", errors.Join(fmt.Errorf("create work directory: %w", err), os.RemoveAll(tmp))
	}
	return tmp, tests, nil
}

// blameRemovedWork puts first in failures, when there are any and the work
// directory work is gone, that it was removed: a test that removes a
// directory far above its own, which a mutant can make it do, removes the
// test binaries, and the errors of the packages after it only name a missing
// file.
func blameRemovedWork(work string, failures []error) []error {
	if len(failures) == 0 {
		return failures
	}
	if _, err := os.Stat(work); !errors.Is(err, fs.ErrNotExist) {
		return failures
	}
	gone := fmt.Errorf("gomagi's work directory %s was removed during the run, so the errors below can come from that alone: a mutant may make a test remove files outside its temporary directory", work)
	return append([]error{gone}, failures...)
}

// index fills r.loaded with pkgs and r.byPath with those that have mutants.
func (r *runner) index(pkgs []load.Package) {
	r.byPath, r.loaded = map[string]*load.Package{}, map[string]*load.Package{}
	for i := range pkgs {
		r.loaded[pkgs[i].ImportPath] = &pkgs[i]
		if mutant.Count(pkgs[i].Sites) > 0 {
			r.byPath[pkgs[i].ImportPath] = &pkgs[i]
		}
	}
}

// noteRetries tells the observer how often runs went again, and why.
func (r *runner) noteRetries() {
	// A second chance that is never counted could hide a mutant that is
	// slow only some of the time.
	if n := r.blocked.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d runs hit the time limit while hardly waiting for a processor, so blocked rather than slowed by the machine, and did not run again", n))
	}
	if n := r.retried.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d runs hit the time limit and ran again with %d times as long; %d of them then finished", n, retryFactor, r.retriedInTime.Load()))
	}
	if n := r.waited.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d times the tests that failed with a mutant failed without one too, and the mutant ran again after a wait", n))
	}
	if n := r.unchanged.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d survivors never changed a value in a run of the whole suite without a mutant; the suite did not run again for them", n))
	}
	if n := r.endless.Load(); n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d runs stopped as endless loops ran again with a %d times higher run count; %d of them then finished", n, endlessRetryFactor, r.endlessFinished.Load()))
	}
}

// all runs the packages, several at once. Packages overlap: one builds and
// measures while another's mutants run, and none leaves the workers idle
// while it waits for its last mutant. The pool keeps the test processes of
// all of them within Options.Workers, and the one with the most mutants
// starts first. It reports each package's result and error and whether it
// finished before ctx ended.
func (r *runner) all(ctx context.Context, pkgs []load.Package, sites [][]mutant.Site) ([]Package, []error, []bool) {
	done := make([]Package, len(pkgs))
	errs := make([]error, len(pkgs))
	finished := make([]bool, len(pkgs))
	inFlight := make(chan struct{}, max(2, r.opts.Workers))
	var wg sync.WaitGroup
	for rank, i := range startOrder(sites) {
		select {
		case inFlight <- struct{}{}:
		case <-ctx.Done():
		}
		if ctx.Err() != nil {
			break
		}
		wg.Go(func() {
			defer func() { <-inFlight }()
			done[i], errs[i] = r.pkg(ctx, &pkgs[i], sites[i], i, rank)
			finished[i] = true
			// A failure is named when it happens: a run stopped later,
			// as CI stops one past its time limit, reports no result of
			// a package it stopped.
			if err := errs[i]; err != nil && ctx.Err() == nil {
				if _, disagree := errors.AsType[*mismatchError](err); !disagree {
					r.seq.call(rank, func(o Observer) { o.Note(pkgs[i].ImportPath + ": " + err.Error()) })
				}
			}
			r.seq.finish(rank)
		})
	}
	wg.Wait()
	return done, errs, finished
}

// collect returns, in the order of pkgs, the results to report and the
// failures. A package that cannot be mutated does not stop the others; its
// failure is reported with the results, and so is the result of one whose
// verified mutants disagree. When ctx ended, a package it stopped is left
// out.
func collect(ctx context.Context, pkgs []load.Package, done []Package, errs []error, finished []bool) ([]Package, []error) {
	results := make([]Package, 0, len(pkgs))
	var failures []error
	for i := range pkgs {
		if !finished[i] || ctx.Err() != nil && errs[i] != nil {
			continue
		}
		if err := errs[i]; err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", pkgs[i].ImportPath, err))
		}
		if _, disagree := errors.AsType[*mismatchError](errs[i]); errs[i] == nil || disagree {
			results = append(results, done[i])
		}
	}
	return results, failures
}

type runner struct {
	opts Options
	// tmp holds the test binaries and other files gomagi makes for the run.
	tmp string
	// tests holds the temporary directories of the test runs. It is apart
	// from tmp, so a test that removes a directory above its own, which a
	// mutant can make it do, cannot remove the binaries.
	tests string
	// moveDir is where Go files that mutants write go, by import path.
	moveDir string
	// self identifies the gomagi executable in cache keys.
	self string
	// own holds the cache directory and the go command's build cache with
	// their links resolved, which are no part of a package that holds one.
	own []string
	// pool bounds the test processes and builds of all packages together.
	pool *pool
	// gate is held shared by every test process and exclusively by a run
	// that must be the only one on the machine, such as one that includes a
	// test that fails beside other test processes.
	gate sync.RWMutex
	// colliding holds, by import path, what is known of the tests of each
	// package that fail beside other test processes, for the runs of
	// those tests with the mutants of another package.
	colliding   map[string]*collidingTests
	collidingMu sync.Mutex
	// seq passes the observer calls on in the order of the packages, one
	// call at a time.
	seq *sequence
	// retried counts the runs that hit the clock and ran again with a
	// longer limit, retriedInTime those that then ended in time; endless and
	// endlessFinished count the same for runs the run count stopped.
	retried, retriedInTime   atomic.Int64
	endless, endlessFinished atomic.Int64
	// blocked counts the runs that hit the clock while their processes
	// hardly waited for a processor, which did not run again.
	blocked atomic.Int64
	// slowedByLoad reports whether a run that hit the clock may have been
	// slowed by a busy machine; wasBlocked but in tests.
	slowedByLoad func(gotool.Result, time.Duration) bool
	// pauses are the waits before a mutant runs again because the tests that
	// failed with it fail without it too; environmentPauses but in tests.
	pauses []time.Duration
	// waited counts the waits of r.pauses.
	waited atomic.Int64
	// unchanged counts the survivors whose whole-suite run was left out
	// because the recorder saw their operators never give another value.
	unchanged atomic.Int64
	// stall names what is running when no mutant finishes for a while.
	stall *stall
	// testers is go list's answer on the test binaries of the patterns.
	testers *testerList
	// byPath finds a package with mutants by its import path, loaded every
	// package of the run.
	byPath, loaded map[string]*load.Package
	// reach holds, by the import path of a package with tests, what its
	// tests reached of the other packages they link, under reachMu.
	reachMu sync.Mutex
	reach   map[string]*testerReach
	// testerWarnings holds, under reachMu and by import path, the warnings
	// of the packages measured only for the tests of others.
	testerWarnings map[string][]string
	// elsewhereTimedOut counts the runs of survivors with the tests of
	// another package that hit the time limit.
	elsewhereTimedOut atomic.Int64
	// keys holds, by import path, the cache key of each package's result,
	// under keysMu.
	keysMu sync.Mutex
	keys   map[string]resultKey
}

// resultKey is the cache key of a package's result, whether this run read
// the result back, every input its tests read being as it was, and the
// digest of those inputs in the result stored under the key.
type resultKey struct {
	key    string
	reused bool
	inputs string
}

// newRunner returns the runner of a run over the given number of packages,
// working in tmp.
func newRunner(o Options, tmp string, packages int) *runner {
	if o.Observer == nil {
		o.Observer = discard{}
	}
	return &runner{opts: o, tmp: tmp, pool: newPool(max(o.Workers, 1)), seq: newSequence(o.Observer, packages), moveDir: moveDir(o.MoveDir), pauses: environmentPauses, slowedByLoad: slowedByLoad, stall: newStall(time.Now())}
}

// moveDir returns dir, or when it is empty a directory for this run in the
// user's cache directory, or in the temporary directory without one. It is
// created only when a file is moved there.
func moveDir(dir string) string {
	if dir != "" {
		return dir
	}
	base, err := os.UserCacheDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "gomagi", "moved", time.Now().Format("20060102-150405")+"-"+strconv.Itoa(os.Getpid()))
}

// note sends one line about u's package to the observer.
func (r *runner) note(u *unit, format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	r.seq.call(u.rank, func(o Observer) { o.Note(line) })
}

// warn sends the warnings of u's package to the observer at once: a
// package that waits for those ahead of it in order would warn only when
// they end.
func (r *runner) warn(u *unit, warnings []string) {
	for _, w := range warnings {
		r.seq.direct(func(o Observer) { o.Warned(u.pkg.ImportPath, w) })
	}
}

// started tells the observer that a package's mutants start to run.
func (r *runner) started(u *unit, st Start) {
	r.seq.call(u.rank, func(o Observer) { o.Started(st) })
}

// finished sends a mutant that ran to the observer.
func (r *runner) finished(u *unit, m Mutant) {
	r.stall.finished(time.Now())
	r.seq.call(u.rank, func(o Observer) { o.Finished(u.pkg.ImportPath, m) })
}

// startOrder returns the indexes of the packages in the order they start:
// the most mutants first, as the package that takes longest decides when
// the run ends.
func startOrder(sites [][]mutant.Site) []int {
	order := make([]int, len(sites))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return mutant.Count(sites[b]) - mutant.Count(sites[a]) })
	return order
}

// hold waits until a run may start and returns the function that ends it.
// An exclusive run waits for every other run of every package and keeps
// them waiting.
func (r *runner) hold(exclusive bool) func() {
	if exclusive {
		r.gate.Lock()
		return r.gate.Unlock
	}
	r.gate.RLock()
	return r.gate.RUnlock
}

// unit is everything known about one package while it is being mutated.
type unit struct {
	// index is the package's place in the results, rank its place in the
	// order the packages start; a lower rank gets the next free worker.
	index, rank int
	pool        *pool
	// stall is the runner's, to name what u runs when nothing finishes.
	stall *stall
	// builds and starts count the test binaries compiled and the test
	// processes started for the package: the work of a run, which unlike
	// its time does not depend on the machine.
	builds, starts atomic.Int64
	pkg            *load.Package
	sites          []mutant.Site
	// linked names the other packages with mutants that the tests link,
	// which the coverage build instruments too.
	linked []string
	lines  map[string][]int
	// heads holds, by source file and behind headsMu, what blockDigest
	// reads of each function that no coverage block holds.
	heads   map[string][]funcHead
	headsMu sync.Mutex
	// original maps each rewritten copy back to the source path it replaces,
	// because the compiler names the copy in its errors.
	original map[string]string
	// guard, once the mutants run, undoes what they write into the package
	// directory.
	guard    *guard
	work     string
	bin      string
	coverBin string
	// recorder is the binary built with schemata.WithRecorder, empty when
	// none is built. recorded reports that its run of the whole suite
	// without a mutant passed, and changed holds the IDs of the mutants it
	// noted; otherwise every survivor runs the whole suite.
	recorder string
	recorded bool
	changed  map[int]bool
	// recordOnce starts the recorder for the first survivor that reaches
	// the whole suite, and recordErr keeps what stopped it.
	recordOnce sync.Once
	recordErr  error
	tests      []string
	duration   []time.Duration
	// took is how long each test took alone as it reported, which orders
	// the covering tests by speed; duration adds the start of its process.
	took     []time.Duration
	excluded []bool
	// skippedAlone reports that a test skipped something when it ran alone
	// for its coverage.
	skippedAlone bool
	// started reports that a test started a process holding the package,
	// whose coverage the profiles may miss. wholeSuite, set once the tests
	// are measured, says whether a survivor of the covering tests runs the
	// whole suite: when such a process ran, when some test runs only in the
	// whole suite, or when the options ask for it.
	started    bool
	wholeSuite bool
	// starter marks the tests that start such a process when they run
	// alone, and starters lists them: a survivor of the covering tests runs
	// them in place of the whole suite.
	starter  []bool
	starters []int
	covering [][]int
	// logInputs has every test process log what it reads, when the cache
	// is on. inputs gathers what all of them read; inputsLost is set when
	// a log could not be read, and then the result is not stored.
	logInputs  bool
	inputsMu   sync.Mutex
	inputs     testInputs
	inputsLost bool
	// digests holds, by index in tests and with CacheMutants, a hash of the
	// code each test ran alone; mutantCommon and mutantKeys are what all
	// the mutants and each of them, by ID, depend on.
	digests       []string
	mutantCommon  string
	decls         map[string]string
	mutantKeys    map[int]string
	mutantSites   map[int]int
	reusedEntries map[int]mutantEntry
	// leftOut holds, by key, the stored outcomes of the mutants a run of
	// one shard or of the lines of a diff does not run.
	leftOut map[string]mutantEntry
	// aloneKills marks, by mutant ID and under aloneMu, the kills that
	// stood by the failing tests run alone.
	aloneMu    sync.Mutex
	aloneKills map[int]bool
	// again lists the mutants a run of which ended without its log; they
	// run again when the result is next read from the cache. reuse holds,
	// by ID, the outcomes read from the cache that need no run.
	again []int
	reuse map[int]Mutant
	// reach marks the sites no test reaches alone that the whole suite
	// reaches, such as code only a test that fails alone runs: their
	// mutants go straight to the whole suite.
	reach []bool
	// runs is how many times each site ran across the whole suite without
	// a mutant; it sets how often a mutant may run before it is an endless
	// loop.
	runs []int64
	// loops is how many iterations the loops of each site's function ran
	// across the whole suite without a mutant, as runs is for the site.
	loops []int64
	// testRuns holds, for each site, how many times each test that ran it
	// alone ran it, so a run of some tests stops an endless loop after as
	// many times the count of those tests.
	testRuns [][]testRun
	full     time.Duration
	// fullCPU and cpu are the processor time the suite and each test used
	// without a mutant, beside full and duration; 0 where it is not known.
	fullCPU time.Duration
	cpu     []time.Duration
	// collides marks, by index in tests, the tests that fail beside other
	// test processes of the package and pass alone. A run that includes one
	// holds gate exclusively; every other run shares it.
	collides []bool
	// flaky lists the tests that failed and then passed, without a mutant
	// or with the same one, under flakyMu: mutants add to it as they run.
	flakyMu sync.Mutex
	flaky   []string
	// broken lists the top-level tests that failed without a mutant after
	// every pause, as a test of elapsed time does on a busy machine. They
	// no longer run, and the other tests decide the mutants.
	broken []string
	// costs is what the mutants' runs took, for the hints.
	costs costs
	// narrowed reports that the run mutates only the lines a filter keeps,
	// as with --diff.
	narrowed bool
	// apart lists the colliding tests when the other tests of the package
	// do not collide and each colliding test passes alone. Mutants run
	// without them side by side, and settle runs them afterwards.
	apart []int
	// together records, by the joined names of a selection of tests,
	// whether they pass in one process without a mutant.
	togetherMu sync.Mutex
	together   map[string]bool
	// killers holds, by the file and line of a site, the test that last
	// killed one of its mutants.
	killersMu sync.Mutex
	killers   map[string]int
	// serving reports that the shared binary can keep running and serve
	// runs, which residents holds.
	serving   bool
	residents residents
	// serveBroken records that the package does not compile with the
	// serving test file.
	serveBroken bool
	// serveMain names the test file whose TestMain was rewritten to serve.
	serveMain string
}

func (r *runner) pkg(ctx context.Context, p *load.Package, sites []mutant.Site, index, rank int) (Package, error) {
	res := Package{ImportPath: p.ImportPath, Module: p.ModulePath, Dir: p.Dir}
	u := &unit{index: index, rank: rank, pool: r.pool, stall: r.stall, pkg: p, sites: sites, lines: lineStarts(p.Sources), original: map[string]string{}, logInputs: r.opts.CacheDir != "", narrowed: r.opts.Include != nil}
	if mutant.Count(u.sites) == 0 {
		r.started(u, Start{ImportPath: p.ImportPath, Module: p.ModulePath})
		return res, nil
	}
	keyed := u.track("computing the cache key")
	key, cached, ok := r.fromCache(ctx, u)
	keyed()
	r.keepKey(p.ImportPath, key, ok, cached.InputsHash)
	if ok && len(cached.Again) == 0 {
		r.restoreReach(ctx, u, cached.Reach)
		cached.Result.Warnings = advised(cached.Result.Warnings, u.narrowed)
		r.replay(u, cached.Result)
		return cached.Result, nil
	}
	if ok {
		// The mutants whose test log was lost run again; the others keep
		// their outcome, and what their runs read stays in the inputs.
		u.reuse = map[int]Mutant{}
		for _, m := range cached.Result.Mutants {
			if !slices.Contains(cached.Again, m.ID) {
				u.reuse[m.ID] = m
			}
		}
		u.inputs = cached.Inputs
	}
	// The binaries and profiles of a package go once it is done, so a run
	// holds those of the packages under way and not of every one so far.
	defer func() {
		if u.work != "" {
			_ = gotool.RemoveAll(u.work) //nolint:errcheck // the work directory is removed at the end anyway.
		}
	}()
	res, err := r.run(ctx, p, u, res, index)
	// The serving processes end before the result is stored: what their
	// tests read is in their logs.
	if err := u.residents.close(); err != nil {
		r.note(u, "%s: a test binary that served runs: %v", p.ImportPath, err)
	}
	switch {
	case key == "" || err != nil:
	case u.inputsLost:
		r.note(u, "%s: not stored in the cache: a test process without a mutant ended without logging what its tests read", p.ImportPath)
	default:
		slices.Sort(u.again)
		inputs, err := r.storeCached(key, p.ModuleDir, res, u.inputs, slices.Compact(u.again), r.cacheReach(u))
		if err != nil {
			r.note(u, "%s: could not store the result in the cache: %v", p.ImportPath, err)
			break
		}
		r.keepKey(p.ImportPath, key, ok, inputs)
		if err := r.storeMutants(u, res); err != nil {
			r.note(u, "%s: could not store the mutants in the cache: %v", p.ImportPath, err)
		}
	}
	return res, err
}

// fromCache returns the key of p's result when the cache is on, and the
// result itself when it is stored.
func (r *runner) fromCache(ctx context.Context, u *unit) (string, cacheEntry, bool) {
	if r.opts.CacheDir == "" {
		return "", cacheEntry{}, false
	}
	p := u.pkg
	key, err := r.cacheKey(ctx, p, u.sites)
	if err != nil {
		r.note(u, "%s: running without the cache: %v", p.ImportPath, err)
		return "", cacheEntry{}, false
	}
	cached, ok := r.loadCached(key, p.ModuleDir)
	switch {
	case !ok:
	case len(cached.Again) == 0:
		r.note(u, "%s: %d mutants from the cache", p.ImportPath, len(cached.Result.Mutants))
	default:
		r.note(u, "%s: %d mutants from the cache, %d run again", p.ImportPath, len(cached.Result.Mutants)-len(cached.Again), len(cached.Again))
	}
	return key, cached, ok
}

// replay sends a result read from the cache to the observer as if it had
// just run.
func (r *runner) replay(u *unit, res Package) {
	r.started(u, Start{ImportPath: res.ImportPath, Module: res.Module, Mutants: len(res.Mutants), Tests: res.Tests, Build: res.Build, Coverage: res.Coverage})
	for _, m := range res.Mutants {
		r.finished(u, m)
	}
}

// run builds, measures and mutates one package.
func (r *runner) run(ctx context.Context, p *load.Package, u *unit, res Package, index int) (Package, error) {
	u.work = filepath.Join(r.tmp, "p"+strconv.Itoa(index))
	if err := os.MkdirAll(u.work, 0o750); err != nil {
		return res, fmt.Errorf("create work directory: %w", err)
	}
	start := time.Now()
	// The rewriting keeps every line in place, so the unmodified package
	// built with coverage tells which lines each test runs. It builds while
	// the rewritten package compiles.
	coverErr, err := r.buildCover(ctx, u)
	if err != nil {
		return res, err
	}
	sharedErr := r.buildShared(ctx, u)
	if err := <-coverErr; err != nil {
		// The package does not build even without mutants; the rewritten
		// build failing too says nothing more.
		return res, fmt.Errorf("the tests do not build before any mutation: %w", err)
	}
	if sharedErr != nil {
		return res, sharedErr
	}
	if _, err := os.Stat(u.coverBin); errors.Is(err, fs.ErrNotExist) {
		// go test -c writes no binary for a package without test files.
		uncovered := 0
		for i := range u.sites {
			for _, m := range u.sites[i].Mutants {
				status := NotViable
				if !m.NotViable {
					status = NotCovered
					uncovered++
				}
				res.Mutants = append(res.Mutants, newResult(&u.sites[i], m, status))
			}
		}
		r.note(u, "%s: no test files; %d mutants not covered", p.ImportPath, uncovered)
		return res, nil
	}
	res.Build = time.Since(start)

	// What the tests write into the package directory, with a mutant or
	// without one, goes when the package is done, so the next run finds the
	// directory it hashed for the cache key.
	g, err := r.guardDir(u.work, p.Dir, p.ImportPath)
	if err != nil {
		return res, err
	}
	res, err = r.measureAndMutate(ctx, u, g, res)
	undone, undoErr := g.undo()
	r.reportUndone(u, g, undone)
	return res, errors.Join(err, undoErr)
}

// measureAndMutate runs the tests of u without a mutant, then its mutants.
// The builds of the mutants move the Go files written into the package
// directory, so g guards them from the first mutant on.
func (r *runner) measureAndMutate(ctx context.Context, u *unit, g *guard, res Package) (Package, error) {
	p := u.pkg
	start := time.Now()
	if err := r.measureUnswitched(ctx, u); err != nil {
		return res, err
	}
	res.Coverage = time.Since(start)
	r.finishReach(u)
	r.decideSuite(u)
	if err := r.decideServe(ctx, u); err != nil {
		return res, err
	}
	res.Tests = len(u.tests)
	res.TestNames = u.tests
	rebuilt := 0
	for i := range u.sites {
		if u.sites[i].Fallback {
			rebuilt += len(u.sites[i].Mutants)
		}
	}
	res.Warnings = u.slowWarnings(r.reachedElsewhere(u))
	r.warn(u, res.Warnings)
	r.started(u, Start{
		ImportPath: p.ImportPath, Module: p.ModulePath, Mutants: mutant.Count(u.sites), Rebuilt: rebuilt,
		Tests: len(u.tests), Build: res.Build, Coverage: res.Coverage,
	})

	start = time.Now()
	u.guard = g
	mutants, err := r.mutate(ctx, u)
	res.Mutants = mutants
	res.Hints = u.hints(mutants)
	res.Mutation = time.Since(start)
	res.Builds, res.Runs = int(u.builds.Load()), int(u.starts.Load())
	return res, err
}

// guardDir records the files of dir, the directory of the package
// importPath, with their backups under work, so what test runs write there
// can be undone.
func (r *runner) guardDir(work, dir, importPath string) (*guard, error) {
	backup := filepath.Join(work, "backup")
	if err := os.MkdirAll(backup, 0o750); err != nil {
		return nil, fmt.Errorf("create backup directory: %w", err)
	}
	return snapshot(dir, backup, filepath.Join(r.moveDir, filepath.FromSlash(importPath)), r.own)
}

// reportUndone notes what the tests of a package wrote into its directory,
// which g guarded, and what gomagi did about it.
func (r *runner) reportUndone(u *unit, g *guard, d undone) {
	if n := len(d.Removed) + len(d.Restored); n > 0 {
		r.note(u, "%s: the tests wrote into the package directory; removed %s, restored %s",
			u.pkg.ImportPath, listOrNone(d.Removed), listOrNone(d.Restored))
	}
	if len(d.Kept) > 0 {
		r.note(u, "%s: the mutants changed %s; gomagi left them as they are", u.pkg.ImportPath, strings.Join(d.Kept, ", "))
	}
	if len(d.Moved) > 0 {
		r.note(u, "%s: the mutants wrote Go files into the package directory; moved %s to %s",
			u.pkg.ImportPath, listOrNone(d.Moved), g.moveTo)
	}
}

// listOrNone joins paths, naming at most three of them.
func listOrNone(paths []string) string {
	switch {
	case len(paths) == 0:
		return "nothing"
	case len(paths) > 3:
		return strings.Join(paths[:3], ", ") + fmt.Sprintf(" and %d more", len(paths)-3)
	}
	return strings.Join(paths, ", ")
}

// shard keeps the mutants of sites, those of the package at path, that fall
// in Options.Shard. Each package counts its own mutants, from a start its
// import path gives, so that a mutant added to one package moves none of
// another between the shards, and their cached results stay.
func (r *runner) shard(sites []mutant.Site, path string) []mutant.Site {
	if r.opts.Shard.Count == 0 {
		return sites
	}
	// Half the checksum fits an int of any size.
	seen := int(crc32.ChecksumIEEE([]byte(path))>>1) % r.opts.Shard.Count
	var out []mutant.Site
	for _, s := range sites {
		var kept []mutant.Mutant
		for _, m := range s.Mutants {
			if seen%r.opts.Shard.Count == r.opts.Shard.Index-1 {
				kept = append(kept, m)
			}
			seen++
		}
		if len(kept) > 0 {
			s.Mutants = kept
			out = append(out, s)
		}
	}
	return out
}

// buildShared compiles the test binary that holds every switchable mutant,
// moving sites to the one-at-a-time path while the compiler rejects them.
func (r *runner) buildShared(ctx context.Context, u *unit) error {
	u.bin = gotool.TestBinary(u.work, u.pkg.ImportPath)
	overlayFile := filepath.Join(u.work, overlayName)
	for range maxRewriteAttempts {
		overlay, err := writeRewrite(u)
		if err != nil {
			return err
		}
		opts := gotool.BuildOptions{ModuleDir: u.pkg.ModuleDir, ImportPath: u.pkg.ImportPath, Output: u.bin, Tags: r.opts.Tags}
		if err := r.addServe(u, overlay); err != nil {
			return err
		}
		if len(overlay) > 0 {
			if err := gotool.WriteOverlay(overlayFile, overlay); err != nil {
				return err
			}
			opts.OverlayFile = overlayFile
		} else if err := os.Remove(overlayFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
			// An earlier attempt's overlay would reach the tests' go commands.
			return err
		}
		err = u.build(ctx, opts)
		if err == nil {
			r.startServing(u)
			return nil
		}
		be, ok := errors.AsType[*gotool.BuildError](err)
		if ok && dropServe(u, be.Errors) {
			r.note(u, "%s: the test binary cannot serve runs; a process runs each", u.pkg.ImportPath)
			continue
		}
		if !ok || markFallback(u, be.Errors) == 0 {
			return err
		}
		r.noteFallback(u, be.Errors)
	}
	return errors.New("the rewritten package still does not compile after moving the failing sites")
}

// buildCover starts the coverage build of u and returns where its error
// arrives. It has a directory of its own, since it takes the same file name
// as the shared binary, the one go test gives it.
func (r *runner) buildCover(ctx context.Context, u *unit) (<-chan error, error) {
	dir := filepath.Join(u.work, "cover")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create coverage build directory: %w", err)
	}
	u.coverBin = gotool.TestBinary(dir, u.pkg.ImportPath)
	o := gotool.BuildOptions{ModuleDir: u.pkg.ModuleDir, ImportPath: u.pkg.ImportPath, Output: u.coverBin, Tags: r.opts.Tags, Cover: true}
	done := make(chan error, 1)
	go func() {
		// The packages the tests link are instrumented too, so the same
		// runs tell which of these tests reach the sites of each.
		listed := u.track("waiting for go list on the test binaries")
		u.linked = r.linkedTo(ctx, u.pkg)
		listed()
		if len(u.linked) > 0 {
			o.CoverPkg = strings.Join(append([]string{u.pkg.ImportPath}, u.linked...), ",")
			r.reachMu.Lock()
			r.reachOf(u.pkg.ImportPath)
			r.reachMu.Unlock()
		}
		done <- u.build(ctx, o)
	}()
	return done, nil
}

// decideSuite sets whether a survivor of u's covering tests runs the whole
// suite, once the tests are measured.
func (r *runner) decideSuite(u *unit) {
	u.wholeSuite = !r.opts.SkipSuite && (r.opts.WholeSuite || u.started || u.skippedAlone || slices.Contains(u.excluded, true))
	if u.started && u.wholeSuite && !r.opts.WholeSuite {
		r.note(u, "%s: the suite starts a process that runs the package and no test does alone; every survivor runs the whole suite", u.pkg.ImportPath)
	}
}

func writeRewrite(u *unit) (gotool.Overlay, error) {
	return writeSources(u, filepath.Join(u.work, "src"), schemata.WithRuntime, u.original)
}

// writeSources writes the rewritten sources of u into dir, with what splice
// adds to the first of them, and returns the overlay that hands them to the
// compiler. original, when not nil, gains the path each one replaces.
func writeSources(u *unit, dir string, splice func([]byte) ([]byte, error), original map[string]string) (gotool.Overlay, error) {
	files := schemata.Rewrite(u.pkg.Sources, u.sites)
	overlay := gotool.Overlay{}
	if len(files) == 0 {
		return overlay, nil
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return nil, fmt.Errorf("create source directory: %w", err)
	}
	// The helpers are generic; a module that declares an older go version
	// gets its rewritten files raised to one that compiles them.
	raise := func(_ string, content []byte) ([]byte, error) { return content, nil }
	if schemata.NeedsRaise(u.pkg.GoVersion) {
		raise = schemata.Raise
	}
	// The helpers go into the file Go initializes first, rewritten or not,
	// when every build of the package holds it, so the switch is set before
	// the package's variables reach a mutant; otherwise into the first
	// rewritten file. Either way the overlay only replaces files the package
	// has.
	host := schemata.Host(u.pkg.Sources)
	if host == "" {
		host = slices.Min(slices.Collect(maps.Keys(files)))
	}
	if _, ok := files[host]; !ok {
		files[host] = u.pkg.Sources[host]
	}
	withHelpers, err := splice(files[host])
	if err != nil {
		return nil, fmt.Errorf("add the helpers to %s: %w", host, err)
	}
	files[host] = withHelpers
	for path, content := range files {
		dst := filepath.Join(dir, filepath.Base(path))
		raised, err := raise(path, content)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, raised, 0o600); err != nil {
			return nil, fmt.Errorf("write rewritten source: %w", err)
		}
		overlay[path] = dst
		if original != nil {
			original[dst] = path
		}
	}
	return overlay, nil
}

// unchangedSurvivor reports whether the whole suite can be left out for
// the survivor j of u's shared binary. The first survivor of a package
// builds and runs the recorder, and the others wait for it, so a package
// whose mutants all die pays nothing for it.
func (r *runner) unchangedSurvivor(ctx context.Context, u *unit, j job) (bool, error) {
	u.recordOnce.Do(func() {
		if u.recordErr = r.buildRecorder(ctx, u); u.recordErr == nil {
			u.recordErr = r.record(ctx, u)
		}
	})
	return u.unchanged(j.m.ID), u.recordErr
}

// keepEffectOfSurvivors clears the Effect of every mutant that did not
// live: the recorder may have seen one that the whole suite, or the tests
// of another package, later killed.
func keepEffectOfSurvivors(pkgs []Package) {
	for i := range pkgs {
		for j := range pkgs[i].Mutants {
			if pkgs[i].Mutants[j].Status != Lived {
				pkgs[i].Mutants[j].Effect = EffectUnknown
			}
		}
	}
}

// criticalFiles returns the test of whether a file, by absolute path, is
// in a package o.Critical names: whether its directory is the directory
// of one of them. The directories are compared as files, not as names, so
// a name in another case, on a file system that ignores case, or one
// through a symbolic link still matches. The answer for each directory is
// kept, as Find asks once per file.
func criticalFiles(ctx context.Context, o Options) (func(file string) bool, error) {
	dirs, err := gotool.PackageDirs(ctx, o.Dir, o.Critical, o.Tags)
	if err != nil {
		return nil, fmt.Errorf("--critical: %w", err)
	}
	var critical []os.FileInfo
	for _, d := range dirs {
		info, err := os.Stat(d)
		if err != nil {
			return nil, fmt.Errorf("--critical: %w", err)
		}
		critical = append(critical, info)
	}
	var mu sync.Mutex
	seen := map[string]bool{}
	return func(file string) bool {
		dir := filepath.Dir(file)
		mu.Lock()
		defer mu.Unlock()
		hit, ok := seen[dir]
		if !ok {
			if info, err := os.Stat(dir); err == nil {
				hit = slices.ContainsFunc(critical, func(c os.FileInfo) bool { return os.SameFile(c, info) })
			}
			seen[dir] = hit
		}
		return hit
	}, nil
}

// explain sets the Effect of each survivor of u's shared binary that the
// whole suite did not run for, from one run of the recorder without a
// mutant, so a report can tell a survivor whose operator that run never
// made give another value from one it reached. It costs a build and a run
// of the suite, a third or more of a small package's time, so it runs only
// where --critical asked for a survivor's reason: in a package with a
// critical mutant that lived, run now or taken from the cache. A survivor taken
// from the cache gets its Effect from the same run, as the recorder runs
// the package's tests as they are now.
// --covering-only skips it, as it skips the suite; a recorder that fails
// leaves the survivors unexplained, as the outcomes stand without it.
func (r *runner) explain(ctx context.Context, u *unit, jobs []job, out, earlier []Mutant) {
	if !r.wantsReasons(out, earlier) {
		return
	}
	all := explainable(u, jobs, out, earlier)
	for _, s := range all {
		if s.m.Status != Lived || s.m.Effect != EffectUnknown || s.m.Rebuilt || u.sites[s.j.site].Fallback {
			continue
		}
		if _, skip := r.withoutApart(u, s.j); len(skip) > 0 {
			continue
		}
		unchanged, err := r.unchangedSurvivor(ctx, u, s.j)
		if err != nil && ctx.Err() == nil {
			r.note(u, "%s: the recorder failed, so the report does not say why its survivors lived: %v", u.pkg.ImportPath, err)
		}
		if err != nil || !u.recorded {
			return
		}
		s.m.Effect = reachedEffect(s.m.Kind)
		if unchanged {
			s.m.Effect = EffectNone
		}
	}
}

// survivor is a result explain may give a reason, with the job that made
// or would have made it.
type survivor struct {
	m *Mutant
	j job
}

// explainable pairs each result of out with its job, and each of earlier
// that has a mutant of u with the job that mutant would have run as.
func explainable(u *unit, jobs []job, out, earlier []Mutant) []survivor {
	all := make([]survivor, 0, len(out)+len(earlier))
	for i := range out {
		all = append(all, survivor{&out[i], jobs[i]})
	}
	bySite := map[int]job{}
	for s := range u.sites {
		for _, m := range u.sites[s].Mutants {
			bySite[m.ID] = job{site: s, m: m}
		}
	}
	for k := range earlier {
		if j, ok := bySite[earlier[k].ID]; ok {
			all = append(all, survivor{&earlier[k], j})
		}
	}
	return all
}

// wantsReasons reports whether explain runs the recorder for a package
// whose results are out, from this run, and earlier, from the cache or
// with no run.
func (r *runner) wantsReasons(out, earlier []Mutant) bool {
	criticalLived := func(m Mutant) bool { return m.Critical && m.Status == Lived }
	return len(r.opts.Critical) > 0 && !r.opts.SkipSuite && (slices.ContainsFunc(out, criticalLived) || slices.ContainsFunc(earlier, criticalLived))
}

// buildRecorder compiles the switched sources of u with the recorder in
// place of the helpers. A recorder that does not compile leaves u without
// one: it only saves runs.
func (r *runner) buildRecorder(ctx context.Context, u *unit) error {
	ids := 0
	for i := range u.sites {
		for _, m := range u.sites[i].Mutants {
			ids = max(ids, m.ID)
		}
	}
	dir := filepath.Join(u.work, "recorder")
	overlay, err := writeSources(u, filepath.Join(dir, "src"), func(src []byte) ([]byte, error) { return schemata.WithRecorder(src, ids) }, nil)
	if err != nil || len(overlay) == 0 {
		return err
	}
	overlayFile := filepath.Join(dir, overlayName)
	if err := gotool.WriteOverlay(overlayFile, overlay); err != nil {
		return err
	}
	bin := gotool.TestBinary(dir, u.pkg.ImportPath)
	err = u.build(ctx, gotool.BuildOptions{ModuleDir: u.pkg.ModuleDir, ImportPath: u.pkg.ImportPath, Output: bin, OverlayFile: overlayFile, Tags: r.opts.Tags})
	if _, failed := errors.AsType[*gotool.BuildError](err); failed {
		// Only where the whole suite checks survivors does the recorder
		// save runs; elsewhere --critical wanted it only for their reasons.
		cost := "the report does not say why its survivors lived"
		if u.wholeSuite || len(u.starters) > 0 {
			cost = "every survivor runs the whole suite"
		}
		r.note(u, "%s: the recorder does not compile; %s", u.pkg.ImportPath, cost)
		return nil
	}
	if err != nil {
		return err
	}
	u.recorder = bin
	return nil
}

// record runs the whole suite once with the recorder and no mutant, and
// keeps which mutants it noted. A run that does not pass keeps nothing.
// The tests that build the package with the go command get the recorder's
// sources and note what their builds run too. With colliding tests set
// apart, every survivor's suite leaves them out, which the recorder's run
// does not, so it does not run; with colliding tests in it, it runs alone,
// as the suite of a survivor does.
func (r *runner) record(ctx context.Context, u *unit) error {
	if u.recorder == "" || len(u.apart) > 0 {
		return nil
	}
	file := filepath.Join(u.work, "record")
	release := r.hold(u.exclusive(nil))
	res, err := u.execute(ctx, gotool.Run{
		Bin: u.recorder, Dir: u.pkg.Dir, Env: append(overlayEnv(u.recorder), schemata.EnvRecord+"="+file), Args: gotool.Selection{}.Args(),
		Timeout: u.limit(u.recorder, u.full), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
	}, r.parts(u, nil), 0)
	release()
	if err != nil {
		return err
	}
	if !res.Passed {
		r.note(u, "%s: the suite did not pass with the recorder; every survivor runs the whole suite", u.pkg.ImportPath)
		return nil
	}
	b, err := os.ReadFile(file) // #nosec G304 -- the file is inside gomagi's work directory.
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("read the record: %w", err)
	}
	changed := map[int]bool{}
	for line := range strings.Lines(string(b)) {
		id, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil || id <= 0 {
			return fmt.Errorf("read the record: %q is no mutant ID", line)
		}
		changed[id] = true
	}
	u.recorded, u.changed = true, changed
	return nil
}

// unchanged reports whether the recorder ran and never noted mutant id.
func (u *unit) unchanged(id int) bool {
	return u.recorded && !u.changed[id]
}

// noteFallback names each line of the rewritten sources the compiler
// rejected. The mutant finder leaves out what is known not to compile, so
// such a line points at a rewriting gomagi gets wrong.
func (r *runner) noteFallback(u *unit, errs []gotool.CompileError) {
	for _, e := range errs {
		file := e.File
		if orig, ok := u.original[file]; ok {
			file = orig
		}
		r.note(u, "%s: the rewritten %s:%d does not compile (%s); the sites around it compile one mutant at a time",
			u.pkg.ImportPath, filepath.Base(file), e.Line, e.Text)
	}
}

// markFallback moves every switchable site on a line a compiler error names
// to the one-at-a-time path and returns how many it moved.
func markFallback(u *unit, errs []gotool.CompileError) int {
	moved := 0
	for _, e := range errs {
		if orig, ok := u.original[e.File]; ok {
			e.File = orig
		}
		n := moveSites(u, e, func(s *mutant.Site) (int, int) { return s.Start, s.End })
		if n == 0 {
			// No site spans the error, such as a missing return at the
			// closing brace of a function whose loop a switch made breakable:
			// every site of that function compiles on its own instead.
			n = moveSites(u, e, func(s *mutant.Site) (int, int) { return s.Func[0], s.Func[1] })
		}
		moved += n
	}
	return moved
}

// moveSites marks for a separate build every switched site of e's file whose
// span, by byte offsets, covers e's line, and returns how many it marked.
func moveSites(u *unit, e gotool.CompileError, span func(*mutant.Site) (int, int)) int {
	moved := 0
	for i := range u.sites {
		s := &u.sites[i]
		if s.Fallback || s.File != e.File {
			continue
		}
		start, end := span(s)
		if start == end {
			continue
		}
		if lineAt(u.lines[s.File], start) <= e.Line && e.Line <= lineAt(u.lines[s.File], end) {
			s.Fallback = true
			moved++
		}
	}
	return moved
}

// measure runs the rewritten suite once with no mutant active, which both
// proves the rewriting kept behavior and gives the suite's length, then runs
// each top-level test alone in the coverage build to learn the lines it
// executes and how long it takes.
func (r *runner) measure(ctx context.Context, u *unit) error {
	tests, err := r.listTests(ctx, u)
	if err != nil {
		return err
	}
	covdata, err := u.startMeasure(tests)
	if err != nil {
		return err
	}
	var mu sync.Mutex
	// The suite runs without a mutant while the tests are measured one by
	// one: neither needs the other, and a failing suite stops both.
	measuring, stop := context.WithCancel(ctx)
	defer stop()
	base := make(chan error, 1)
	var copied collision
	go func() {
		full, err := r.baseline(measuring, u, &mu, &copied)
		if err != nil {
			stop()
		}
		u.full, u.fullCPU = full.Elapsed, full.CPU
		base <- err
	}()
	again, err := r.coverEach(measuring, u, covdata, &mu)
	if baseErr := <-base; baseErr != nil {
		return baseErr
	}
	if err != nil {
		return err
	}
	if err := r.collide(ctx, u, copied); err != nil {
		return err
	}
	if err := r.coverAlone(ctx, u, again, covdata, &mu); err != nil {
		return err
	}
	if err := r.reachBySuite(ctx, u, covdata); err != nil {
		return err
	}
	u.apart = u.setApart()
	if err := r.checkApart(ctx, u); err != nil {
		return err
	}
	// The suite passed without the tests set apart, or none are.
	r.noteColliding(u.pkg.ImportPath, u.collidingTests(), len(u.apart) > 0)
	if err := r.findStarters(ctx, u); err != nil {
		return err
	}
	if err := r.coverStarted(ctx, u, covdata, &mu); err != nil {
		return err
	}
	u.setStarters()
	u.orderCovering()
	return nil
}

// orderCovering puts the covering tests of each site of u fastest first, by
// the time each test reported, and by the time of its process where two
// reported the same and one process took a tenth of a second longer than
// the next faster one. A smaller difference is that of two starts of a
// process, which changes from run to run, and tests that close keep the
// order the test binary lists them in, so that the same test meets a
// mutant first in every run.
func (u *unit) orderCovering() {
	rank := make([]int, len(u.took))
	for s := range u.covering {
		tests := u.covering[s]
		slices.SortFunc(tests, func(a, b int) int {
			return cmp.Or(cmp.Compare(u.took[a], u.took[b]), cmp.Compare(u.duration[a], u.duration[b]), cmp.Compare(a, b))
		})
		// rank numbers the groups of the tests of the site that no gap
		// of startNoise parts. A test that does not cover the site
		// would close such a gap, or open one, with its own time.
		for i, t := range tests {
			rank[t] = 0
			if i == 0 {
				continue
			}
			prev := tests[i-1]
			rank[t] = rank[prev]
			if u.took[t] != u.took[prev] || u.duration[t]-u.duration[prev] >= startNoise {
				rank[t]++
			}
		}
		slices.SortFunc(tests, func(a, b int) int {
			return cmp.Or(cmp.Compare(rank[a], rank[b]), cmp.Compare(a, b))
		})
	}
}

// startNoise is the difference between the times of two processes below
// which orderCovering takes them for equally fast.
const startNoise = 100 * time.Millisecond

// startMeasure sizes what measure records of u's tests and sites, and
// returns the directory for the coverage of the processes they start.
func (u *unit) startMeasure(tests []string) (string, error) {
	u.tests = tests
	u.collides = make([]bool, len(tests))
	u.duration = make([]time.Duration, len(tests))
	u.took = make([]time.Duration, len(tests))
	u.cpu = make([]time.Duration, len(tests))
	u.excluded = make([]bool, len(tests))
	u.starter = make([]bool, len(tests))
	u.covering = make([][]int, len(u.sites))
	u.runs = make([]int64, len(u.sites))
	u.loops = make([]int64, len(u.sites))
	u.testRuns = make([][]testRun, len(u.sites))
	// A test that runs its own binary again starts the instrumented binary,
	// which prints a warning unless GOCOVERDIR names a directory; go test
	// sets it for the same reason.
	covdata := filepath.Join(u.work, "covdata")
	if err := os.MkdirAll(covdata, 0o750); err != nil {
		return "", fmt.Errorf("create coverage directory: %w", err)
	}
	return covdata, nil
}

// coverEach runs each of u's tests on its own with coverage, beside each
// other, and returns those that failed or skipped there, for coverAlone.
func (r *runner) coverEach(ctx context.Context, u *unit, covdata string, mu *sync.Mutex) ([]int, error) {
	var again []int
	err := parallel(ctx, r.opts.Workers, len(u.tests), func(_, i int) error {
		clean, err := r.cover(ctx, u, i, covdata, mu, false)
		if err == nil && !clean {
			mu.Lock()
			again = append(again, i)
			mu.Unlock()
		}
		return err
	})
	return again, err
}

// listTests lists the tests of u's shared binary, as one more run.
func (r *runner) listTests(ctx context.Context, u *unit) ([]string, error) {
	defer r.hold(false)()
	if err := u.pool.acquire(ctx, u.rank, share); err != nil {
		return nil, err
	}
	defer u.pool.release(share)
	u.starts.Add(1)
	return gotool.ListTests(ctx, gotool.Run{Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Timeout: startTimeout, TempRoot: r.tests})
}

// cover runs test i on its own with coverage and adds the sites it reaches
// to u.covering under mu. It reports whether the test passed without
// skipping anything. Beside other test processes (alone false) a test that
// did not is left for coverAlone; alone, a failing test is excluded.
func (r *runner) cover(ctx context.Context, u *unit, i int, covdata string, mu *sync.Mutex, alone bool) (bool, error) {
	profile := filepath.Join(u.work, "cover-"+strconv.Itoa(i)+".out")
	// Each test gets its own GOCOVERDIR, which holds what the child
	// processes it starts from its binary executed.
	children := filepath.Join(covdata, strconv.Itoa(i))
	if err := os.RemoveAll(children); err != nil {
		return false, err
	}
	if err := os.MkdirAll(children, 0o750); err != nil {
		return false, err
	}
	run := gotool.Run{
		Bin: u.coverBin, Dir: u.pkg.Dir, Timeout: startTimeout, Env: []string{"GOCOVERDIR=" + children}, TempRoot: r.tests,
		Args: gotool.Selection{Only: u.tests[i : i+1], Verbose: true, CoverProfile: profile}.Args(),
	}
	res, err := r.coverRun(ctx, u, i, run, alone)
	if err != nil {
		return false, err
	}
	clean := res.Passed && len(res.Skipped) == 0
	if !clean && !alone {
		return false, nil
	}
	u.duration[i], u.cpu[i] = res.Elapsed, res.CPU
	u.took[i] = res.Elapsed
	if took, ok := gotool.TestTime(res.Output, u.tests[i]); ok {
		u.took[i] = took
	}
	if len(res.Skipped) > 0 {
		// A test that skips alone may reach in the whole suite what it
		// did not reach here.
		mu.Lock()
		u.skippedAlone = true
		mu.Unlock()
	}
	if !res.Passed {
		// A test that only passes after others ran cannot be run alone;
		// the whole-suite confirmation still uses it.
		u.excluded[i] = true
		r.note(u, "%s: %s fails when run alone; it is used only in whole-suite runs", u.pkg.ImportPath, u.tests[i])
		return false, nil
	}
	b, err := readProfile(ctx, profile, children)
	if err != nil {
		return false, fmt.Errorf("read coverage of %s: %w", u.tests[i], err)
	}
	each, err := coverage.ParseEach(b, r.coverDirs(u))
	if err != nil {
		return false, fmt.Errorf("read coverage of %s: %w", u.tests[i], err)
	}
	lines := each[u.pkg.ImportPath]
	r.addReach(u, i, each)
	if r.opts.CacheMutants {
		digest := blockDigest(u, lines)
		mu.Lock()
		if len(u.digests) != len(u.tests) {
			u.digests = make([]string, len(u.tests))
		}
		u.digests[i] = digest
		mu.Unlock()
	}
	// The sites are matched outside the lock: the tests measured at the
	// same time only wait for the merge.
	runs, loops := siteCounts(u.sites, lines)
	mu.Lock()
	defer mu.Unlock()
	u.addRuns(i, runs, loops)
	return clean, nil
}

// coverStarted measures once more each test that starts a process holding
// the package, this time with -cover in GOFLAGS, so that a command the test
// builds with the go command is instrumented and writes what it ran beside
// the test's own profile. The sites only that command reaches then count as
// covered by the test. A run that fails so, as a test that reads the go
// command's output may, changes nothing.
func (r *runner) coverStarted(ctx context.Context, u *unit, covdata string, mu *sync.Mutex) error {
	return parallel(ctx, r.opts.Workers, len(u.tests), func(_, i int) error {
		if !u.starter[i] || u.excluded[i] {
			return nil
		}
		profile := filepath.Join(u.work, "cover-built-"+strconv.Itoa(i)+".out")
		children := filepath.Join(covdata, "built-"+strconv.Itoa(i))
		if err := os.MkdirAll(children, 0o750); err != nil {
			return err
		}
		flags := gotool.WithCover(os.Getenv("GOFLAGS"))
		release := r.hold(false)
		res, err := u.execute(ctx, gotool.Run{
			Bin: u.coverBin, Dir: u.pkg.Dir, Timeout: startTimeout, Env: []string{"GOCOVERDIR=" + children, "GOFLAGS=" + flags}, TempRoot: r.tests,
			Args: gotool.Selection{Only: u.tests[i : i+1], Verbose: true, CoverProfile: profile}.Args(),
		}, share, 0)
		release()
		// A subtest that skips takes nothing from what the run reached.
		if err != nil || !res.Passed {
			return err
		}
		b, err := readProfile(ctx, profile, children)
		if err != nil {
			// What the command wrote may not merge with the profile.
			return nil
		}
		each, err := coverage.ParseEach(b, r.coverDirs(u))
		if err != nil {
			return nil
		}
		r.addReach(u, i, each)
		runs, loops := siteCounts(u.sites, each[u.pkg.ImportPath])
		mu.Lock()
		defer mu.Unlock()
		for s := range u.sites {
			if runs[s] == 0 || slices.Contains(u.covering[s], i) {
				continue
			}
			u.runs[s] += runs[s]
			u.loops[s] += loops[s]
			u.testRuns[s] = append(u.testRuns[s], testRun{test: i, runs: runs[s], loops: loops[s]})
			u.covering[s] = append(u.covering[s], i)
		}
		return nil
	})
}

// siteCounts returns how many times lines ran each of sites and the loops
// of its function.
func siteCounts(sites []mutant.Site, lines coverage.Executed) (runs, loops []int64) {
	runs = make([]int64, len(sites))
	loops = make([]int64, len(sites))
	type function struct {
		file string
		at   [2]int
	}
	byFunc := map[function]int64{}
	for s := range sites {
		site := &sites[s]
		runs[s] = siteRuns(lines, site)
		if len(site.Loops) == 0 {
			continue
		}
		key := function{site.File, site.Func}
		n, ok := byFunc[key]
		if !ok {
			n = loopRuns(lines, site)
			byFunc[key] = n
		}
		loops[s] = n
	}
	return runs, loops
}

// addRuns adds test i, which ran each site runs[s] times alone, to the
// counts of the sites and the tests that cover them.
func (u *unit) addRuns(i int, runs, loops []int64) {
	if len(u.testRuns) != len(u.sites) {
		u.testRuns = make([][]testRun, len(u.sites))
	}
	if len(u.loops) != len(u.sites) {
		u.loops = make([]int64, len(u.sites))
	}
	for s := range u.sites {
		site := &u.sites[s]
		u.runs[s] += runs[s]
		u.loops[s] += loops[s]
		if runs[s] > 0 {
			u.testRuns[s] = append(u.testRuns[s], testRun{test: i, runs: runs[s], loops: loops[s]})
		}
		if site.Constant || site.Init || runs[s] > 0 {
			u.covering[s] = append(u.covering[s], i)
		}
	}
}

// readCoverage reads the profile a test process wrote together with what
// the child processes it started wrote into children.
func readCoverage(ctx context.Context, u *unit, profile, children string) (coverage.Executed, error) {
	b, err := readProfile(ctx, profile, children)
	if err != nil {
		return nil, err
	}
	return coverage.Parse(b, u.pkg.ImportPath, u.pkg.Dir)
}

// readProfile returns the profile a test process wrote followed by what
// the child processes it started wrote into children.
func readProfile(ctx context.Context, profile, children string) ([]byte, error) {
	b, err := os.ReadFile(profile) // #nosec G304 -- the profile path is inside gomagi's work directory.
	if err != nil {
		return nil, err
	}
	text := profile + ".children"
	ok, err := gotool.CoverText(ctx, children, text)
	if err != nil {
		return nil, err
	}
	if ok {
		more, err := os.ReadFile(text) // #nosec G304 -- see above.
		if err != nil {
			return nil, err
		}
		b = append(append(b, '\n'), more...)
	}
	return b, nil
}

// siteRuns returns how many times lines ran the site.
func siteRuns(lines coverage.Executed, site *mutant.Site) int64 {
	// Go's coverage profile has no block for a package variable's
	// initializer. Every test binary that links the package initializes it.
	if site.Init {
		return 1
	}
	runs := lines.Runs(site.File, coverage.Pos{Line: site.Line, Column: site.Column}, coverage.Pos{Line: site.AnchorLine, Column: site.AnchorColumn})
	if b := site.Body; b[0] > 0 {
		// A loop header also runs once per iteration of the body.
		runs += lines.FirstIn(site.File, coverage.Pos{Line: b[0], Column: b[1]}, coverage.Pos{Line: b[2], Column: b[3]})
	}
	return runs
}

// loopRuns returns how many iterations the loops of site's function ran.
func loopRuns(lines coverage.Executed, site *mutant.Site) int64 {
	var n int64
	for _, b := range site.Loops {
		n += lines.FirstIn(site.File, coverage.Pos{Line: b[0], Column: b[1]}, coverage.Pos{Line: b[2], Column: b[3]})
	}
	return n
}

// reachBySuite runs the whole suite once in the coverage build when a test
// failed or skipped alone, or no test reached a site alone, and marks the
// sites that only the suite reaches. A test may reach code only after
// another test of the suite, as the second call of a function that keeps
// what it computed does. When that run fails, every site no test reached alone is marked, so its
// mutants run the whole suite rather than count as not covered.
func (r *runner) reachBySuite(ctx context.Context, u *unit, covdata string) error {
	u.reach = make([]bool, len(u.sites))
	leans := slices.Contains(u.excluded, true) || u.skippedAlone
	unreached := len(u.linked) > 0 || slices.ContainsFunc(u.covering, func(tests []int) bool { return len(tests) == 0 })
	if (!leans && !unreached) || r.opts.SkipSuite {
		return nil
	}
	profile := filepath.Join(u.work, "cover-suite.out")
	children := filepath.Join(covdata, "suite")
	if err := os.MkdirAll(children, 0o750); err != nil {
		return err
	}
	release := r.hold(false)
	res, err := u.execute(ctx, gotool.Run{
		Bin: u.coverBin, Dir: u.pkg.Dir, Timeout: startTimeout, Env: []string{"GOCOVERDIR=" + children}, TempRoot: r.tests,
		Args: gotool.Selection{CoverProfile: profile}.Args(),
	}, share, 0)
	release()
	if err != nil {
		return err
	}
	if !res.Passed && leans {
		r.note(u, "%s: the whole suite failed with coverage; its mutants no test reaches alone run against the whole suite", u.pkg.ImportPath)
		for s := range u.sites {
			u.reach[s] = len(u.covering[s]) == 0
		}
		r.addSuiteReach(u, nil, false)
		return nil
	}
	// A suite that failed here after every test passed alone still wrote
	// what it ran, and that much it reached.
	b, err := readProfile(ctx, profile, children)
	if err != nil && !res.Passed {
		r.note(u, "%s: the whole suite failed with coverage and left no profile; a line only a later test of the suite reaches counts as not covered", u.pkg.ImportPath)
		return nil
	}
	if err != nil {
		return fmt.Errorf("read coverage of the whole suite: %w", err)
	}
	each, err := coverage.ParseEach(b, r.coverDirs(u))
	if err != nil {
		return fmt.Errorf("read coverage of the whole suite: %w", err)
	}
	r.addSuiteReach(u, each, true)
	u.markSuiteReach(each[u.pkg.ImportPath])
	return nil
}

// markSuiteReach marks the sites of u that no test reached alone and the
// suite ran, as lines tells, with how often it ran them.
func (u *unit) markSuiteReach(lines coverage.Executed) {
	for s := range u.sites {
		if len(u.covering[s]) > 0 {
			continue
		}
		if runs := siteRuns(lines, &u.sites[s]); runs > 0 {
			u.reach[s] = true
			u.runs[s] += runs
			if s < len(u.loops) {
				u.loops[s] += loopRuns(lines, &u.sites[s])
			}
		}
	}
}

// baselineTries is how many times the suite may run without a mutant
// before its failure stops the package.
const baselineTries = 3

// baseline runs the whole suite without a mutant until it passes, at most
// baselineTries times. The first run shares the machine with the other
// packages; the runs after it have it to themselves. A suite that runs
// past its time limit stops the package at once: running it again alone
// would hold every other package for as long. A test that failed
// only beside other test processes collides with them, as one that holds a
// file or port another package's tests take; one that failed alone and
// then passed is flaky: a kill by it alone counts only when it repeats. mu
// guards what the tests measured meanwhile change of u.
func (r *runner) baseline(ctx context.Context, u *unit, mu *sync.Mutex, copied *collision) (gotool.Result, error) {
	var beside, failed []string
	for try := range baselineTries {
		alone := try > 0
		release := r.hold(alone)
		starts, err := startsFile(u, "suite-"+strconv.Itoa(try))
		if err != nil {
			release()
			return gotool.Result{}, err
		}
		env := append(overlayEnv(u.bin), schemata.EnvChildLog+"="+starts)
		run := gotool.Run{Bin: u.bin, Dir: u.pkg.Dir, Env: env, Args: gotool.Selection{Timeout: suiteLimit}.Args(), Timeout: startTimeout, Memory: r.opts.MemoryLimit, TempRoot: r.tests}
		var full gotool.Result
		if try == 0 && r.opts.Workers >= 2 {
			full, err = r.withCopy(ctx, u, run, copied)
		} else {
			full, err = u.execute(ctx, run, share, 0)
		}
		release()
		if err == nil && full.Passed {
			mu.Lock()
			u.started = startedOthers(starts)
			mu.Unlock()
		}
		switch {
		case err != nil:
			return full, err
		case full.OutOfMemory:
			return full, errors.New("the tests use more memory than the limit before any mutation; raise --memory-limit")
		case len(full.Hung) > 0:
			return full, fmt.Errorf("the tests do not finish before any mutation: %s ran past the %s limit", listOrNone(full.Hung), suiteLimit)
		case full.TimedOut:
			return full, fmt.Errorf("the tests do not finish before any mutation within %s", startTimeout)
		case full.Passed:
			r.sortBaseline(u, mu, beside, failed)
			return full, nil
		case !alone:
			beside = full.Failed
		case len(full.Failed) == 0:
			return full, fmt.Errorf("%w (exit code %d)", errFailBefore, full.ExitCode)
		default:
			failed = append(failed, full.Failed...)
		}
	}
	slices.Sort(failed)
	return gotool.Result{}, fmt.Errorf("%w (failing: %s)", errFailBefore, strings.Join(slices.Compact(failed), ", "))
}

// errFailBefore is the error of a suite that fails with no mutant active.
var errFailBefore = errors.New("the tests fail before any mutation")

// unswitch moves to the one-at-a-time path the switched sites of u that
// choose accepts and returns how many mutants it moved.
func unswitch(u *unit, choose func(*mutant.Site) bool) int {
	moved := 0
	for i := range u.sites {
		if s := &u.sites[i]; !s.Fallback && choose(s) {
			s.Fallback = true
			moved += len(s.Mutants)
		}
	}
	return moved
}

// optionalSite reports whether a mutant of s is of one of the Optional
// kinds, whose helpers wrap whole statements and conditions.
func optionalSite(s *mutant.Site) bool {
	return slices.ContainsFunc(s.Mutants, func(m mutant.Mutant) bool { return slices.Contains(mutant.Optional, m.Kind) })
}

// measureUnswitched measures u, and when its suite fails with no mutant
// active, builds and measures it again with fewer sites switched: first
// without the sites of the Optional kinds, then without any. A helper
// makes its function larger, so a test that requires the compiler to
// inline the function, or that counts its allocations, can fail in the
// shared binary alone; a site compiled one at a time leaves the code
// around its mutant as it was. A suite that still fails fails on its own.
func (r *runner) measureUnswitched(ctx context.Context, u *unit) error {
	err := r.measure(ctx, u)
	moved := 0
	for _, choose := range []func(*mutant.Site) bool{optionalSite, func(*mutant.Site) bool { return true }} {
		if !errors.Is(err, errFailBefore) {
			return err
		}
		more := unswitch(u, choose)
		if more == 0 {
			continue
		}
		moved += more
		// The cancelled measurement recorded part of what the tests reach.
		r.reachMu.Lock()
		delete(r.reach, u.pkg.ImportPath)
		r.reachMu.Unlock()
		if err := r.buildShared(ctx, u); err != nil {
			return err
		}
		failed := err
		if err = r.measure(ctx, u); err == nil {
			r.note(u, "%s: %v with the mutants switched at run time, as a test that checks inlining or allocations does; %d of them are rebuilt one at a time", u.pkg.ImportPath, failed, moved)
		}
	}
	return err
}

// startsFile returns the path of a new note of started processes in u's
// work directory, removing one an earlier run of the same name left.
func startsFile(u *unit, name string) (string, error) {
	path := filepath.Join(u.work, "starts-"+name)
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	return path, nil
}

// findStarters, when the whole suite started a process that holds the
// package, runs each test that runs alone once more without a mutant to
// tell which ones start such a process.
func (r *runner) findStarters(ctx context.Context, u *unit) error {
	if !u.started || r.opts.SkipSuite {
		return nil
	}
	return parallel(ctx, r.opts.Workers, len(u.tests), func(_, i int) error {
		if u.excluded[i] {
			return nil
		}
		starts, err := startsFile(u, "test-"+strconv.Itoa(i))
		if err != nil {
			return err
		}
		env := append(overlayEnv(u.bin), schemata.EnvChildLog+"="+starts)
		release := r.hold(false)
		res, err := u.execute(ctx, gotool.Run{
			Bin: u.bin, Dir: u.pkg.Dir, Env: env, Args: gotool.Selection{Only: u.tests[i : i+1]}.Args(),
			Timeout: startTimeout, Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		}, share, 0)
		release()
		if err != nil {
			return err
		}
		// Each test writes only its own entry, so no lock is needed.
		u.starter[i] = res.Passed && startedOthers(starts)
		return nil
	})
}

// setStarters collects the tests that start a process holding the package
// when they run alone: the profiles miss what that process runs, so they
// run for every survivor of the covering tests in place of the whole suite.
// The processes the suite started are then accounted for, unless the suite
// started one that no test started alone.
func (u *unit) setStarters() {
	for i, started := range u.starter {
		if started && !u.excluded[i] {
			u.starters = append(u.starters, i)
		}
	}
	if len(u.starters) > 0 {
		u.started = false
	}
}

// startedOthers reports whether the file a run of the shared binary named
// in schemata.EnvChildLog holds a parent other than gomagi: a process the
// tests started ran the package. A file that cannot be read counts as one,
// which only costs whole-suite runs.
func startedOthers(path string) bool {
	b, err := os.ReadFile(path) // #nosec G304 -- the file is inside gomagi's work directory.
	if err != nil {
		return true
	}
	self := strconv.Itoa(os.Getpid())
	for line := range strings.Lines(string(b)) {
		if strings.TrimSpace(line) != self {
			return true
		}
	}
	return false
}

// sortBaseline marks the tests that failed beside other processes and
// never alone as colliding, and those that failed alone as flaky.
func (r *runner) sortBaseline(u *unit, mu *sync.Mutex, beside, failed []string) {
	slices.Sort(failed)
	failed = slices.Compact(failed)
	slices.Sort(beside)
	beside = slices.DeleteFunc(slices.Compact(beside), func(name string) bool { return slices.Contains(failed, name) })
	mu.Lock()
	defer mu.Unlock()
	if len(beside) > 0 && u.markColliding(beside) {
		r.note(u, "%s: %s failed beside other test processes and passed alone; %s", u.pkg.ImportPath, listOrNone(beside), runApart(beside))
	}
	if len(failed) > 0 {
		u.markFlaky(failed)
		r.note(u, "%s: %s failed without a mutant and then passed; a kill by it counts only when it repeats",
			u.pkg.ImportPath, listOrNone(failed))
	}
}

// unsureRepeats is how many more times a run that only unsure tests failed
// runs before the failure counts; one that a sure test failed runs once
// more.
const unsureRepeats = 2

// mutantRun runs a test binary with j's mutant active, j.site -1 when every
// test of the run reaches its site. A run that its tests failed runs again,
// and the failure counts only when it repeats: once more, or unsureRepeats
// more times when only unsure tests failed. The first run that does not fail
// that way stands. A test that failed and then passed is flaky from then on,
// as gorilla/websocket's proxy tests are, which fail one run in thirty
// without a mutant and would otherwise kill mutants they cannot detect.
//
// A repeat runs only the tests that failed, each of which passed alone
// without a mutant, so most repeats cost one test rather than the tests
// before it. A test can fail only after others, when the mutant changed
// what they left behind; when the failing tests pass alone, the first run's
// tests run again instead, and so does every later repeat.
//
// A failure that only unsure tests made counts only when they then pass
// without a mutant: a test can fail for the machine rather than the
// mutant, as one does that cannot open a local port while the suites
// beside it hold every port, and its repeats fail the same way. While they
// fail without a mutant too, the run starts again after each of r.pauses,
// and it is an error when they still do after the last.
func (r *runner) mutantRun(ctx context.Context, u *unit, run gotool.Run, parts int, j job) (gotool.Result, error) {
	res, _, err := r.mutantRunLast(ctx, u, run, parts, j)
	return res, err
}

// mutantRunLast is mutantRun that also returns the arguments of the run
// whose result it returns.
func (r *runner) mutantRunLast(ctx context.Context, u *unit, run gotool.Run, parts int, j job) (gotool.Result, []string, error) {
	for attempt := 0; ; attempt++ {
		res, last, unsure, err := r.mutantRunOnce(ctx, u, run, parts, j)
		if err != nil || !unsure || !failedByTests(res) {
			return res, last, err
		}
		passed, err := r.passWithout(ctx, u, run, parts, last)
		if err == nil && !passed && !slices.Equal(last, run.Args) {
			// A test that needs an earlier one fails alone without a
			// mutant too; the first run's tests pass without one.
			passed, err = r.passWithout(ctx, u, run, parts, run.Args)
		}
		if err != nil || passed {
			return res, last, err
		}
		if attempt == len(r.pauses) {
			switch {
			case u.markBroken(res.Failed):
				r.note(u, "%s: %s failed without a mutant after waiting %s; it no longer runs, and the other tests decide the mutants",
					u.pkg.ImportPath, listOrNone(res.Failed), sumDurations(r.pauses))
			case !u.allBroken(res.Failed):
				return res, last, fmt.Errorf("%s failed with a mutant and fails without one too, after waiting %s", listOrNone(res.Failed), sumDurations(r.pauses))
			}
			// A run beside this one set the tests aside meanwhile; this
			// run, which started with them, starts again without them.
			attempt = -1
			continue
		}
		r.waited.Add(1)
		select {
		case <-time.After(r.pauses[attempt]):
		case <-ctx.Done():
			return res, last, ctx.Err()
		}
	}
}

// environmentPauses are the waits before a mutant runs again while the
// tests it failed fail without it too. A local port stays taken for a
// minute after its connection closes, so the last wait outlasts that.
var environmentPauses = []time.Duration{5 * time.Second, 20 * time.Second, time.Minute}

// sumDurations returns the total of ds.
func sumDurations(ds []time.Duration) time.Duration {
	var total time.Duration
	for _, d := range ds {
		total += d
	}
	return total
}

// passWithout runs the shared binary with args and no mutant, as run ran
// with one, and reports whether its tests pass.
func (r *runner) passWithout(ctx context.Context, u *unit, run gotool.Run, parts int, args []string) (bool, error) {
	res, err := r.execute(ctx, u, gotool.Run{
		Bin: u.bin, Dir: run.Dir, Env: overlayEnv(u.bin), Args: args,
		Timeout: run.Timeout, Memory: run.Memory, TempRoot: run.TempRoot,
	}, parts, 0)
	return res.Passed, err
}

// mutantRunOnce is one attempt of mutantRun. It returns the arguments of
// its last run and whether only unsure tests failed the first run.
func (r *runner) mutantRunOnce(ctx context.Context, u *unit, run gotool.Run, parts int, j job) (gotool.Result, []string, bool, error) {
	first, err := r.execute(ctx, u, run, parts, j.m.ID)
	repeated := u.repeatsServed(run, j.m.ID, first)
	if err == nil {
		if res, args, ok, err := r.killsAlone(ctx, u, run, parts, j, first); err != nil || ok {
			return res, args, false, err
		}
	}
	if err != nil || !failedByTests(first) {
		return first, run.Args, false, err
	}
	return r.runAgainFailed(ctx, u, run, parts, j, first, repeated)
}

// runAgainFailed runs the tests that failed in first, the first run of j's
// mutant, once more, and as often as an unsure test asks when only such
// tests failed. repeated says that the failure of first already repeats.
func (r *runner) runAgainFailed(ctx context.Context, u *unit, run gotool.Run, parts int, j job, first gotool.Result, repeated bool) (gotool.Result, []string, bool, error) {
	unsure := u.onlyUnsure(first, j.site)
	if repeated && !unsure {
		return first, run.Args, false, nil
	}
	repeats := 1
	if unsure {
		repeats = unsureRepeats
	}
	alone := u.failingAlone(run, first.Failed)
	// A first run that finished only with the longer time limit repeats
	// with it.
	repeat := r.execute
	if first.Elapsed > run.Timeout {
		repeat = r.executeLonger
	}
	res := first
	var err error
	for range repeats {
		if res, err = repeat(ctx, u, alone, parts, j.m.ID); err == nil && !failedByTests(res) && !slices.Equal(alone.Args, run.Args) {
			alone = run
			res, err = repeat(ctx, u, run, parts, j.m.ID)
		}
		if err != nil || !failedByTests(res) {
			break
		}
	}
	if err == nil && res.Passed {
		r.passedAgain(u, first.Failed)
	}
	return res, alone.Args, unsure, err
}

// failingAlone returns run with only the tests failed selected. A serving
// process runs them alone too, instead of the whole batch up to them.
func (u *unit) failingAlone(run gotool.Run, failed []string) gotool.Run {
	alone := run
	alone.Args = gotool.Selection{Only: failed}.Args()
	if run.Resident != nil {
		alone.Resident = u.topLevel(failed)
	}
	return alone
}

// passedAgain marks the tests failed, which failed with a mutant and then
// passed with it, flaky.
func (r *runner) passedAgain(u *unit, failed []string) {
	if sure := slices.DeleteFunc(slices.Clone(failed), u.isFlaky); len(sure) > 0 {
		u.markFlaky(sure)
		r.note(u, "%s: %s failed with a mutant and passed when it ran again; a kill by it counts only when it repeats", u.pkg.ImportPath, listOrNone(sure))
	}
}

// repeatsServed reports whether res, run with mutant active, failed in
// the tests that ended the serving process run tried first, none of them
// flaky: their failure then already repeats. A test fails the process that
// way only when it panics in its own goroutine, which a goroutine an
// earlier run left behind does not.
func (u *unit) repeatsServed(run gotool.Run, mutant int, res gotool.Result) bool {
	if run.Resident == nil || !u.serving {
		return false
	}
	served := u.residents.takeFailed(mutant)
	return len(served) > 0 && slices.Equal(served, res.Failed) && !slices.ContainsFunc(res.Failed, u.isFlaky)
}

// topLevel returns the top-level tests of names, the tests and subtests a
// run reported, in source order.
func (u *unit) topLevel(names []string) []string {
	var out []string
	for _, t := range u.tests {
		for _, name := range names {
			if top, _, _ := strings.Cut(name, "/"); top == t {
				out = append(out, t)
				break
			}
		}
	}
	return out
}

// failedByTests reports whether res failed because some of its tests did,
// rather than by a guard, the clock or a crash that names no test.
func failedByTests(res gotool.Result) bool {
	return !res.Passed && !res.TimedOut && !res.OutOfMemory && len(res.Failed) > 0 &&
		res.ExitCode != schemata.ExitEndless && res.ExitCode != schemata.ExitMemory
}

// killsAlone runs each of the tests that failed in first, a run that the
// guard of endless loops or the clock then ended, alone with j's mutant,
// in the order they ran, and returns the first run that fails by its test
// and passes without the mutant. --matrix names every test that kills, so
// there all of them run. A flaky test is left out: its kill counts only by
// the repeats of an unsure test.
func (r *runner) killsAlone(ctx context.Context, u *unit, run gotool.Run, parts int, j job, first gotool.Result) (gotool.Result, []string, bool, error) {
	var kill gotool.Result
	var args, killers []string
	for _, name := range failedBefore(first) {
		if u.isFlaky(name) {
			continue
		}
		alone := u.failingAlone(run, []string{name})
		res, err := r.execute(ctx, u, alone, parts, j.m.ID)
		if err != nil {
			return res, alone.Args, false, err
		}
		if !failedByTests(res) {
			continue
		}
		// The name is one the output gave, and the test may need another
		// to pass at all.
		if passed, err := r.passWithout(ctx, u, run, parts, alone.Args); err != nil || !passed {
			if err != nil {
				return res, alone.Args, false, err
			}
			continue
		}
		if killers == nil {
			kill, args = res, alone.Args
		}
		killers = append(killers, res.Failed...)
		if !r.opts.Matrix {
			break
		}
	}
	kill.Failed = killers
	return kill, args, len(killers) > 0, nil
}

// endlessNote starts the line the guard of endless loops writes before it
// ends the process.
const endlessNote = "gomagi: the mutant ran more than "

// failedBefore returns the tests of res that failed before the guard of
// endless loops or the clock ended it, and none when neither did. A test
// that the clock stopped has reported nothing, so those that failed had
// ended. The guard fails the test it stops when that test's own goroutine
// ran the loop, in the line before its note, and that test would only loop
// again alone.
func failedBefore(res gotool.Result) []string {
	if res.OutOfMemory {
		return nil
	}
	if res.TimedOut {
		return res.Failed
	}
	if res.ExitCode != schemata.ExitEndless {
		return nil
	}
	before, _, found := bytes.Cut(res.Output, []byte(endlessNote))
	if !found {
		return res.Failed
	}
	lines := bytes.Split(bytes.TrimRight(before, "\n"), []byte("\n"))
	last, ok := bytes.CutPrefix(bytes.TrimSpace(lines[len(lines)-1]), []byte("--- FAIL: "))
	if !ok {
		return res.Failed
	}
	stopped, _, _ := strings.Cut(string(last), " ")
	return slices.DeleteFunc(slices.Clone(res.Failed), func(name string) bool { return name == stopped })
}

// markFlaky adds names to the flaky tests of u.
func (u *unit) markFlaky(names []string) {
	u.flakyMu.Lock()
	defer u.flakyMu.Unlock()
	for _, name := range names {
		if !slices.Contains(u.flaky, name) {
			u.flaky = append(u.flaky, name)
		}
	}
}

// markBroken adds the top-level tests of names to the broken tests of u and
// reports whether any was not broken yet.
func (u *unit) markBroken(names []string) bool {
	u.flakyMu.Lock()
	defer u.flakyMu.Unlock()
	added := false
	for _, name := range names {
		top, _, _ := strings.Cut(name, "/")
		if !slices.Contains(u.broken, top) {
			u.broken = append(u.broken, top)
			added = true
		}
	}
	return added
}

// allBroken reports whether every top-level test of names is broken.
func (u *unit) allBroken(names []string) bool {
	u.flakyMu.Lock()
	defer u.flakyMu.Unlock()
	return !slices.ContainsFunc(names, func(name string) bool {
		top, _, _ := strings.Cut(name, "/")
		return !slices.Contains(u.broken, top)
	})
}

// withoutBroken returns run with the broken tests of u left out, both from
// a process of its own and from a serving process: a test that fails
// without a mutant would fail there too.
func (u *unit) withoutBroken(run gotool.Run) gotool.Run {
	run.Args = u.skipBroken(run.Args)
	if run.Resident == nil {
		return run
	}
	u.flakyMu.Lock()
	broken := slices.Clone(u.broken)
	u.flakyMu.Unlock()
	run.Resident = slices.DeleteFunc(slices.Clone(run.Resident), func(name string) bool {
		top, _, _ := strings.Cut(name, "/")
		return slices.Contains(broken, top)
	})
	if len(run.Resident) == 0 {
		run.Resident = nil
	}
	return run
}

// skipBroken returns args with the broken tests of u skipped as well.
func (u *unit) skipBroken(args []string) []string {
	u.flakyMu.Lock()
	broken := slices.Clone(u.broken)
	u.flakyMu.Unlock()
	if len(broken) == 0 {
		return args
	}
	skip := gotool.Selection{Skip: broken}.Args()
	pattern := skip[len(skip)-1]
	out := slices.Clone(args)
	if i := slices.Index(out, "-test.skip"); i >= 0 && i+1 < len(out) {
		out[i+1] += "|" + pattern
		return out
	}
	return append(out, "-test.skip", pattern)
}

// isFlaky reports whether the test name is flaky.
func (u *unit) isFlaky(name string) bool {
	u.flakyMu.Lock()
	defer u.flakyMu.Unlock()
	return slices.Contains(u.flaky, name)
}

// onlyUnsure reports whether res failed by its tests alone, all of them
// unsure, rather than by a guard, the clock or a crash. A test is unsure
// when it is flaky or set apart as colliding: a test that fails beside
// other processes and passes alone may as well fail by chance, as
// fsnotify's TestScript does under load. When every test collides, none
// is set apart, and each kill would otherwise cost three runs. So is a
// test that never reached site when it ran alone: it can fail because the
// mutant changed what an earlier test left behind, which repeats, or by
// chance, as gorilla/websocket's proxy tests do on a busy machine. A test
// that starts a process holding the package is not: that process reaches
// what its profile does not show, as mvdan.cc/gofumpt's
// TestWithLowOpenFileLimit does, and each of its kills cost three runs and
// two more without the mutant.
func (u *unit) onlyUnsure(res gotool.Result, site int) bool {
	if !failedByTests(res) {
		return false
	}
	return !slices.ContainsFunc(res.Failed, func(name string) bool {
		i := slices.Index(u.tests, name)
		if i >= 0 && site >= 0 && !slices.Contains(u.covering[site], i) && !slices.Contains(u.starters, i) {
			return false
		}
		return !u.isFlaky(name) && (i < 0 || !slices.Contains(u.apart, i))
	})
}

// coverRun runs test i for its coverage. Alone, a failing test runs again,
// baselineTries times at most, as the suite without a mutant does: one that
// then passes is flaky rather than one that needs other tests before it.
func (r *runner) coverRun(ctx context.Context, u *unit, i int, run gotool.Run, alone bool) (gotool.Result, error) {
	defer r.hold(alone)()
	res, err := u.execute(ctx, run, share, 0)
	for try := 1; err == nil && alone && !res.Passed && try < baselineTries; try++ {
		if res, err = u.execute(ctx, run, share, 0); err == nil && res.Passed {
			u.markFlaky([]string{u.tests[i]})
			r.note(u, "%s: %s failed alone and then passed; a kill by it counts only when it repeats", u.pkg.ImportPath, u.tests[i])
		}
	}
	return res, err
}

// collision is a run of a copy of the whole suite collideSkew after the
// first run of the suite without a mutant started, and whether it started
// before that run ended.
type collision struct {
	res        gotool.Result
	err        error
	overlapped bool
}

// withCopy runs run, the first run of the suite without a mutant, with a
// copy of the suite starting collideSkew after it, and keeps the copy's run
// in copied. It takes the pool's parts for both before either starts, so
// the copy cannot wait for a worker while the suite runs.
func (r *runner) withCopy(ctx context.Context, u *unit, run gotool.Run, copied *collision) (gotool.Result, error) {
	if err := u.pool.acquire(ctx, u.rank, 2*share); err != nil {
		return gotool.Result{}, err
	}
	defer u.pool.release(2 * share)
	ended := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		select {
		case <-time.After(collideSkew):
		case <-ended:
			return
		case <-ctx.Done():
			return
		}
		select {
		case <-ended:
			return
		default:
		}
		copied.overlapped = true
		select {
		case <-time.After(r.opts.copyDelay):
		case <-ctx.Done():
			return
		}
		copied.res, copied.err = u.launch(ctx, gotool.Run{
			Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Args: gotool.Selection{Timeout: suiteLimit}.Args(),
			Timeout: startTimeout, Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		}, 0)
	}()
	full, err := u.launch(ctx, run, 0)
	close(ended)
	<-done
	return full, err
}

func (r *runner) collide(ctx context.Context, u *unit, copied collision) error {
	if r.opts.Workers < 2 {
		return nil
	}
	if copied.err != nil {
		return copied.err
	}
	// A copy that failed beside the first run settles it. One that passed
	// may have started after the colliding test ended, so checkCollisions
	// runs the two copies anyway.
	if copied.overlapped && (!r.opts.checkCollisions || !copied.res.Passed) {
		return r.collided(u, []gotool.Result{copied.res, {Passed: true}})
	}
	runs := make([]gotool.Result, 2)
	// Only the two copies run, so a failure is theirs.
	release := r.hold(true)
	err := parallel(ctx, 2, 2, func(_, i int) error {
		if i == 1 {
			select {
			case <-time.After(collideSkew):
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		res, err := r.execute(ctx, u, gotool.Run{
			Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Args: gotool.Selection{}.Args(),
			Timeout: u.limit(u.bin, u.full), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		}, share, 0)
		runs[i] = res
		return err
	})
	release()
	if err != nil {
		return err
	}
	return r.collided(u, runs)
}

// collided marks the tests that failed in the copies of the suite runs,
// though the suite passed alone, as colliding: the runs that include one
// run alone, and every run does when a copy failed naming no test.
func (r *runner) collided(u *unit, runs []gotool.Result) error {
	var failed []string
	for _, run := range runs {
		if !run.Passed {
			failed = append(failed, run.Failed...)
		}
	}
	if len(failed) == 0 && !slices.ContainsFunc(runs, func(run gotool.Result) bool { return !run.Passed }) {
		return nil
	}
	slices.Sort(failed)
	failed = slices.Compact(failed)
	if !u.markColliding(failed) {
		r.note(u, "%s: the suite failed beside a copy of itself and passed alone; its mutants run one at a time", u.pkg.ImportPath)
		return nil
	}
	r.note(u, "%s: %s failed beside a copy of the suite and passed alone; %s",
		u.pkg.ImportPath, listOrNone(failed), runApart(failed))
	return nil
}

// runApart says that the runs that include the colliding tests run alone.
func runApart(tests []string) string {
	if len(tests) == 1 {
		return "the runs that include it run one at a time"
	}
	return "the runs that include them run one at a time"
}

// collideSkew is how much later the second copy of the suite starts in
// collide. A test that starts a server on a fixed port and ignores the
// error passes beside a copy that started with it, since each reaches the
// first server while it is up; a copy that starts later finds it closed.
const collideSkew = 50 * time.Millisecond

// markColliding marks the top-level tests of the named tests, subtests
// included, as colliding. With no name it marks every test, and it reports
// whether a name was given.
func (u *unit) markColliding(names []string) bool {
	if len(names) == 0 {
		for i := range u.collides {
			u.collides[i] = true
		}
		return false
	}
	for _, name := range names {
		top, _, _ := strings.Cut(name, "/")
		if i := slices.Index(u.tests, top); i >= 0 {
			u.collides[i] = true
		}
	}
	return true
}

// setApart returns the colliding tests, or none when no test collides,
// every test does, or a colliding test fails alone: then every run that
// includes a colliding test waits for the other runs instead.
func (u *unit) setApart() []int {
	var apart []int
	for i, c := range u.collides {
		if !c {
			continue
		}
		if u.excluded[i] {
			return nil
		}
		apart = append(apart, i)
	}
	if len(apart) == len(u.tests) {
		return nil
	}
	return apart
}

// checkApart runs the suite once without the tests set apart and keeps
// them in it when it fails: another test needs what one of them does, so
// a suite without them would kill every mutant.
func (r *runner) checkApart(ctx context.Context, u *unit) error {
	if len(u.apart) == 0 {
		return nil
	}
	skip, _ := u.names(u.apart)
	run, indexes := r.suiteRun(u, u.bin, overlayEnv(u.bin), skip, u.wholeSuite)
	release := r.hold(u.exclusive(indexes))
	res, err := u.execute(ctx, run, share, 0)
	release()
	if err != nil || res.Passed {
		return err
	}
	r.note(u, "%s: the suite fails without %s; it runs whole, one run at a time", u.pkg.ImportPath, strings.Join(skip, ", "))
	u.apart = nil
	return nil
}

// runners returns how many runs may be in progress at once: share for each
// worker, or one with a single worker.
func (r *runner) runners() int {
	if r.opts.Workers < 2 {
		return 1
	}
	return r.opts.Workers * share
}

// parts returns how many parts of a worker a run of the tests at indexes
// takes, nil standing for the whole suite: the processor time they used per
// second when they ran without a mutant, in parts of one processor, rounded
// up. A test that sleeps or waits on the network takes little, so more
// such runs share the workers. A run takes a whole worker when that time is
// unknown, as off Linux, and with one worker, which runs one process at a
// time.
func (r *runner) parts(u *unit, indexes []int) int {
	if r.opts.Workers < 2 {
		return share
	}
	cpu, wall := u.fullCPU, u.full
	if indexes != nil {
		cpu, wall = 0, 0
		for _, i := range indexes {
			cpu += u.cpu[i]
			wall += u.duration[i]
		}
	}
	if cpu <= 0 || wall <= 0 {
		return share
	}
	return min(share, int((share*cpu+wall-1)/wall))
}

// exclusive reports whether a run of the tests at indexes includes a
// colliding test; nil indexes stand for the whole suite.
func (u *unit) exclusive(indexes []int) bool {
	if indexes == nil {
		return slices.Contains(u.collides, true)
	}
	return slices.ContainsFunc(indexes, func(i int) bool { return u.collides[i] })
}

// collidingTests returns the names of the tests that collide.
func (u *unit) collidingTests() []string {
	var names []string
	for i, c := range u.collides {
		if c {
			names = append(names, u.tests[i])
		}
	}
	return names
}

// collidingTests is what a run for the mutants of another package needs to
// know of the tests of a package that fail beside other test processes.
type collidingTests struct {
	names []string
	// separable reports that the other tests pass without them, so a run
	// may leave them for later. Otherwise another test needs what one of
	// them does, or every test collides.
	separable bool
	// mu is held shared by the runs that leave the colliding tests out
	// and alone by a run that includes one.
	mu sync.RWMutex
}

// noteColliding keeps the tests of the package at path that fail beside
// other test processes, and whether the other tests pass without them.
func (r *runner) noteColliding(path string, tests []string, separable bool) {
	if len(tests) == 0 {
		return
	}
	r.collidingMu.Lock()
	defer r.collidingMu.Unlock()
	if r.colliding == nil {
		r.colliding = map[string]*collidingTests{}
	}
	r.colliding[path] = &collidingTests{names: tests, separable: separable}
}

// collidingOf returns what is known of the colliding tests of the package
// at path, nil when none collide.
func (r *runner) collidingOf(path string) *collidingTests {
	r.collidingMu.Lock()
	defer r.collidingMu.Unlock()
	return r.colliding[path]
}

// split returns the tests of only to run beside other runs and those to
// run alone, and whether there is a run of each. A run of the whole suite,
// which only names with no test, stays whole and runs alone, since its
// tests may count on each other, and so does every run of a package whose
// colliding tests cannot be left out. With c nil nothing collides.
func (c *collidingTests) split(only []string) (shared, alone []string, hasShared, hasAlone bool) {
	if c == nil {
		return only, nil, true, false
	}
	if only == nil || !c.separable {
		return nil, only, false, true
	}
	for _, name := range only {
		if top, _, _ := strings.Cut(name, "/"); slices.Contains(c.names, top) {
			alone = append(alone, name)
		} else {
			shared = append(shared, name)
		}
	}
	return shared, alone, len(shared) > 0, len(alone) > 0
}

// coverAlone runs, one at a time, the tests that failed or skipped beside
// other test processes. A test that then passes without skipping collides
// with other processes of its package, such as one that starts a service on
// a fixed port or writes a fixed path, so the runs that include it run
// alone.
func (r *runner) coverAlone(ctx context.Context, u *unit, tests []int, covdata string, mu *sync.Mutex) error {
	slices.Sort(tests)
	var collided []string
	for _, i := range tests {
		clean, err := r.cover(ctx, u, i, covdata, mu, true)
		if err != nil {
			return err
		}
		if clean {
			collided = append(collided, u.tests[i])
		}
	}
	if len(collided) > 0 {
		u.markColliding(collided)
		r.note(u, "%s: %s failed or skipped beside other test processes and passed alone; %s",
			u.pkg.ImportPath, strings.Join(collided, ", "), runApart(collided))
	}
	return nil
}

type job struct {
	site int
	m    mutant.Mutant
}

// jobs returns the mutants of u that run, the results of those that need no
// run: not viable, not covered or taken from the cache, and of those the
// ones taken from the cache.
func jobs(u *unit) ([]job, []Mutant, []Mutant) {
	var results, reused []Mutant
	var out []job
	for s := range u.sites {
		site := &u.sites[s]
		for _, m := range site.Mutants {
			switch {
			case m.NotViable:
				results = append(results, newResult(site, m, NotViable))
			case len(u.covering[s]) == 0 && !u.reach[s]:
				results = append(results, newResult(site, m, NotCovered))
			case u.reuse[m.ID].ID != 0:
				results = append(results, u.reuse[m.ID])
				reused = append(reused, u.reuse[m.ID])
			default:
				out = append(out, job{site: s, m: m})
			}
		}
	}
	return spread(u, out), results, reused
}

// spread orders jobs so the first mutant of every line runs before the
// second of any: the mutants of a line mostly fall to the same test, which
// then runs first for the later ones, and jobs side by side would all start
// before the first of them found it. Spreading the mutants of a function
// apart instead slowed go-playground/validator by a sixth.
func spread(u *unit, jobs []job) []job {
	nth := map[string]int{}
	rank := make(map[int]int, len(jobs))
	for k, j := range jobs {
		key := lineKey(u.sites[j.site])
		rank[k] = nth[key]
		nth[key]++
	}
	order := make([]int, len(jobs))
	for k := range order {
		order[k] = k
	}
	slices.SortStableFunc(order, func(a, b int) int { return rank[a] - rank[b] })
	out := make([]job, len(jobs))
	for k, o := range order {
		out[k] = jobs[o]
	}
	return out
}

// first runs j as far as it goes on its own: a separately compiled mutant
// to the end, a switched one through its covering tests, reporting whether
// it still needs the whole suite.
func (r *runner) first(ctx context.Context, u *unit, w int, j job) (_ Mutant, open, jumped bool, _ error) {
	site := &u.sites[j.site]
	if site.Fallback {
		res, err := r.rebuilt(ctx, u, w, j)
		return res, false, false, err
	}
	return r.check(ctx, u, j, newResult(site, j.m, Lived), u.bin, r.switchEnv(u, j))
}

func (r *runner) mutate(ctx context.Context, u *unit) ([]Mutant, error) {
	if r.opts.CacheMutants && r.opts.CacheDir != "" {
		r.reuseMutants(ctx, u)
	}
	jobs, results, reused := jobs(u)
	// A result from the cache is reported as the run that made it reported
	// it, a separate build that did not compile included.
	for _, m := range reused {
		r.finished(u, m)
	}
	sc := &schedule{r: r, u: u, jobs: jobs, out: make([]Mutant, len(jobs)), jumped: make([]bool, len(jobs)), reported: make([]bool, len(jobs)), unconfirmed: make([]bool, len(jobs))}
	if err := sc.run(ctx); err != nil {
		return nil, err
	}
	out, reported := sc.out, sc.reported
	for i := range out {
		if reported[i] {
			continue
		}
		if err := r.settle(ctx, u, jobs[i], &out[i], sc.unconfirmed[i] && !sc.jumped[i]); err != nil {
			return nil, err
		}
		r.finished(u, out[i])
	}
	r.explain(ctx, u, jobs, out, results)
	verifyErr := r.verify(ctx, u, jobs, out)
	results = append(results, out...)
	sort.SliceStable(results, func(i, j int) bool { return results[i].ID < results[j].ID })
	nameCoveringTests(u, results)
	return results, verifyErr
}

// nameCoveringTests sets the CoveredBy of every result of u that ran, from
// the tests whose coverage reaches its site.
func nameCoveringTests(u *unit, results []Mutant) {
	siteOf := map[int]int{}
	for s := range u.sites {
		for _, m := range u.sites[s].Mutants {
			siteOf[m.ID] = s
		}
	}
	for k := range results {
		m := &results[k]
		s, ok := siteOf[m.ID]
		if !ok || m.Status == NotCovered || m.Status == NotViable || len(u.covering[s]) == 0 {
			continue
		}
		names := make([]string, len(u.covering[s]))
		for i, t := range u.covering[s] {
			names[i] = u.tests[t]
		}
		slices.Sort(names)
		m.CoveredBy = names
	}
}

// mismatch is a mutant whose outcome in the shared binary differs from its
// outcome when it is compiled on its own.
type mismatch struct {
	File     string
	Line     int
	Shared   Status
	Rebuilt  Status
	Mutation string
	// SharedKilledBy and RebuiltKilledBy name the failing tests of each run.
	SharedKilledBy  []string
	RebuiltKilledBy []string
}

// mismatchError reports the mutants that --verify found disagreeing. The
// shared binary is then not trustworthy for that package, which is a bug in
// gomagi's rewriting.
type mismatchError struct {
	checked    int
	mismatches []mismatch
}

func (e *mismatchError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d verified mutants disagree with a separate build:", len(e.mismatches), e.checked)
	for _, m := range e.mismatches {
		fmt.Fprintf(&b, "\n  %s:%d %s: shared %s%s, rebuilt %s%s", m.File, m.Line, m.Mutation, m.Shared, by(m.SharedKilledBy), m.Rebuilt, by(m.RebuiltKilledBy))
	}
	return b.String()
}

// by names the tests that failed a run, or nothing when none did.
func by(tests []string) string {
	if len(tests) == 0 {
		return ""
	}
	return " by " + strings.Join(tests, ", ")
}

// pick returns the indexes of up to Options.Verify switched jobs, spread
// evenly over jobs.
func (r *runner) pick(u *unit, jobs []job) []int {
	var picks []int
	for i := range jobs {
		if !u.sites[jobs[i].site].Fallback {
			picks = append(picks, i)
		}
	}
	if r.opts.Verify <= 0 {
		return nil
	}
	if len(picks) <= r.opts.Verify {
		return picks
	}
	step := float64(len(picks)) / float64(r.opts.Verify)
	spread := make([]int, r.opts.Verify)
	for k := range spread {
		spread[k] = picks[int(float64(k)*step)]
	}
	return spread
}

// verify compiles up to Options.Verify switched mutants one at a time, spread
// evenly over the package, and compares their outcome with the shared run.
func (r *runner) verify(ctx context.Context, u *unit, jobs []job, shared []Mutant) error {
	picks := r.pick(u, jobs)
	if len(picks) == 0 {
		return nil
	}
	picked := make([]job, len(picks))
	for k, i := range picks {
		picked[k] = jobs[i]
	}
	again, err := r.runEach(ctx, u, picked, r.counted(r.rebuilt))
	if err != nil {
		return err
	}
	var cases []*difference
	for k, i := range picks {
		if !sameOutcome(again[k], shared[i]) {
			cases = append(cases, &difference{j: picked[k], shared: shared[i], rebuilt: again[k]})
		}
	}
	if err := r.runAgain(ctx, u, cases); err != nil {
		return err
	}
	e := &mismatchError{checked: len(picks)}
	for _, c := range cases {
		m := c.shared
		if !c.disagree() {
			r.note(u, "%s:%d %s -> %s: outcome not repeatable (shared %s then %s, rebuilt %s then %s); a test may be flaky",
				m.File, m.Line, m.From, m.To, m.Status, runStatuses(c.sharedAgain), c.rebuilt.Status, runStatuses(c.rebuiltAgain))
			continue
		}
		e.mismatches = append(e.mismatches, mismatch{
			File: m.File, Line: m.Line,
			Shared: m.Status, Rebuilt: c.rebuilt.Status, Mutation: m.From + " -> " + m.To,
			SharedKilledBy: m.KilledBy, RebuiltKilledBy: c.rebuilt.KilledBy,
		})
	}
	r.note(u, "%s: verified %d mutants against separate builds, %d disagree", u.pkg.ImportPath, len(picks), len(e.mismatches))
	if len(e.mismatches) > 0 {
		return e
	}
	return nil
}

// difference is a verified mutant whose shared and separate outcomes
// differ, with the outcomes of each side when run again.
type difference struct {
	j                         job
	shared, rebuilt           Mutant
	sharedAgain, rebuiltAgain []Mutant
}

// disagree reports whether each side repeated its outcome in every run
// again.
func (c *difference) disagree() bool {
	return disagree(c.shared, c.rebuilt, c.sharedAgain, c.rebuiltAgain)
}

// runAgain runs both sides of each difference again, verifyRuns times at
// most, and stops for a difference at the first run that does not repeat
// its side's outcome. A flaky test can kill a mutant in one run and not in
// the next: a test fed random input, as tidwall/gjson's TestRandomData is
// from crypto/rand, gave the same two outcomes on each side twice. A wrong
// rewriting differs every time.
func (r *runner) runAgain(ctx context.Context, u *unit, cases []*difference) error {
	open := cases
	for range verifyRuns {
		if len(open) == 0 {
			return nil
		}
		js := make([]job, 0, len(open))
		for _, c := range open {
			js = append(js, c.j)
		}
		sa, err := r.runEach(ctx, u, js, r.counted(r.alone))
		if err != nil {
			return err
		}
		ra, err := r.runEach(ctx, u, js, r.counted(r.rebuilt))
		if err != nil {
			return err
		}
		var still []*difference
		for n, c := range open {
			c.sharedAgain = append(c.sharedAgain, sa[n])
			c.rebuiltAgain = append(c.rebuiltAgain, ra[n])
			if c.disagree() {
				still = append(still, c)
			}
		}
		open = still
	}
	return nil
}

// alone runs a single switched mutant, outside any group, through its
// covering tests and the whole suite.
func (r *runner) alone(ctx context.Context, u *unit, _ int, j job) (Mutant, error) {
	return r.evaluate(ctx, u, j, newResult(&u.sites[j.site], j.m, Lived), u.bin, r.switchEnv(u, j))
}

// switchEnv is the environment that activates j's mutant in the shared
// binary.
func (r *runner) switchEnv(u *unit, j job) []string {
	env := []string{
		schemata.EnvActive + "=" + strconv.Itoa(j.m.ID),
		schemata.EnvHitLimit + "=" + strconv.FormatInt(hitLimit(u.runs[j.site]), 10),
		schemata.EnvMemoryLimit + "=" + strconv.FormatUint(r.opts.MemoryLimit, 10),
	}
	if len(u.sites[j.site].Loops) > 0 {
		env = append(env, schemata.EnvLoopLimit+"="+strconv.FormatInt(hitLimit(u.loops[j.site]), 10))
	}
	return env
}

// counted returns run with the end of each mutant noted as a mutant that
// finished, so a long row of separate builds does not look stalled.
func (r *runner) counted(run func(context.Context, *unit, int, job) (Mutant, error)) func(context.Context, *unit, int, job) (Mutant, error) {
	return func(ctx context.Context, u *unit, w int, j job) (Mutant, error) {
		m, err := run(ctx, u, w, j)
		r.stall.finished(time.Now())
		return m, err
	}
}

// rebuilt compiles the package with only j's mutant applied and runs it.
func (r *runner) rebuilt(ctx context.Context, u *unit, w int, j job) (Mutant, error) {
	site := &u.sites[j.site]
	res := newResult(site, j.m, Lived)
	res.Rebuilt = true
	bin, viable, err := r.buildSingle(ctx, u, w, site, j.m)
	if err != nil {
		return res, err
	}
	if !viable {
		res.Status = NotViable
		return res, nil
	}
	return r.evaluate(ctx, u, j, res, bin, r.aloneEnv())
}

// evaluate runs the tests that cover j's site against bin, fastest first,
// and the whole suite when they all pass.
func (r *runner) evaluate(ctx context.Context, u *unit, j job, res Mutant, bin string, env []string) (Mutant, error) {
	res, open, jumped, err := r.check(ctx, u, j, res, bin, env)
	if err != nil || !open {
		return res, err
	}
	return r.confirm(ctx, u, j, res, bin, env, jumped)
}

// check runs the tests that cover j's site against bin, fastest first, and
// reports whether the mutant still needs the whole suite. When the covering
// tests still to run take as long as half the suite, they are left to the
// suite, which includes them, and jumped is set. The colliding tests are
// left out when some tests of the package do not collide; settle runs them
// afterwards for the mutants still alive.
func (r *runner) check(ctx context.Context, u *unit, j job, res Mutant, bin string, env []string) (_ Mutant, open, jumped bool, _ error) {
	covering, _ := r.withoutApart(u, j)
	groups := [][]int{covering}
	if !r.opts.Matrix {
		// A test binary runs the tests -test.run selects in source order,
		// so the order by duration needs separate runs. A test that killed
		// another mutant of the line runs first, alone: the mutants of a
		// line mostly fall to the same test.
		groups = promote(batches(covering, u.duration), u.killerOf(j.site, covering), u.duration)
	}
	ran := len(groups)
	if !r.opts.Matrix && u.wholeSuite {
		ran = u.suiteFrom(groups)
	}
	// A test that builds the package with the go command, as a test of a
	// command often does, gets the same sources as bin: the switched ones
	// with the active mutant in its environment, or the one mutant.
	env = append(slices.Clone(env), overlayEnv(bin)...)
	// A batch that passed in a serving process runs again in a process of
	// its own only when no later batch kills the mutant, and every such
	// batch runs in the same one: the mutant then most likely lives, and a
	// process for each batch would pay for starting it each time.
	decided, served, err := r.batches(ctx, u, j, &res, groups[:ran], bin, env, true)
	if err != nil || decided {
		return res, false, false, err
	}
	if decided, _, err := r.batches(ctx, u, j, &res, [][]int{slices.Concat(served...)}, bin, env, false); err != nil || decided {
		return res, false, false, err
	}
	return res, u.suiteFor(j.site) || len(u.starters) > 0, ran < len(groups), nil
}

// batches runs the covering tests of j by groups, in order, until one
// decides the mutant. With provisional set, a pass in a serving process
// counts as a pass, and batches returns the groups that passed so.
func (r *runner) batches(ctx context.Context, u *unit, j job, res *Mutant, groups [][]int, bin string, env []string, provisional bool) (bool, [][]int, error) {
	var served [][]int
	for _, g := range groups {
		if len(g) == 0 {
			continue
		}
		mark := false
		runCtx := ctx
		if provisional {
			runCtx = provisionally(ctx, &mark)
		}
		decided, err := r.covering(runCtx, u, res, g, bin, u.groupHitLimit(env, j.site, g))
		if err != nil {
			return false, nil, err
		}
		if decided && res.Status == Killed {
			u.noteKiller(j.site, res.KilledBy)
		}
		if decided {
			return true, nil, nil
		}
		if mark {
			served = append(served, g)
		}
	}
	return false, served, nil
}

// covering runs the tests g against bin and reports whether that decided
// the mutant. Tests that each pass alone can still fail together without a
// mutant, when one leaves state another rejects and the test that would
// repair it is not selected. A kill by such a selection would be the
// selection's, so g then runs one test at a time, unless the kill stands by
// the failing test run alone.
func (r *runner) covering(ctx context.Context, u *unit, res *Mutant, g []int, bin string, env []string) (bool, error) {
	selected, budget := u.names(g)
	release := r.hold(u.exclusive(g))
	run, last, err := r.mutantRunLast(ctx, u, gotool.Run{
		Bin: bin, Dir: u.pkg.Dir, Env: env, Timeout: u.limit(bin, budget), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		// --matrix runs every covering test, to see which kill.
		Args:     gotool.Selection{Only: selected, FailFast: !r.opts.Matrix}.Args(),
		Resident: residentTests(r.opts.Matrix, u, g),
	}, r.parts(u, g), job{site: -1, m: mutant.Mutant{ID: res.ID}})
	release()
	if err != nil {
		return false, err
	}
	before := *res
	if !outcome(res, run) {
		return false, nil
	}
	if res.Status == Killed && (len(g) == 1 || r.killedAlone(run, last)) {
		u.noteKilledAlone(res.ID)
		return true, nil
	}
	if res.Status != Killed {
		return true, nil
	}
	if ok, err := r.killedTogether(ctx, u, g, run); err != nil || ok {
		return true, err
	}
	*res = before
	var killedBy []string
	for _, i := range g {
		decided, err := r.covering(ctx, u, res, []int{i}, bin, env)
		if err != nil {
			return false, err
		}
		if !decided {
			continue
		}
		if !r.opts.Matrix || res.Status != Killed {
			return true, nil
		}
		killedBy = append(killedBy, res.KilledBy...)
	}
	if len(killedBy) > 0 {
		res.KilledBy = killedBy
		return true, nil
	}
	return false, nil
}

// killedTogether reports whether the kill of run, which ran the tests g
// together, stands without running each alone: the tests pass together
// without a mutant. A mutant that ends the process, as one that panics
// does, ends it in the first test that reaches it. --matrix names every
// test that kills, so there each test runs alone.
func (r *runner) killedTogether(ctx context.Context, u *unit, g []int, run gotool.Result) (bool, error) {
	if r.opts.Matrix && run.ExitCode != failExit {
		return false, nil
	}
	return r.passTogether(ctx, u, g)
}

// failExit is the status of a test binary whose tests ran to the end and
// failed.
const failExit = 1

// killedAlone reports whether run, whose arguments were last, is a kill by
// one test run alone. Every covering test passes alone without a mutant,
// so no other test took part in the kill. --matrix still runs the tests one
// at a time, to name every test that kills.
func (r *runner) killedAlone(run gotool.Result, last []string) bool {
	return !r.opts.Matrix && len(run.Failed) == 1 && slices.Equal(last, gotool.Selection{Only: run.Failed}.Args())
}

// passTogether reports whether the tests g pass in one process without a
// mutant, running them once per package and selection.
func (r *runner) passTogether(ctx context.Context, u *unit, g []int) (bool, error) {
	names, took := u.names(g)
	key := strings.Join(names, "\n")
	u.togetherMu.Lock()
	ok, known := u.together[key]
	u.togetherMu.Unlock()
	if known {
		return ok, nil
	}
	release := r.hold(u.exclusive(g))
	run, err := r.execute(ctx, u, gotool.Run{
		Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Timeout: u.limit(u.bin, took), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		Args: gotool.Selection{Only: names}.Args(),
	}, r.parts(u, g), 0)
	release()
	if err != nil {
		return false, err
	}
	u.togetherMu.Lock()
	defer u.togetherMu.Unlock()
	if u.together == nil {
		u.together = map[string]bool{}
	}
	u.together[key] = run.Passed
	return run.Passed, nil
}

// confirm runs the whole suite against bin for a mutant the covering tests
// let live, covering tests included and in source order, as it passed
// without a mutant: a test that reads what a covering test left behind sees
// the mutant's effect only after that test ran. jumped tells that check left
// covering tests to the suite, whose kill then need not be the suite's own.
// A mutant of the shared binary that the recorder never noted keeps res
// without the run.
func (r *runner) confirm(ctx context.Context, u *unit, j job, res Mutant, bin string, env []string, jumped bool) (Mutant, error) {
	_, skip := r.withoutApart(u, j)
	if bin == u.bin && len(skip) == 0 {
		// The suite the recorder ran is this one, and until an operator
		// gives another value a mutant runs as the original does: the
		// suite passes with it as it passed without it.
		unchanged, err := r.unchangedSurvivor(ctx, u, j)
		if err != nil {
			return res, err
		}
		if unchanged {
			r.unchanged.Add(1)
			res.Effect = EffectNone
			return res, nil
		}
		if u.recorded {
			res.Effect = reachedEffect(res.Kind)
		}
	}
	suite, err := r.suite(ctx, u, j, bin, append(slices.Clone(env), overlayEnv(bin)...), skip)
	if err != nil {
		return res, err
	}
	if outcome(&res, suite) {
		res.SuiteOnly = !jumped || (res.Status == Killed && !u.anyCovers(j.site, res.KilledBy))
	}
	return res, nil
}

// schedule runs the mutants of one package on the workers from one queue:
// each job through its covering tests first, then, for a mutant those tests
// let live, the whole suite as a task of its own that goes back to the
// queue, so a slow suite never holds the other workers back. Every run has
// exactly one mutant active: two mutants active at once can hide each
// other's effect, and a passing run would then let both live.
type schedule struct {
	r      *runner
	u      *unit
	jobs   []job
	out    []Mutant
	jumped []bool
	// unconfirmed marks the jobs whose suite run is left to settle.
	unconfirmed []bool
	reported    []bool

	queue   chan task
	pending sync.WaitGroup
	mu      sync.Mutex
	err     error
}

// task is a job's run through its covering tests, or with suite set, its
// run of the whole suite.
type task struct {
	job   int
	suite bool
}

func (s *schedule) run(ctx context.Context) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	// Every job queues at most its whole-suite run after its own.
	s.queue = make(chan task, 2*len(s.jobs)+1)
	s.pending.Add(len(s.jobs))
	for i := range s.jobs {
		s.queue <- task{job: i}
	}
	var workers sync.WaitGroup
	// The pool bounds what runs; runs whose tests mostly wait take a part of
	// a worker each, so there are enough goroutines for share of them on
	// every worker.
	for w := range min(s.r.runners(), max(len(s.jobs), 1)) {
		workers.Go(func() {
			for t := range s.queue {
				if err := s.do(ctx, w, t); err != nil {
					s.fail(err)
					cancel()
				}
				s.pending.Done()
			}
		})
	}
	s.pending.Wait()
	close(s.queue)
	workers.Wait()
	return s.err
}

// report tells the observer the outcome of job i once nothing can change
// it: a mutant that lived and has colliding tests left to pass is reported
// after those ran.
func (s *schedule) report(i int) {
	if s.settles(i) {
		return
	}
	s.reported[i] = true
	s.r.finished(s.u, s.out[i])
}

func (s *schedule) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
	}
}

func (s *schedule) do(ctx context.Context, w int, t task) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	i := t.job
	if t.suite {
		r, u := s.r, s.u
		res, err := r.confirm(ctx, u, s.jobs[i], s.out[i], u.bin, r.switchEnv(u, s.jobs[i]), s.jumped[i])
		s.out[i] = res
		if err == nil {
			s.report(i)
		}
		return err
	}
	res, open, jumped, err := s.r.first(ctx, s.u, w, s.jobs[i])
	if err != nil {
		return err
	}
	s.out[i], s.jumped[i] = res, jumped
	if open && s.settles(i) {
		// The run that settles the mutant holds every test of the suite
		// run that would go first, so that run is left out.
		s.unconfirmed[i], open = true, false
	}
	if !open {
		s.report(i)
	}
	if open {
		s.pending.Add(1)
		s.queue <- task{job: i, suite: true}
	}
	return nil
}

// settles reports whether settle runs for job i as it stands: its mutant
// lived and has colliding tests left to pass.
func (s *schedule) settles(i int) bool {
	return s.out[i].Status == Lived && len(s.r.apartFor(s.u, s.jobs[i])) > 0
}

// withoutApart returns the tests that cover j's site and the tests the
// suite skips, leaving out the colliding tests that settle runs later.
func (r *runner) withoutApart(u *unit, j job) ([]int, []string) {
	covering := u.covering[j.site]
	if r.opts.Matrix || len(u.apart) == 0 {
		return covering, nil
	}
	skip, _ := u.names(u.apart)
	return slices.DeleteFunc(slices.Clone(covering), func(i int) bool { return slices.Contains(u.apart, i) }), skip
}

// suite runs the whole suite against bin, with j's mutant active,
// but the skipped tests, stopping at the first failure. With no test
// skipped, a colliding test is among those that run, and the run waits for
// the other runs of the package.
func (r *runner) suite(ctx context.Context, u *unit, j job, bin string, env, skip []string) (gotool.Result, error) {
	run, indexes := r.suiteRun(u, bin, env, skip, u.suiteFor(j.site))
	release := r.hold(u.exclusive(indexes))
	defer release()
	return r.mutantRun(ctx, u, run, r.parts(u, nil), j)
}

// suiteFor reports whether a survivor at site runs the whole suite: where
// every survivor of the package does, and at a site that only the suite
// reaches, which no selection of tests is known to reach.
func (u *unit) suiteFor(site int) bool {
	return u.wholeSuite || u.suiteOnlySite(site)
}

// suiteOnlySite reports whether only the suite reaches site. A site the
// suite reached first and a test was later found to reach alone, through a
// command it builds, is not one.
func (u *unit) suiteOnlySite(site int) bool {
	return site < len(u.reach) && u.reach[site] && len(u.covering[site]) == 0
}

// suiteRun returns the run of the whole suite against bin but the skipped
// tests, or with whole false of the tests that start a process where some
// do, stopping at the first failure, and the tests it holds the gate of
// the package for: none when the colliding tests are skipped, every one
// otherwise.
func (r *runner) suiteRun(u *unit, bin string, env, skip []string, whole bool) (gotool.Run, []int) {
	if !whole && len(u.starters) > 0 {
		names, took := u.names(u.starters)
		return gotool.Run{
			Bin: bin, Dir: u.pkg.Dir, Env: env, Timeout: u.limit(bin, took), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
			Args: gotool.Selection{Only: names, Skip: skip, FailFast: true}.Args(),
		}, u.starters
	}
	indexes := []int(nil)
	if skip != nil {
		indexes = []int{}
	}
	return gotool.Run{
		Bin: bin, Dir: u.pkg.Dir, Env: env, Timeout: u.limit(bin, u.full), Memory: r.opts.MemoryLimit, TempRoot: r.tests,
		Args: gotool.Selection{Skip: skip, FailFast: true}.Args(),
	}, indexes
}

// runEach runs each of jobs with run on the workers, then settles the
// outcomes.
func (r *runner) runEach(ctx context.Context, u *unit, jobs []job, run func(context.Context, *unit, int, job) (Mutant, error)) ([]Mutant, error) {
	out := make([]Mutant, len(jobs))
	err := parallel(ctx, r.opts.Workers, len(jobs), func(w, i int) error {
		res, err := run(ctx, u, w, jobs[i])
		out[i] = res
		return err
	})
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := r.settle(ctx, u, jobs[i], &out[i], false); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// apartFor returns the colliding tests that evaluate left out and j's
// mutant still has to pass: all of them where the whole suite checks a
// survivor, and otherwise those that cover its site or start a process
// that runs the package, whose profile says nothing of what that runs.
func (r *runner) apartFor(u *unit, j job) []int {
	if r.opts.Matrix || len(u.apart) == 0 {
		return nil
	}
	if u.suiteFor(j.site) {
		return u.apart
	}
	return slices.DeleteFunc(slices.Clone(u.apart), func(i int) bool {
		return !slices.Contains(u.covering[j.site], i) && !slices.Contains(u.starters, i)
	})
}

// settle runs again, one mutant at a time after every other run of the
// package, a mutant the other tests let live while evaluate left colliding
// tests out: the whole suite, or with --covering-only every covering test,
// in one process. Running only the colliding tests would miss a kill in
// which one of them reads what another test left behind. A separately
// compiled mutant is compiled again on worker 0, which no other run uses by
// then.
//
// first tells that this is the first run of the suite for the mutant, whose
// covering tests but the colliding ones all ran before: what it decides
// then is the suite's, unless a colliding test that covers the mutant
// killed it.
func (r *runner) settle(ctx context.Context, u *unit, j job, res *Mutant, first bool) error {
	if res.Status != Lived || len(r.apartFor(u, j)) == 0 {
		return nil
	}
	bin, env := u.bin, r.switchEnv(u, j)
	if res.Rebuilt {
		built, viable, err := r.buildSingle(ctx, u, 0, &u.sites[j.site], j.m)
		if err != nil {
			return err
		}
		if !viable {
			res.Status = NotViable
			return nil
		}
		bin, env = built, r.aloneEnv()
	}
	env = append(env, overlayEnv(bin)...)
	whole, _ := r.suiteRun(u, bin, env, nil, u.suiteFor(j.site))
	if !u.suiteFor(j.site) {
		tests := slices.Clone(u.covering[j.site])
		for _, i := range u.starters {
			if !slices.Contains(tests, i) {
				tests = append(tests, i)
			}
		}
		names, took := u.names(tests)
		whole.Timeout, whole.Args = u.limit(bin, took), gotool.Selection{Only: names, FailFast: true}.Args()
	}
	release := r.hold(true)
	run, err := r.mutantRun(ctx, u, whole, share, j)
	release()
	if err != nil {
		return err
	}
	if outcome(res, run) {
		res.SuiteOnly = res.Status == Killed && !u.anyCovers(j.site, res.KilledBy)
		if first && res.Status == Killed && !u.apartCovers(j.site, res.KilledBy) {
			res.SuiteOnly = true
		}
	}
	return nil
}

// apartCovers reports whether one of the named tests is a colliding test
// set apart that covers site.
func (u *unit) apartCovers(site int, names []string) bool {
	return slices.ContainsFunc(u.apart, func(i int) bool {
		return slices.Contains(names, u.tests[i]) && slices.Contains(u.covering[site], i)
	})
}

// promote moves killer from its batch into a run of its own before the
// first batch, when it takes less time than the batches before its own: a
// kill there saves them, and a miss costs no more than they would.
func promote(groups [][]int, killer int, duration []time.Duration) [][]int {
	if killer < 0 {
		return groups
	}
	var before time.Duration
	for b, g := range groups {
		if !slices.Contains(g, killer) {
			for _, i := range g {
				before += duration[i]
			}
			continue
		}
		if b == 0 || duration[killer] >= before {
			return groups
		}
		rest := slices.DeleteFunc(slices.Clone(g), func(i int) bool { return i == killer })
		out := append([][]int{{killer}}, groups[:b]...)
		if len(rest) > 0 {
			out = append(out, rest)
		}
		return append(out, groups[b+1:]...)
	}
	return groups
}

// killerOf returns the test of covering that last killed a mutant on the
// line of site, or else in its function, or -1.
func (u *unit) killerOf(site int, covering []int) int {
	if site < 0 {
		return -1
	}
	u.killersMu.Lock()
	defer u.killersMu.Unlock()
	for _, key := range []string{lineKey(u.sites[site]), funcKey(u.sites[site])} {
		if k, ok := u.killers[key]; ok && slices.Contains(covering, k) {
			return k
		}
	}
	return -1
}

// noteKiller records the first test of killedBy as the killer of the line
// and the function of site.
func (u *unit) noteKiller(site int, killedBy []string) {
	if site < 0 || len(killedBy) == 0 {
		return
	}
	k := slices.Index(u.tests, killedBy[0])
	if k < 0 {
		return
	}
	u.killersMu.Lock()
	defer u.killersMu.Unlock()
	if u.killers == nil {
		u.killers = map[string]int{}
	}
	u.killers[lineKey(u.sites[site])] = k
	u.killers[funcKey(u.sites[site])] = k
}

// lineKey names the line of s, and funcKey the function that holds it.
func lineKey(s mutant.Site) string { return s.File + ":" + strconv.Itoa(s.Line) }

func funcKey(s mutant.Site) string { return s.File + "@" + strconv.Itoa(s.Func[0]) }

// suiteFrom returns the index of the last of groups whose run, with the
// runs after it, takes at least half as long as the whole suite; the suite
// runs from there instead. It returns len(groups) when no such group exists.
func (u *unit) suiteFrom(groups [][]int) int {
	var rest time.Duration
	for k, g := range slices.Backward(groups) {
		_, took := u.names(g)
		rest += took
		if 2*rest >= u.full {
			return k
		}
	}
	return len(groups)
}

// anyCovers reports whether one of the named tests covers site.
func (u *unit) anyCovers(site int, names []string) bool {
	for _, i := range u.covering[site] {
		if slices.Contains(names, u.tests[i]) {
			return true
		}
	}
	return false
}

// names returns the names of the tests at indexes and the time they took
// together without a mutant.
func (u *unit) names(indexes []int) ([]string, time.Duration) {
	names := make([]string, len(indexes))
	var took time.Duration
	for k, t := range indexes {
		names[k] = u.tests[t]
		took += u.duration[t]
	}
	return names, took
}

// batches splits tests, ordered fastest first, into runs whose time roughly
// doubles: the fastest test alone, then tests until a run takes as long as
// every run before it. A mutant a fast test kills never waits for the slow
// tests, and a mutant that lives costs only a few more processes.
func batches(tests []int, duration []time.Duration) [][]int {
	var out [][]int
	var spent time.Duration
	for start := 0; start < len(tests); {
		end := start + 1
		took := duration[tests[start]]
		for end < len(tests) && took < spent {
			took += duration[tests[end]]
			end++
		}
		out = append(out, tests[start:end])
		spent += took
		start = end
	}
	return out
}

// sameOutcome reports whether two runs of one mutant agree: the same
// status, or both detected. A mutant that loops is stopped by whichever
// guard trips first, and the guards differ: the shared binary counts the
// mutant's runs, while a separate build runs on until a test's own deadline
// fails it, its memory limit or its clock, which allows for the start of a
// new executable. What --verify checks is that switching keeps a mutant's
// effect, which a lived mutant on one side and a detected one on the other
// would deny.
func sameOutcome(a, b Mutant) bool {
	return a.Status == b.Status || (detected(a) && detected(b))
}

// disagree reports whether the shared binary and a separate build give
// different outcomes for one mutant that each of them repeats in every run
// again.
func disagree(shared, rebuilt Mutant, sharedAgain, rebuiltAgain []Mutant) bool {
	if sameOutcome(shared, rebuilt) {
		return false
	}
	for _, m := range sharedAgain {
		if !sameOutcome(shared, m) {
			return false
		}
	}
	for _, m := range rebuiltAgain {
		if !sameOutcome(rebuilt, m) {
			return false
		}
	}
	return true
}

// verifyRuns is how many times each side of a verified mutant whose
// outcomes differ runs again at most; runs stop at the first that does not
// repeat its side's outcome.
const verifyRuns = 4

// runStatuses joins the statuses of runs with commas.
func runStatuses(runs []Mutant) string {
	names := make([]string, len(runs))
	for i, m := range runs {
		names[i] = string(m.Status)
	}
	return strings.Join(names, ", ")
}

func detected(m Mutant) bool {
	return m.Status == Killed || m.Status == TimedOut
}

// outcome records a run that ended the mutant and reports whether it did.
func outcome(res *Mutant, run gotool.Result) bool {
	switch {
	case run.ExitCode == schemata.ExitEndless:
		// The binary stopped itself: the mutant ran far more often than its
		// site runs without it.
		res.Status = TimedOut
	case run.ExitCode == schemata.ExitMemory:
		res.Status = Killed
		res.OutOfMemory = true
	case run.OutOfMemory:
		res.Status = Killed
		res.OutOfMemory = true
	case run.TimedOut:
		res.Status = TimedOut
	case !run.Passed:
		res.Status = Killed
		res.KilledBy = run.Failed
	default:
		return false
	}
	return true
}

// Endless-loop detection inside the test binary: a mutant may run hitFactor
// times as often as its site runs without it, and at least minHits times.
const (
	hitFactor = 100
	minHits   = 1_000_000
)

func hitLimit(runs int64) int64 {
	return max(runs*hitFactor, minHits)
}

// retryFactor multiplies the time limit of a run that hit it once.
const retryFactor = 4

// endlessRetryFactor multiplies the run count of a run that the count
// stopped as an endless loop. A mutant can make its line run far more often
// and still end: tidwall/pretty's break -> continue in a backslash scan runs
// eleven million times over the suite and ends in a quarter of a second. An
// endless loop reaches the higher count too, within about a tenth of a
// second; a higher factor would let one that allocates as it loops hold
// gigabytes first.
const endlessRetryFactor = 10

// execute starts one test process of u and counts it. With the cache on,
// the process logs what its tests read, and u adds that to its inputs.
func (u *unit) execute(ctx context.Context, run gotool.Run, parts, mutant int) (gotool.Result, error) {
	if parts <= 0 {
		parts = share
	}
	if err := u.acquire(ctx, parts); err != nil {
		return gotool.Result{}, err
	}
	defer u.pool.release(parts)
	what := "tests without a mutant"
	if mutant != 0 {
		what = "tests of mutant " + strconv.Itoa(mutant)
	}
	defer u.track(what)()
	return u.launch(ctx, run, mutant)
}

// acquire takes parts of the pool for u, noting the wait for the stall
// note.
func (u *unit) acquire(ctx context.Context, parts int) error {
	defer u.track("waiting for a worker")()
	return u.pool.acquire(ctx, u.rank, parts)
}

// track records that u started what, for the stall note, and returns the
// function that records its end. A unit without a stall or a package, as
// the tests build by hand, records nothing.
func (u *unit) track(what string) func() {
	if u.stall == nil || u.pkg == nil {
		return func() {}
	}
	key := u.stall.begin(u.pkg.ImportPath, what, time.Now())
	return func() { u.stall.end(key) }
}

// launch starts one test process of u, as execute does, once the caller
// holds its part of the pool.
func (u *unit) launch(ctx context.Context, run gotool.Run, mutant int) (gotool.Result, error) {
	if run.Resident != nil && u.serving && run.Bin == u.bin && mutant != 0 {
		if res, decided, err := u.residentRun(ctx, run, mutant); err != nil || decided {
			return res, err
		}
	}
	n := u.starts.Add(1)
	if !u.logInputs {
		return gotool.Execute(ctx, run)
	}
	run.TestLog = filepath.Join(u.work, "testlog-"+strconv.FormatInt(n, 10))
	res, err := gotool.Execute(ctx, run)
	log, logErr := gotool.ReadTestLog(run.TestLog, run.Dir)
	_ = os.Remove(run.TestLog) //nolint:errcheck // the work directory is removed at the end anyway.
	u.inputsMu.Lock()
	defer u.inputsMu.Unlock()
	switch {
	case logErr == nil:
		u.inputs.add(log, u.pkg.ModuleDir)
	case err != nil || stopped(res):
		// One gomagi stopped for its time or memory never flushed its log,
		// and its outcome comes from the mutant's own behavior.
	case res.ExitCode != 0:
		// One the mutant made crash, as a panic does, failed by the
		// mutant's own behavior too: until the mutated code ran, its tests
		// read what they read without the mutant, which the inputs hold.
		// One that crashed without a mutant, as tests that depend on the
		// order they run in do when only some of them run, read nothing
		// the run of the whole suite without a mutant did not log.
	case mutant != 0:
		// The process ended on its own without a log, as one whose test
		// panics does: what the mutant made it read is unknown, so the
		// mutant runs again rather than come from the cache.
		u.again = append(u.again, mutant)
	default:
		u.inputsLost = true
	}
	return res, err
}

// servedLog takes what the tests of a served run read, from the log it
// wrote at log, into u's inputs. A run that ended its process before it
// wrote the log, as a panic does, leaves what mutant made its tests read
// unknown, so the mutant runs again rather than come from the cache.
func (u *unit) servedLog(log string, mutant int) {
	got, err := gotool.ReadServedLog(log, u.pkg.Dir)
	_ = os.Remove(log) //nolint:errcheck // the work directory is removed at the end anyway.
	u.inputsMu.Lock()
	defer u.inputsMu.Unlock()
	if err == nil {
		got.Getenv = slices.DeleteFunc(got.Getenv, func(name string) bool { return strings.HasPrefix(name, schemata.EnvFlush) })
		u.inputs.add(got, u.pkg.ModuleDir)
		return
	}
	u.again = append(u.again, mutant)
}

// stopped reports whether gomagi, or the mutant guard inside the test
// binary, ended the run for its time or memory.
func stopped(res gotool.Result) bool {
	return res.TimedOut || res.OutOfMemory || res.ExitCode == schemata.ExitEndless || res.ExitCode == schemata.ExitMemory
}

// build compiles one test binary of u and counts it. Once mutants run, it
// first moves the Go files they wrote into the package directory.
func (u *unit) build(ctx context.Context, o gotool.BuildOptions) error {
	if err := u.acquire(ctx, share); err != nil {
		return err
	}
	defer u.pool.release(share)
	u.builds.Add(1)
	if u.guard != nil {
		moved := u.track("moving the Go files mutants wrote")
		err := u.guard.evict()
		moved()
		if err != nil {
			return err
		}
	}
	defer u.track("build")()
	return gotool.BuildTest(ctx, o)
}

// execute runs a test binary under a computed time limit. The limit comes
// from runs without a mutant on a quieter machine than the one the mutants
// share, so a run that hits it runs once more with retryFactor times the
// time before it counts as timed out. A mutant that loops stops itself by
// its run count instead; one that blocks waits out both runs.
func (r *runner) execute(ctx context.Context, u *unit, run gotool.Run, parts, mutant int) (gotool.Result, error) {
	if mutant != 0 {
		defer u.charge(run, mutant, time.Now())
	}
	run = u.withoutBroken(run)
	if r.opts.noWatch {
		run.Memory = 0
	}
	res, err := u.execute(ctx, run, parts, mutant)
	if err == nil && res.ExitCode == schemata.ExitEndless {
		return r.endlessAgain(ctx, u, run, res, parts, mutant)
	}
	if err != nil || !res.TimedOut {
		return res, err
	}
	if !r.slowedByLoad(res, run.Timeout) {
		r.blocked.Add(1)
		return res, nil
	}
	run.Timeout = u.retryLimit(run)
	r.retried.Add(1)
	res, err = u.execute(ctx, run, parts, mutant)
	if err == nil && !res.TimedOut {
		r.retriedInTime.Add(1)
	}
	return res, err
}

// loadShare is the share of its time limit a run's processes must have
// waited for a processor for a busy machine to have slowed it down.
const loadShare = 10

// slowedByLoad reports whether the run res, which hit the time limit, may
// have been slowed down by a busy machine, which the second run's longer
// limit is for. It was not when its processes waited for a processor less
// than a tenth of the limit, as those of a run that blocked do, or when
// they ran on processors for the whole limit or longer, as those of a run
// that spins do, though spinning threads that outnumber their processors
// wait as well: more time ends neither. Where gomagi cannot tell, a run may
// always have been.
func slowedByLoad(res gotool.Result, limit time.Duration) bool {
	if !res.WaitedKnown {
		return true
	}
	return res.Waited*loadShare >= limit && res.Ran < limit
}

// retryLimit is the time limit of the second run of run, which hit its
// limit: retryFactor times it, less the allowance for the first start of a
// binary compiled for one mutant, which the first run already spent. That
// allowance would otherwise grow to forty seconds for a mutant that blocks.
func (u *unit) retryLimit(run gotool.Run) time.Duration {
	limit := run.Timeout
	if run.Bin != u.bin && limit > freshSlack {
		limit -= freshSlack - slack
	}
	return limit * retryFactor
}

// endlessAgain runs run, whose run res the count stopped as an endless
// loop, once more with endlessRetryFactor times the count. The second run's
// outcome stands only when the run ends on its own; one that a guard or the
// clock stops is the endless loop it looked like, whichever guard trips
// first, as one that allocates as it loops may reach the memory limit
// before the higher count.
func (r *runner) endlessAgain(ctx context.Context, u *unit, run gotool.Run, res gotool.Result, parts, mutant int) (gotool.Result, error) {
	r.endless.Add(1)
	higher := run
	higher.Env = raiseHitLimit(run.Env, endlessRetryFactor)
	again, err := u.execute(ctx, higher, parts, mutant)
	if err != nil {
		return again, err
	}
	if !stopped(again) {
		r.endlessFinished.Add(1)
		return again, nil
	}
	return res, nil
}

// executeLonger is execute for a run whose tests already ran past its time
// limit and finished within retryFactor times it: it starts with the longer
// limit, as execute's second run would, without first waiting out the
// shorter one. A run the count stops within the shorter limit runs again
// with a higher count, as in execute; one it stops later stands, as the
// second run of execute does.
func (r *runner) executeLonger(ctx context.Context, u *unit, run gotool.Run, parts, mutant int) (gotool.Result, error) {
	if mutant != 0 {
		defer u.charge(run, mutant, time.Now())
	}
	run = u.withoutBroken(run)
	longer := run
	longer.Timeout *= retryFactor
	res, err := u.execute(ctx, longer, parts, mutant)
	if err == nil && res.ExitCode == schemata.ExitEndless && res.Elapsed <= run.Timeout {
		return r.endlessAgain(ctx, u, run, res, parts, mutant)
	}
	return res, err
}

// testRun is how many times a test, run alone, ran a site.
type testRun struct {
	test        int
	runs, loops int64
}

// groupHitLimit returns env with the counts that stop the mutant of site
// as an endless loop set from the tests g, instead of from the whole suite,
// when that is lower: a test that runs the site a million times would
// otherwise let a mutant spin a hundred million times in a run of tests
// that run it ten. So with the loops of the site's function. A limit env
// raised from the suite's stays raised by the same factor.
func (u *unit) groupHitLimit(env []string, site int, g []int) []string {
	if site < 0 || site >= len(u.testRuns) {
		return env
	}
	var runs, loops int64
	for _, tr := range u.testRuns[site] {
		if slices.Contains(g, tr.test) {
			runs += tr.runs
			loops += tr.loops
		}
	}
	env = lowerLimit(env, schemata.EnvHitLimit, runs, u.runs[site])
	if site < len(u.loops) {
		env = lowerLimit(env, schemata.EnvLoopLimit, loops, u.loops[site])
	}
	return env
}

// lowerLimit returns env with the count of key, set from the suite's
// count suite, set from count instead when that is lower and count is
// known, keeping the factor a raised count holds.
func lowerLimit(env []string, key string, count, suite int64) []string {
	base := hitLimit(suite)
	for i, kv := range env {
		v, ok := strings.CutPrefix(kv, key+"=")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 || count == 0 {
			return env
		}
		if limit := hitLimit(count) * max(n/base, 1); limit < n {
			out := slices.Clone(env)
			out[i] = key + "=" + strconv.FormatInt(limit, 10)
			return out
		}
		return env
	}
	return env
}

// raiseHitLimit returns env with the counts that stop a mutant as an
// endless loop multiplied by factor.
func raiseHitLimit(env []string, factor int64) []string {
	out := slices.Clone(env)
	for i, kv := range out {
		for _, key := range []string{schemata.EnvHitLimit, schemata.EnvLoopLimit} {
			if v, ok := strings.CutPrefix(kv, key+"="); ok {
				if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
					out[i] = key + "=" + strconv.FormatInt(n*factor, 10)
				}
			}
		}
	}
	return out
}

// limit is the time a run of bin may take when the same tests took d
// without a mutant.
func (u *unit) limit(bin string, d time.Duration) time.Duration {
	if bin != u.bin {
		return d*timeoutFactor + freshSlack
	}
	return d*timeoutFactor + slack
}

// overlayEnv returns the environment that hands the overlay bin was built
// with, kept beside it, to the go commands its tests start; none when bin
// was built from the sources as they are.
func overlayEnv(bin string) []string {
	path := filepath.Join(filepath.Dir(bin), overlayName)
	if _, err := os.Stat(path); err != nil {
		return nil
	}
	return []string{gotool.OverlayEnv(path)}
}

// overlayName is the overlay file beside the binary built with it.
const overlayName = "overlay.json"

// aloneEnv is the environment of a binary compiled for one mutant: the
// memory its guard lets it hold.
func (r *runner) aloneEnv() []string {
	return []string{schemata.EnvMemoryLimit + "=" + strconv.FormatUint(r.opts.MemoryLimit, 10)}
}

// buildSingle compiles the package with only m applied, on worker w's own
// output path. It reports false when the mutant does not compile.
func (r *runner) buildSingle(ctx context.Context, u *unit, w int, site *mutant.Site, m mutant.Mutant) (string, bool, error) {
	dir := filepath.Join(u.work, "w"+strconv.Itoa(w))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", false, fmt.Errorf("create worker directory: %w", err)
	}
	// The binary has no runtime of the shared one to watch its memory.
	applied, err := schemata.WithGuard(mutant.Apply(u.pkg.Sources[site.File], site, m))
	if err != nil {
		return "", false, err
	}
	src := filepath.Join(dir, filepath.Base(site.File))
	if err := os.WriteFile(src, applied, 0o600); err != nil {
		return "", false, fmt.Errorf("write mutant source: %w", err)
	}
	overlayFile := filepath.Join(dir, overlayName)
	if err := gotool.WriteOverlay(overlayFile, gotool.Overlay{site.File: src}); err != nil {
		return "", false, err
	}
	bin := gotool.TestBinary(dir, u.pkg.ImportPath)
	err = u.build(ctx, gotool.BuildOptions{ModuleDir: u.pkg.ModuleDir, ImportPath: u.pkg.ImportPath, Output: bin, OverlayFile: overlayFile, Tags: r.opts.Tags})
	if _, failed := errors.AsType[*gotool.BuildError](err); failed {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return bin, true, nil
}

func newResult(site *mutant.Site, m mutant.Mutant, status Status) Mutant {
	from, to := site.Change(m)
	res := Mutant{
		ID: m.ID, Kind: m.Kind, File: site.File, Line: site.Line, Column: site.Column,
		From: from, To: to, Status: status, Rebuilt: site.Fallback, Critical: site.Critical,
	}
	if site.Text != "" {
		res.EndLine, res.EndColumn = site.EndLine, site.EndColumn
	}
	return res
}

// parallel calls fn(worker, i) for i in [0, n) on up to workers goroutines and
// returns the first error.
func parallel(ctx context.Context, workers, n int, fn func(w, i int) error) error {
	next := make(chan int)
	errs := make(chan error, workers)
	var wg sync.WaitGroup
	for w := range min(workers, n) {
		wg.Go(func() {
			for i := range next {
				if err := fn(w, i); err != nil {
					errs <- err
					return
				}
			}
		})
	}
	var err error
feed:
	for i := range n {
		select {
		case next <- i:
		case err = <-errs:
			break feed
		case <-ctx.Done():
			err = ctx.Err()
			break feed
		}
	}
	close(next)
	wg.Wait()
	close(errs)
	if err == nil {
		err = <-errs
	}
	return err
}

// lineStarts returns, for each source, the byte offset where each line begins.
func lineStarts(sources map[string][]byte) map[string][]int {
	out := make(map[string][]int, len(sources))
	for path, src := range sources {
		starts := []int{0}
		for i, c := range src {
			if c == '\n' {
				starts = append(starts, i+1)
			}
		}
		out[path] = starts
	}
	return out
}

// lineAt returns the 1-based line holding offset.
func lineAt(starts []int, offset int) int {
	return sort.Search(len(starts), func(i int) bool { return starts[i] > offset })
}
