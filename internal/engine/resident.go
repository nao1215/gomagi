package engine

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/schemata"
)

// residents keeps the test binaries of a package that serve runs, so a run
// of a few milliseconds does not pay for starting a process and
// initializing the package. Only a run that a test fails is decided there:
// the failing test then runs once more in the same process without a
// mutant, and passes, or the process is closed and the run starts a fresh
// one. A run whose tests all pass starts a fresh process too, so a test
// that passed because an earlier run left state behind, such as a
// sync.Once that ran without the mutant, never lets a mutant live.
type residents struct {
	mu   sync.Mutex
	idle []*resident
	// start is the run that starts a serving binary; empty when the
	// package cannot serve or serving stopped paying off.
	start gotool.Run
	// empty is what starting the binary without running a test costs, and
	// longest the longest run worth serving.
	empty   time.Duration
	longest time.Duration
	// tried counts the runs served so far, and saved the time they saved
	// against a process of their own each, less the time spent serving the
	// runs that a process of their own then decided.
	tried int
	saved time.Duration
	// errs holds what starting or ending a serving process returned.
	errs []error
	// died holds the mutants whose run ended a serving process undecided:
	// a run of theirs ends it again, so they run in processes of their own.
	// failedIn holds, until the run that ended it reads them, the tests
	// that process reported failing as it ended.
	died     map[int]bool
	failedIn map[int][]string
	// logs, when set, names the directory where each served run logs what
	// its tests read, and logged gets the log once the run ended, with the
	// mutant it ran; logsMade counts the logs.
	logs     string
	logged   func(log string, mutant int)
	logsMade int
	// init holds the mutants whose sites run before any test does, which
	// never run served; set before the first run and only read after.
	init map[int]bool
	// leavers names the functions of the test files that leave a package
	// variable changed. A test that is one never runs served, where it
	// would meet what its earlier runs left; set as init is.
	leavers map[string]bool
}

// leaves reports whether one of tests leaves a package variable changed.
func (rs *residents) leaves(tests []string) bool {
	for _, test := range tests {
		top, _, _ := strings.Cut(test, "/")
		if rs.leavers[top] {
			return true
		}
	}
	return false
}

// account adds a served run that took spent, which a process of its own
// would have run in alone, to the balance of serving, and stops serving
// once enough runs show that it costs more than it saves.
func (rs *residents) account(alone, spent time.Duration, decided bool) {
	rs.mu.Lock()
	rs.tried++
	if decided {
		rs.saved += alone - spent
	} else {
		rs.saved -= spent
	}
	stop := rs.tried >= serveTrial && rs.saved < 0
	rs.mu.Unlock()
	if stop {
		rs.stop(nil)
	}
}

// stop ends serving, after err if it is not nil, and closes the idle
// noteEnder records that a run of mutant ended a serving process without
// deciding the run, and the tests the process reported failing.
func (rs *residents) noteEnder(mutant int, failed []string) {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	if rs.died == nil {
		rs.died, rs.failedIn = map[int]bool{}, map[int][]string{}
	}
	rs.died[mutant] = true
	if len(failed) > 0 {
		rs.failedIn[mutant] = failed
	}
}

// takeFailed returns, once, the tests that noteEnder recorded failing when
// a run of mutant ended a serving process.
func (rs *residents) takeFailed(mutant int) []string {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	failed := rs.failedIn[mutant]
	delete(rs.failedIn, mutant)
	return failed
}

// endedOne reports whether a run of mutant ended a serving process.
func (rs *residents) endedOne(mutant int) bool {
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return rs.died[mutant]
}

// serving processes.
func (rs *residents) stop(err error) {
	rs.mu.Lock()
	if err != nil {
		rs.errs = append(rs.errs, err)
	}
	rs.start = gotool.Run{}
	idle := rs.idle
	rs.idle = nil
	rs.mu.Unlock()
	for _, p := range idle {
		rs.end(p)
	}
}

// end closes p and keeps what closing it returned, then hands over what
// its tests read.
func (rs *residents) end(p *resident) {
	if err := p.w.Close(); err != nil {
		rs.mu.Lock()
		rs.errs = append(rs.errs, err)
		rs.mu.Unlock()
	}
}

// serveTrial is how many runs are served before their balance can stop
// serving.
const serveTrial = 100

// resident is one serving test binary and the variables the last run set.
type resident struct {
	w   *gotool.Worker
	set map[string]bool
}

// residentRuns is how many runs one process serves before it is closed:
// a mutant can leave goroutines and memory behind that a test passes over.
const residentRuns = 300

// serveName is the test file that makes the shared binary able to serve.
const serveName = "zz_gomagi_serve_test.go"

// testMain finds a TestMain declared in a test file.
var testMain = regexp.MustCompile(`(?m)^func TestMain\(`)

// canServe reports whether the package in dir can take the serving test
// file: it has test files, and a TestMain one of them declares, main, hands
// its *testing.M only to m.Run(), which schemata.ServeMain rewrites.
func canServe(dir string) (main string, ok bool) {
	if runtime.GOOS == "windows" {
		// The requests go on a descriptor of their own, which a process
		// started on Windows cannot inherit.
		return "", false
	}
	tests, err := filepath.Glob(filepath.Join(dir, "*_test.go"))
	if err != nil || len(tests) == 0 {
		return "", false
	}
	for _, path := range tests {
		b, err := os.ReadFile(path) // #nosec G304 -- a test file of the package under test.
		if err != nil {
			return "", false
		}
		if !testMain.Match(b) {
			continue
		}
		if _, ok, err := schemata.ServeMain(b); main != "" || err != nil || !ok {
			return "", false
		}
		main = path
	}
	return main, true
}

// addServe adds to overlay the serving test file of u's package, and its
// TestMain rewritten to serve when it has one, when the package can take
// them and has rewritten sources, which hold the runtime the file uses.
func (r *runner) addServe(u *unit, overlay gotool.Overlay) error {
	u.serving, u.serveMain = false, ""
	if r.opts.noServe || u.serveBroken || len(overlay) == 0 {
		return nil
	}
	main, ok := canServe(u.pkg.Dir)
	if !ok {
		return nil
	}
	dir := filepath.Join(u.work, "src")
	var src []byte
	for _, s := range u.pkg.Sources {
		src = s
		break
	}
	file, err := schemata.ServeFile(src, main != "")
	if err != nil {
		return err
	}
	path := filepath.Join(dir, serveName)
	if err := os.WriteFile(path, file, 0o600); err != nil {
		return err
	}
	if main != "" {
		b, err := os.ReadFile(main) // #nosec G304 -- a test file of the package under test.
		if err != nil {
			return err
		}
		rewritten, ok, err := schemata.ServeMain(b)
		if err != nil || !ok {
			return err
		}
		to := filepath.Join(dir, servingPrefix+filepath.Base(main))
		if err := os.WriteFile(to, rewritten, 0o600); err != nil { // #nosec G703 -- to is in gomagi's work directory.
			return err
		}
		overlay[main] = to
		u.serveMain = filepath.Base(main)
	}
	overlay[filepath.Join(u.pkg.Dir, serveName)] = path
	u.serving = true
	return nil
}

// servingPrefix starts the name of the file that holds a test file of the
// package with its TestMain rewritten to serve.
const servingPrefix = "serving_"

// dropServe reports whether the build failed in the serving test file or in
// the TestMain rewritten to serve, as when it hands m to a function that
// takes *testing.M, and then keeps the next builds of u from adding them.
// The compiler names the rewritten TestMain by the file the overlay put in
// place of the test file.
func dropServe(u *unit, errs []gotool.CompileError) bool {
	if !u.serving {
		return false
	}
	for _, e := range errs {
		if base := filepath.Base(e.File); base == serveName || base == u.serveMain || base == servingPrefix+u.serveMain {
			u.serving, u.serveBroken = false, true
			return true
		}
	}
	return false
}

// startServing sets the run that starts a serving binary of u's package
// once the binary is built.
func (r *runner) startServing(u *unit) {
	if u.serving {
		if u.logInputs {
			u.residents.logs, u.residents.logged = u.work, u.servedLog
		}
		u.residents.start = gotool.Run{Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Args: gotool.Selection{}.Args(), Memory: r.opts.MemoryLimit, TempRoot: r.tests}
	}
}

// residentRun runs the tests of run, one at a time in their order and
// stopping at the first failure, in a serving process. It reports whether
// the run was decided there; when it was not, the run starts a process of
// its own.
//
// A run that takes longer than twice a test's median run is not served:
// when the mutant lives, its tests run again in a process of their own, and
// the time they took served is lost.
func (u *unit) residentRun(ctx context.Context, run gotool.Run, mutant int) (gotool.Result, bool, error) {
	alone := u.alone(run.Resident)
	if alone > u.residents.longest || u.residents.init[mutant] || u.residents.leaves(run.Resident) || u.residents.endedOne(mutant) {
		return gotool.Result{}, false, nil
	}
	start := time.Now()
	res, decided, err := u.serve(ctx, run, mutant)
	if mark := provisional(ctx); err == nil && !decided && res.Passed && mark != nil {
		// The caller confirms the pass in a process of its own later,
		// and only when no later run kills the mutant.
		*mark, decided = true, true
	}
	if err == nil {
		u.residents.account(alone, time.Since(start), decided)
	}
	return res, decided, err
}

// provisionalKey holds, in a context whose runs may end with a pass in a
// serving process that a process of their own has not confirmed, the flag
// such a pass sets.
type provisionalKey struct{}

// provisionally returns ctx with the passes of serving processes
// provisional: each sets *mark. check takes them, and runs the passed
// tests again in a process of their own when the mutant lives through
// every batch.
func provisionally(ctx context.Context, mark *bool) context.Context {
	return context.WithValue(ctx, provisionalKey{}, mark)
}

// provisional returns the flag a provisional pass sets, or nil when ctx
// takes none.
func provisional(ctx context.Context) *bool {
	if mark, ok := ctx.Value(provisionalKey{}).(*bool); ok {
		return mark
	}
	return nil
}

// alone estimates how long run's tests take in a process of their own: one
// start, and each test's run alone less its start.
func (u *unit) alone(tests []string) time.Duration {
	empty := u.residents.empty
	took := empty
	for _, name := range tests {
		if i := slices.Index(u.tests, name); i >= 0 {
			took += max(u.duration[i]-empty, 0)
		}
	}
	return took
}

// serve is residentRun without the accounting.
func (u *unit) serve(ctx context.Context, run gotool.Run, mutant int) (gotool.Result, bool, error) {
	p := u.residents.take(ctx)
	if p == nil {
		return gotool.Result{}, false, nil
	}
	keep := false
	defer func() { u.residents.put(p, keep) }()
	deadline := time.Now().Add(run.Timeout)
	var spent time.Duration
	var out []byte
	for _, test := range run.Resident {
		res, alive, err := u.residents.runLogged(ctx, p, test, run.Env, time.Until(deadline), mutant)
		spent += res.Elapsed
		out = append(out, res.Output...)
		res.Elapsed, res.Output = spent, out
		if err != nil {
			return res, false, err
		}
		if !alive {
			// The process ended. Only an end the active mutant caused
			// decides the run: its endless loop, or the time running out. A
			// panic or an exit may come from a goroutine an earlier run left
			// behind, which a process of the run's own would not hold.
			decided := res.TimedOut || res.ExitCode == schemata.ExitEndless
			if !decided {
				u.residents.noteEnder(mutant, res.Failed)
			}
			return res, decided, nil
		}
		if res.Passed {
			continue
		}
		check, alive, err := u.residents.runLogged(ctx, p, test, withActive(run.Env, 0), run.Timeout, mutant)
		if err != nil {
			return check, false, err
		}
		if !alive || !check.Passed {
			// The process fails the test without the mutant: an earlier run
			// left it broken.
			return gotool.Result{}, false, nil
		}
		keep = true
		return res, true, nil
	}
	keep = true
	return gotool.Result{Passed: true, Elapsed: spent, Output: out}, false, nil
}

// runLogged is p.run, logging what the tests read when rs logs: each run
// gets a log of its own, as m.Run() writes the log anew, and hands it over
// with the mutant it served once the run ended.
func (rs *residents) runLogged(ctx context.Context, p *resident, test string, env []string, timeout time.Duration, mutant int) (gotool.Result, bool, error) {
	if rs.logs == "" {
		return p.run(ctx, test, env, timeout, "")
	}
	rs.mu.Lock()
	rs.logsMade++
	log := filepath.Join(rs.logs, "testlog-served-"+strconv.Itoa(rs.logsMade))
	rs.mu.Unlock()
	// After its first run, m.Run() appends to the log it names and does not
	// create it.
	if err := os.WriteFile(log, nil, 0o600); err != nil {
		return gotool.Result{}, false, err
	}
	res, alive, err := p.run(ctx, test, env, timeout, log)
	if err == nil && !alive && stopped(res) {
		// gomagi stopped the run for its time or memory before it wrote
		// the log, and the outcome comes from the mutant's own behavior.
		_ = os.Remove(log) //nolint:errcheck // the work directory is removed at the end anyway.
		return res, alive, err
	}
	// A process that goes on serving wrote at least the start of the lookup
	// that pushes the log out. An empty log is one that was never written,
	// and without the file the mutant runs again next time.
	if info, statErr := os.Stat(log); err == nil && alive && statErr == nil && info.Size() == 0 {
		_ = os.Remove(log) //nolint:errcheck // the work directory is removed at the end anyway.
	}
	rs.logged(log, mutant)
	return res, alive, err
}

// run runs test in the serving process with env set and the variables the
// last run set but env does not unset, logging what its tests read at log
// when that is set.
func (p *resident) run(ctx context.Context, test string, env []string, timeout time.Duration, log string) (gotool.Result, bool, error) {
	if timeout <= 0 {
		return gotool.Result{TimedOut: true}, false, nil
	}
	req := gotool.WorkerRequest{Test: test, Set: env, Log: log}
	now := map[string]bool{}
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		now[k] = true
	}
	for k := range p.set {
		if !now[k] {
			req.Unset = append(req.Unset, k)
		}
	}
	p.set = now
	res, _, alive, err := p.w.Run(ctx, req, timeout)
	return res, alive, err
}

// withActive returns env with the active mutant set to id.
func withActive(env []string, id int) []string {
	out := slices.DeleteFunc(slices.Clone(env), func(kv string) bool { return strings.HasPrefix(kv, schemata.EnvActive+"=") })
	return append(out, schemata.EnvActive+"="+strconv.Itoa(id))
}

// take returns an idle serving process or starts one; none when the
// package does not serve. A process that does not start ends serving: its
// runs start processes of their own.
func (rs *residents) take(ctx context.Context) *resident {
	rs.mu.Lock()
	if rs.start.Bin == "" {
		rs.mu.Unlock()
		return nil
	}
	if n := len(rs.idle); n > 0 {
		p := rs.idle[n-1]
		rs.idle = rs.idle[:n-1]
		rs.mu.Unlock()
		return p
	}
	start := rs.start
	rs.mu.Unlock()
	w, err := gotool.StartWorker(ctx, start, schemata.EnvServe)
	if err != nil {
		rs.stop(err)
		return nil
	}
	return &resident{w: w}
}

// put keeps p for the next run, or closes it when it must not serve again.
func (rs *residents) put(p *resident, keep bool) {
	if !keep || p.w.Runs() >= residentRuns {
		rs.end(p)
		return
	}
	rs.mu.Lock()
	if rs.start.Bin == "" {
		// Serving ended while p ran.
		rs.mu.Unlock()
		rs.end(p)
		return
	}
	defer rs.mu.Unlock()
	rs.idle = append(rs.idle, p)
}

// close ends serving and returns what starting or ending its processes
// returned.
func (rs *residents) close() error {
	rs.stop(nil)
	rs.mu.Lock()
	defer rs.mu.Unlock()
	return errors.Join(rs.errs...)
}

// residentTests returns the tests g of a fail-fast covering run, in the
// order a process of its own runs them, that may run in a serving process;
// none under --matrix, which runs every test. -test.run runs the tests in
// source order, whatever order the batch holds them in: run fastest first,
// a test that hangs with the mutant could come before one that fails.
func residentTests(matrix bool, u *unit, g []int) []string {
	if matrix {
		return nil
	}
	names, _ := u.names(slices.Sorted(slices.Values(g)))
	return names
}

// decideServe keeps the serving processes of u only when starting the test
// binary costs a large share of a test's run: a serving process saves the
// start, and each kill there costs another run of the failing test without
// the mutant, which tests that take longer than the start do not repay.
func (r *runner) decideServe(ctx context.Context, u *unit) error {
	if u.residents.start.Bin == "" {
		return nil
	}
	empty := time.Duration(0)
	for range startProbes {
		res, err := u.execute(ctx, gotool.Run{
			Bin: u.bin, Dir: u.pkg.Dir, Env: overlayEnv(u.bin), Args: []string{"-test.count=1", "-test.run", "^$"},
			Timeout: startTimeout, TempRoot: r.tests,
		}, share, 0)
		if err != nil {
			return err
		}
		if empty == 0 || res.Elapsed < empty {
			empty = res.Elapsed
		}
	}
	median := medianRun(u.duration, u.excluded)
	u.residents.empty, u.residents.longest = empty, 2*median
	if r.opts.serveAlways {
		u.residents.longest = time.Duration(math.MaxInt64)
	} else if median == 0 || float64(empty) < serveShare*float64(median) {
		u.residents.start = gotool.Run{}
		return nil
	}
	u.residents.leavers = stateLeavers(u.pkg.Dir)
	return r.findInit(ctx, u)
}

// findInit sets the mutants of u whose sites run before any test does, as
// the package initializes or its TestMain sets up, which a serving process
// does once without a mutant: a run of theirs there would test what the
// mutant did not change, and fail where a process of its own passes. It
// sets as well the mutants in functions that write package variables: a
// serving process keeps what earlier runs wrote, and a mutant that leaves
// out the write that starts a variable over fails there on what they left.
// Their runs start processes of their own. When the coverage build cannot
// tell the first, u does not serve.
func (r *runner) findInit(ctx context.Context, u *unit) error {
	children := filepath.Join(u.work, "covdata", "init")
	if err := os.MkdirAll(children, 0o750); err != nil {
		return err
	}
	profile := filepath.Join(u.work, "cover-init.out")
	args := append(gotool.Selection{CoverProfile: profile}.Args(), "-test.run", "^$")
	res, err := u.execute(ctx, gotool.Run{
		Bin: u.coverBin, Dir: u.pkg.Dir, Env: []string{"GOCOVERDIR=" + children}, Args: args,
		Timeout: startTimeout, TempRoot: r.tests,
	}, share, 0)
	if err != nil {
		return err
	}
	_, statErr := os.Stat(profile)
	if !res.Passed || errors.Is(statErr, fs.ErrNotExist) {
		// A TestMain may also return before m.Run() when no test is
		// selected, and then writes no profile.
		u.residents.start = gotool.Run{}
		return nil
	}
	lines, err := readCoverage(ctx, u, profile, children)
	if err != nil {
		return fmt.Errorf("read coverage of the package initialization: %w", err)
	}
	u.residents.init = map[int]bool{}
	for s := range u.sites {
		// Coverage records no block for the initializer of a package
		// variable, as in var t = a + b.
		if !u.sites[s].Init && !u.sites[s].State && siteRuns(lines, &u.sites[s]) == 0 {
			continue
		}
		for _, m := range u.sites[s].Mutants {
			u.residents.init[m.ID] = true
		}
	}
	return nil
}

// startProbes is how many times the test binary starts without running a
// test to tell what starting it costs; the fastest counts.
const startProbes = 3

// medianRun returns the median time a test that is not excluded took
// alone; 0 when none ran.
func medianRun(duration []time.Duration, excluded []bool) time.Duration {
	var took []time.Duration
	for i, d := range duration {
		if d > 0 && !excluded[i] {
			took = append(took, d)
		}
	}
	if len(took) == 0 {
		return 0
	}
	slices.Sort(took)
	return took[len(took)/2]
}

// serveShare is the share of a test's median run the start must cost for
// a serving process to pay off. go-jose's command spends 3ms of 8ms
// starting; it ran slower served while each served pass ran again at once,
// and faster since a pass runs again only for a mutant that lives.
const serveShare = 0.3
