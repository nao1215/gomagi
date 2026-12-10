package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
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
// and those tests may kill them.

// elsewhere runs the survivors of results with the tests of the other
// packages the patterns name, and marks those these tests kill. A package
// whose tests cannot run for them is noted and left out; nothing here fails
// the run.
func (r *runner) elsewhere(ctx context.Context, pkgs []load.Package, results []Package) {
	if r.opts.SkipSuite {
		return
	}
	byPath := map[string]*load.Package{}
	for i := range pkgs {
		byPath[pkgs[i].ImportPath] = &pkgs[i]
	}
	var targets []int
	for i := range results {
		if len(survivors(results[i])) > 0 && byPath[results[i].ImportPath] != nil {
			targets = append(targets, i)
		}
	}
	if len(targets) == 0 {
		return
	}
	testers, err := gotool.ListTestDeps(ctx, r.opts.Dir, r.opts.Patterns, r.opts.Tags)
	if err != nil {
		r.opts.Observer.Note("the survivors did not run with the tests of other packages: " + err.Error())
		return
	}
	// One package at a time: the guard of the tests' directory must not
	// undo what another package's runs there are writing.
	killed := 0
	for _, i := range targets {
		res := &results[i]
		p := byPath[res.ImportPath]
		for _, t := range linking(testers, p) {
			n, err := r.killElsewhere(ctx, p, res, t)
			killed += n
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				r.opts.Observer.Note(fmt.Sprintf("%s: the survivors did not run with the tests of %s: %v", p.ImportPath, t.ImportPath, err))
			}
		}
	}
	if n := killed; n > 0 {
		r.opts.Observer.Note(fmt.Sprintf("%d mutants that the tests of their own package let live or never reached were killed by the tests of another package", n))
	}
}

// survivors returns the IDs of the mutants of res that its tests let live
// or never reached and that the shared binary switches.
func survivors(res Package) []int {
	var ids []int
	for _, m := range res.Mutants {
		if (m.Status == Lived || m.Status == NotCovered) && !m.Rebuilt {
			ids = append(ids, m.ID)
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
// of t and marks those they kill. It returns how many it killed.
func (r *runner) killElsewhere(ctx context.Context, p *load.Package, res *Package, t gotool.TestDeps) (int, error) {
	ids := survivors(*res)
	if len(ids) == 0 {
		return 0, nil
	}
	u := &unit{pool: r.pool, stall: r.stall, pkg: p, sites: survivorSites(p.Sites, ids), original: map[string]string{}}
	u.work = filepath.Join(r.tmp, "elsewhere"+strconv.FormatInt(elsewhereSeq.Add(1), 10))
	lines, full, err := r.reachElsewhere(ctx, u, t)
	if err != nil || full == 0 {
		return 0, err
	}
	bin, err := r.buildElsewhere(ctx, u, t)
	if err != nil {
		return 0, err
	}
	var jobs []job
	for s := range u.sites {
		if siteRuns(lines, &u.sites[s]) == 0 {
			continue
		}
		for _, m := range u.sites[s].Mutants {
			jobs = append(jobs, job{site: s, m: m})
		}
	}
	if len(jobs) == 0 {
		return 0, nil
	}
	backup := filepath.Join(u.work, "backup")
	if err := os.MkdirAll(backup, 0o750); err != nil {
		return 0, fmt.Errorf("create backup directory: %w", err)
	}
	g, err := snapshot(t.Dir, backup, filepath.Join(r.moveDir, filepath.FromSlash(t.ImportPath)))
	if err != nil {
		return 0, err
	}
	kills := make([][]string, len(jobs))
	err = parallel(ctx, max(r.opts.Workers, 1), len(jobs), func(_, i int) error {
		var err error
		kills[i], err = r.runElsewhere(ctx, u, t, bin, lines, full, jobs[i])
		return err
	})
	_, undoErr := g.undo()
	err = errors.Join(err, undoErr)
	n := 0
	for i, j := range jobs {
		if kills[i] == nil {
			continue
		}
		for k := range res.Mutants {
			if m := &res.Mutants[k]; m.ID == j.m.ID {
				m.Status, m.KilledBy, m.KilledIn = Killed, kills[i], t.ImportPath
				n++
			}
		}
	}
	return n, err
}

// survivorSites returns the sites of sites with only the mutants ids names,
// leaving out the sites with none.
func survivorSites(sites []mutant.Site, ids []int) []mutant.Site {
	var out []mutant.Site
	for _, s := range sites {
		kept := slices.DeleteFunc(slices.Clone(s.Mutants), func(m mutant.Mutant) bool { return !slices.Contains(ids, m.ID) })
		if len(kept) > 0 {
			s.Mutants, s.Fallback = kept, false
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
	res, err := r.runElsewhereOnce(ctx, u, gotool.Run{
		Bin: bin, Dir: t.Dir, Env: []string{"GOCOVERDIR=" + children}, Timeout: startTimeout,
		Args: gotool.Selection{CoverProfile: profile, Timeout: suiteLimit}.Args(),
	})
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

// runElsewhere runs the tests of t with j's mutant switched on in bin and
// returns the tests that killed it, nil when none did. A kill counts only
// when the failing tests then pass without the mutant; a run that hits a
// limit kills nothing here.
func (r *runner) runElsewhere(ctx context.Context, u *unit, t gotool.TestDeps, bin string, lines coverage.Executed, full time.Duration, j job) ([]string, error) {
	site := &u.sites[j.site]
	env := append(overlayEnv(bin),
		schemata.EnvActive+"="+strconv.Itoa(j.m.ID),
		schemata.EnvHitLimit+"="+strconv.FormatInt(hitLimit(siteRuns(lines, site)), 10),
		schemata.EnvMemoryLimit+"="+strconv.FormatUint(r.opts.MemoryLimit, 10),
	)
	if len(site.Loops) > 0 {
		env = append(env, schemata.EnvLoopLimit+"="+strconv.FormatInt(hitLimit(loopRuns(lines, site)), 10))
	}
	timeout := full*timeoutFactor + freshSlack
	res, err := r.runElsewhereOnce(ctx, u, gotool.Run{Bin: bin, Dir: t.Dir, Env: env, Timeout: timeout, Args: gotool.Selection{FailFast: true}.Args()})
	if err != nil || !failedByTests(res) {
		return nil, err
	}
	failed := slices.Compact(slices.Sorted(slices.Values(res.Failed)))
	again, err := r.runElsewhereOnce(ctx, u, gotool.Run{Bin: bin, Dir: t.Dir, Env: overlayEnv(bin), Timeout: timeout, Args: gotool.Selection{Only: failed}.Args()})
	if err != nil || !again.Passed {
		return nil, err
	}
	return failed, nil
}

// runElsewhereOnce runs one test process on a worker of the pool.
func (r *runner) runElsewhereOnce(ctx context.Context, u *unit, run gotool.Run) (gotool.Result, error) {
	if err := u.acquire(ctx, share); err != nil {
		return gotool.Result{}, err
	}
	defer u.pool.release(share)
	defer u.track("tests of another package")()
	run.Memory, run.TempRoot = r.opts.MemoryLimit, r.tmp
	return gotool.Execute(ctx, run)
}
