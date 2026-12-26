// Package cli parses the gomagi command line and runs the requested command.
package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nao1215/gomagi/internal/diff"
	"github.com/nao1215/gomagi/internal/engine"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/report"
)

// Exit codes.
const (
	// ExitOK means the run finished and every threshold was met.
	ExitOK = 0
	// ExitFailure means the run could not finish, or --verify found a
	// mutant whose outcome depends on how it was compiled.
	ExitFailure = 1
	// ExitUsage means the command line is invalid.
	ExitUsage = 2
	// ExitThreshold means the run finished below a requested threshold.
	ExitThreshold = 3
)

// Version is the gomagi version, set at build time. Left at "devel", the
// version the go command recorded is printed instead, such as v0.1.0 for
// go install github.com/nao1215/gomagi/cmd/gomagi@v0.1.0.
var Version = "devel"

// version returns set, or the main module version in info when set was not
// given at build time and the go command recorded one.
func version(set string, info *debug.BuildInfo, ok bool) string {
	if set != "devel" || !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return set
	}
	return info.Main.Version
}

const usage = `Usage: gomagi run [flags] [packages]
       gomagi --version
       gomagi --help

Runs mutation testing on the go packages the patterns name, ./... when none is given. One test
binary per package holds every mutant behind a run-time switch, and each mutant runs only the
tests whose coverage reaches it.

  --workers N               test binaries run at the same time (default: half the CPUs); on Linux,
                            ones whose tests mostly wait count as a part of one, up to 8 per worker
  --covering-only           report a mutant the covering tests let live as lived without running the
                            whole suite, even in a package whose tests start processes that run it,
                            or the tests of other packages; faster, but misses kills by those
  --whole-suite             run the whole suite for every mutant the covering tests let live; by
                            default only a package whose tests start processes that run it, whose
                            coverage the profile may miss, does
  --diff REV                mutate only the lines changed since the git revision REV, such as origin/main
  --exclude REGEXP          leave out the files whose path relative to this directory, with slashes and
                            symbolic links resolved, the regular expression matches, such as '_gen\.go$'
                            or '^cmd/'; may repeat
  --critical PATTERN        test the packages PATTERN names, such as ./internal/auth/..., hardest:
                            make there the first four kinds --include-mutators names as well, say
                            why survivors lived, list each mutant no test runs, and count them all
                            by outcome; may repeat
  --exclude-mutators LIST   leave out the kinds of mutant LIST names, comma separated, each as the
                            report names it in lower case with dashes, such as invert-bitwise; may repeat
  --include-mutators LIST   make more mutants: all for every kind gomagi has, or a comma-separated
                            list of the kinds runs leave out by default: remove-calls, zero-returns,
                            remove-blocks, remove-assignments, remove-operands, force-conditions,
                            remove-not, invert-booleans, change-numbers, change-strings,
                            remove-statements, nil-errors, replace-arithmetic, replace-comparisons,
                            replace-bitwise, force-loops, run-now, break-ranges, zero-fields,
                            nil-contexts, unwrap-errors, ignore-recovers, remove-select-cases,
                            negate-conditions, true-returns, detach-contexts, remove-loopctrl,
                            swap-min-max, swap-calls, buffer-channels, empty-returns; may repeat
  --tags TAG,...            build tags
  --output FILE             also write a report to FILE: HTML when FILE ends in .html, Markdown when it ends in .md, JSON otherwise
  --matrix                  run every covering test of a mutant and report which tests kill which mutants
  --shard K/N               run only the K-th of N parts of the mutants, for N parallel CI jobs
  --verify N                per package, compile N switched mutants on their own and fail when an
                            outcome differs
  --cache                   reuse the result of a package whose code, tests, go.mod and flags have
                            not changed since a run with --cache, kept in the user cache directory
  --cache-mutants           --cache, and in a package that changed, reuse the outcome of each mutant
                            whose function, test files and the code its tests ran have not changed
  --min-score P             exit 3 when the mutation score, killed / (killed + lived), is below P percent;
                            with P > 0, a run with mutants but none killed or lived also exits 3
  --min-coverage P          exit 3 when the share of mutants some test reaches, killed, lived or timed
                            out, is below P percent
  --memory-limit MIB        stop a test process that holds more than MIB MiB, 0 for no limit; the
                            mutant counts as killed (default 4096; on Linux, the memory of the
                            machine or the container split among the workers when that is
                            less, at least 512)
  --version                 print the version
  --help                    print this help

Flags may come before, between or after the packages; -- ends the flags.
Exit status: 0 done, 1 failed, 2 invalid usage, 3 below --min-score or --min-coverage.
`

// Run executes the command line args and returns the exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return exitAfter(printTo(stderr, usage), ExitUsage)
	}
	switch args[0] {
	case "run":
		return run(ctx, args[1:], stdout, stderr)
	case "version", "--version":
		info, ok := debug.ReadBuildInfo()
		return exitAfter(printTo(stdout, "gomagi "+version(Version, info, ok)+"\n"), ExitOK)
	case "help", "--help", "-h":
		return exitAfter(printTo(stdout, usage), ExitOK)
	}
	return diagnose(stderr, ExitUsage, fmt.Sprintf("unknown command %q; see gomagi --help", args[0]))
}

type runFlags struct {
	workers int
	// failed reports that the run ended with an error.
	failed bool
	// memorySet reports that --memory-limit was given.
	memorySet    bool
	tags         string
	output       string
	minScore     float64
	minCoverage  float64
	memory       uint64
	verify       int
	coveringOnly bool
	wholeSuite   bool
	diff         string
	matrix       bool
	shard        string
	cache        bool
	cacheMutants bool
	exclude      []*regexp.Regexp
	critical     []string
	mutators     []mutant.Kind
	optional     []mutant.Kind
	patterns     []string
}

// regexpFlag adds to fs the flag name, which may repeat, and appends each
// regular expression it is given to list. The flag package hides why a
// value is invalid, which for a regular expression the user needs to know,
// so the reason goes to setInvalid.
func regexpFlag(fs *flag.FlagSet, name string, list *[]*regexp.Regexp, setInvalid func(error)) {
	fs.Func(name, "", func(expr string) error {
		re, err := regexp.Compile(expr)
		if err != nil {
			setInvalid(usageError("--" + name + " has an invalid value: " + err.Error() + seeHelp))
			return err
		}
		*list = append(*list, re)
		return nil
	})
}

// usageError is a mistake in the command line; it exits with ExitUsage.
type usageError string

func (e usageError) Error() string { return string(e) }

const seeHelp = "; see gomagi --help"

// parseRun reads the flags and packages of run. As in GNU tools, flags are
// written with two dashes and may come before, between or after the
// packages until "--", after which every argument is a package.
func parseRun(args []string) (*runFlags, error) {
	f := &runFlags{}
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&f.workers, "workers", runtime.NumCPU()/2, "")
	fs.StringVar(&f.tags, "tags", "", "")
	fs.StringVar(&f.output, "output", "", "")
	fs.Float64Var(&f.minScore, "min-score", 0, "")
	fs.Float64Var(&f.minCoverage, "min-coverage", 0, "")
	fs.BoolVar(&f.coveringOnly, "covering-only", false, "")
	fs.BoolVar(&f.wholeSuite, "whole-suite", false, "")
	fs.StringVar(&f.diff, "diff", "", "")
	fs.BoolVar(&f.matrix, "matrix", false, "")
	fs.IntVar(&f.verify, "verify", 0, "")
	fs.Uint64Var(&f.memory, "memory-limit", 4096, "")
	fs.StringVar(&f.shard, "shard", "", "")
	fs.BoolVar(&f.cache, "cache", false, "")
	fs.BoolVar(&f.cacheMutants, "cache-mutants", false, "")
	// The flag package hides why a value is invalid, which for a regular
	// expression the user needs to know.
	var invalid error
	setInvalid := func(err error) { invalid = err }
	regexpFlag(fs, "exclude", &f.exclude, setInvalid)
	// go list would read a value that starts with a dash as one of its own
	// flags, and a Go file as a package of that file alone, whose directory
	// holds the whole package.
	fs.Func("critical", "", func(pattern string) error {
		if strings.HasPrefix(pattern, "-") || strings.HasSuffix(pattern, ".go") || pattern == "" {
			invalid = usageError("--critical takes a package pattern, such as ./internal/auth/..., not " + strconv.Quote(pattern) + seeHelp)
			return invalid
		}
		f.critical = append(f.critical, pattern)
		return nil
	})
	fs.Func("exclude-mutators", "", func(list string) error {
		kinds, err := kindsNamed("--exclude-mutators", list, kindNames(mutant.Kinds))
		if err != nil {
			invalid = err
			return err
		}
		f.mutators = append(f.mutators, kinds...)
		return nil
	})
	fs.Func("include-mutators", "", func(list string) error {
		kinds, err := includedKinds(list)
		if err != nil {
			invalid = err
			return err
		}
		f.optional = append(f.optional, kinds...)
		return nil
	})
	args, trailing, err := splitRunArgs(fs, args)
	if err != nil {
		return nil, err
	}
	for {
		if err := fs.Parse(args); err != nil {
			if invalid != nil {
				return nil, invalid
			}
			return nil, flagError(err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		f.patterns = append(f.patterns, rest[0])
		args = rest[1:]
	}
	f.patterns = append(f.patterns, trailing...)
	fs.Visit(func(fl *flag.Flag) { f.memorySet = f.memorySet || fl.Name == "memory-limit" })
	if err := f.conflict(); err != nil {
		return nil, err
	}
	return f, nil
}

// conflict rejects flags that ask for opposite things.
func (f *runFlags) conflict() error {
	if f.coveringOnly && f.wholeSuite {
		return usageError("--covering-only and --whole-suite cannot be used together" + seeHelp)
	}
	return nil
}

// splitRunArgs checks the two-dash flag spelling and splits off the packages
// following a standalone --, skipping values consumed by flags.
func splitRunArgs(fs *flag.FlagSet, args []string) (before, after []string, err error) {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return args[:i], args[i+1:], nil
		case arg == "-h":
			continue
		case strings.HasPrefix(arg, "--"):
			// The value of a flag that takes one may start with a dash.
			if fl := fs.Lookup(strings.TrimPrefix(arg, "--")); fl != nil && !isSwitch(fl) {
				i++
			}
		case len(arg) > 1 && arg[0] == '-':
			name, _, _ := strings.Cut(arg[1:], "=")
			return nil, nil, usageError(fmt.Sprintf("unknown flag %s; flags start with --, as in --%s%s", arg, name, seeHelp))
		}
	}
	return args, nil, nil
}

func isSwitch(fl *flag.Flag) bool {
	b, ok := fl.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

// flagError turns an error of the flag package, which names flags with one
// dash, into a gomagi diagnostic.
func flagError(err error) error {
	if errors.Is(err, flag.ErrHelp) {
		return err
	}
	text := err.Error()
	if name, ok := strings.CutPrefix(text, "flag provided but not defined: -"); ok {
		// splitRunArgs already rejected the one-dash spelling.
		return usageError("unknown flag --" + name + seeHelp)
	}
	if name, ok := strings.CutPrefix(text, "flag needs an argument: -"); ok {
		return usageError("--" + name + " needs a value" + seeHelp)
	}
	// invalid value "x" for flag -name: ..., or invalid boolean value "x" for -name: ...
	if _, after, ok := strings.Cut(text, " for "); ok {
		name, _, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(after, "flag "), "-"), ":")
		return usageError("--" + name + " has an invalid value" + seeHelp)
	}
	return usageError(text + seeHelp)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f, err := parseRun(args)
	if errors.Is(err, flag.ErrHelp) {
		return exitAfter(printTo(stdout, usage), ExitOK)
	}
	if err != nil {
		return diagnose(stderr, ExitUsage, err.Error())
	}
	shard, err := f.check()
	if err != nil {
		return diagnose(stderr, ExitUsage, err.Error())
	}
	if err := checkOutput(f.output); err != nil {
		return diagnose(stderr, ExitUsage, err.Error())
	}
	if err := engine.DropCoverFlags(ctx); err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	progress := newProgress(stderr)
	opts, err := f.options(ctx, progress)
	if err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	opts.Shard = shard
	start := time.Now()
	pkgs, err := engine.Run(ctx, opts)
	err = errors.Join(err, progress.end())
	if err != nil && len(pkgs) == 0 {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	// Report what finished, then what failed.
	f.failed = err != nil
	if err := f.report(stdout, opts.Dir, pkgs, time.Since(start)); err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	if err := f.actions(stderr, opts.Dir, pkgs); err != nil {
		return ExitFailure
	}
	if err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	return f.judge(stderr, report.Count(pkgs))
}

// judge applies --min-score and --min-coverage, reporting every
// threshold the run falls below.
func (f *runFlags) judge(stderr io.Writer, t report.Totals) int {
	code := f.judgeScore(stderr, t)
	if t.Killed+t.Lived+t.TimedOut+t.NotCovered > 0 {
		if coverage := t.Coverage(); coverage < f.minCoverage {
			code = diagnose(stderr, ExitThreshold, "mutant coverage "+below(coverage, f.minCoverage, "--min-coverage"))
		}
	}
	return code
}

// below says that got is below the threshold flag sets, with two digits
// after the point, or as many more as it takes to tell the two apart.
func below(got, threshold float64, flag string) string {
	for digits := 2; ; digits++ {
		g, t := strconv.FormatFloat(got, 'f', digits, 64), strconv.FormatFloat(threshold, 'f', digits, 64)
		if g != t || digits == 15 {
			return g + "% is below " + flag + " " + t + "%"
		}
	}
}

// judgeScore applies --min-score. A run in which no mutant was killed or
// lived has no score to judge: it fails when it had mutants, all of them
// uncovered, timed out or not viable, such as --diff on new code without
// tests or a package whose every mutant hangs, and passes when it had none,
// such as --diff on a change that touches no Go code.
func (f *runFlags) judgeScore(stderr io.Writer, t report.Totals) int {
	if f.minScore <= 0 {
		return ExitOK
	}
	if t.Killed+t.Lived == 0 && t.NotCovered > 0 {
		return diagnose(stderr, ExitThreshold, fmt.Sprintf("no mutant was killed or lived and %d mutants are not covered by any test; --min-score %.2f%% fails", t.NotCovered, f.minScore))
	}
	if t.Killed+t.Lived == 0 && t.TimedOut+t.NotViable > 0 {
		return diagnose(stderr, ExitThreshold, fmt.Sprintf("no mutant was killed or lived: %d timed out and %d were not viable; --min-score %.2f%% fails", t.TimedOut, t.NotViable, f.minScore))
	}
	if t.Killed+t.Lived == 0 {
		return exitAfter(printTo(stderr, "gomagi: no mutant was killed or lived; --min-score has nothing to judge\n"), ExitOK)
	}
	if score := t.Score(); score < f.minScore {
		return diagnose(stderr, ExitThreshold, "mutation score "+below(score, f.minScore, "--min-score"))
	}
	return ExitOK
}

// check validates the flags whose values have a range: --min-score and
// --min-coverage, percentages, --memory-limit, which must fit in bytes, and --shard, a K/N
// pair, which it returns.
func (f *runFlags) check() (engine.Shard, error) {
	// NaN compares false with every score, which would turn the gate off.
	for _, p := range []struct {
		flag  string
		value float64
	}{{"--min-score", f.minScore}, {"--min-coverage", f.minCoverage}} {
		// NaN compares false with every percentage, which would turn the gate off.
		if math.IsNaN(p.value) || p.value < 0 || p.value > 100 {
			return engine.Shard{}, fmt.Errorf("%s must be a percentage from 0 to 100, not %v", p.flag, p.value)
		}
	}
	if f.memory > maxMemoryMiB {
		return engine.Shard{}, fmt.Errorf("--memory-limit must be at most %d MiB", uint64(maxMemoryMiB))
	}
	if f.shard == "" {
		return engine.Shard{}, nil
	}
	k, n, _ := strings.Cut(f.shard, "/")
	index, errK := strconv.Atoi(k)
	count, errN := strconv.Atoi(n)
	if errK != nil || errN != nil || index < 1 || index > count {
		return engine.Shard{}, fmt.Errorf("--shard must be K/N with K from 1 to N, not %q", f.shard)
	}
	return engine.Shard{Index: index, Count: count}, nil
}

// memoryLimit returns the memory limit of a test process in bytes: what
// --memory-limit says, or the default for the machine and the workers.
func (f *runFlags) memoryLimit() uint64 {
	if f.memorySet {
		return f.memory << 20
	}
	return engine.DefaultMemoryLimit(max(1, f.workers))
}

// maxMemoryMiB is the largest --memory-limit whose size in bytes fits in
// 64 bits.
const maxMemoryMiB = math.MaxUint64 >> 20

// options turns the parsed flags into engine options for the current
// directory, reading the git diff when --diff names a revision.
func (f *runFlags) options(ctx context.Context, observer engine.Observer) (engine.Options, error) {
	patterns := f.patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	dir, err := os.Getwd()
	if err != nil {
		return engine.Options{}, fmt.Errorf("working directory: %w", err)
	}
	opts := engine.Options{
		Dir: dir, Patterns: patterns, Tags: f.tags,
		Workers: max(1, f.workers), Observer: observer,
		MemoryLimit: f.memoryLimit(), Verify: f.verify, SkipSuite: f.coveringOnly, WholeSuite: f.wholeSuite, Matrix: f.matrix,
		Disable: f.mutators, Enable: f.optional,
	}
	if f.diff != "" {
		changed, err := diff.Since(ctx, dir, f.diff)
		if err != nil {
			return engine.Options{}, err
		}
		opts.Include = changed.Contains
	}
	if len(f.exclude) > 0 {
		opts.Include = leaveOut(newPathMatcher(dir, f.exclude), opts.Include)
	}
	opts.Critical = f.critical
	opts.Output = f.output
	if f.cache || f.cacheMutants {
		opts.CacheMutants = f.cacheMutants
		base, err := os.UserCacheDir()
		if err != nil {
			return engine.Options{}, fmt.Errorf("cache directory: %w", err)
		}
		opts.CacheDir = filepath.Join(base, "gomagi")
	}
	return opts, nil
}

// leaveOut returns include without the files that an --exclude expression
// matches. A nil include accepts every line.
func leaveOut(exclude *pathMatcher, include func(file string, line int) bool) func(file string, line int) bool {
	return func(file string, line int) bool {
		return !exclude.match(file) && (include == nil || include(file, line))
	}
}

// pathMatcher matches the regular expressions of --exclude
// against the path of a file relative to dir, the directory gomagi runs
// in, with slashes. Symbolic links are resolved in both first, so a
// directory reached through a link still gives the path inside it. A file
// that has no path relative to dir, as one on another volume on Windows,
// matches none. It remembers each file's answer, as a file is asked about
// once per line.
type pathMatcher struct {
	dir   string
	exprs []*regexp.Regexp
	mu    sync.Mutex
	seen  map[string]bool
}

// newPathMatcher returns the matcher of exprs relative to dir.
func newPathMatcher(dir string, exprs []*regexp.Regexp) *pathMatcher {
	return &pathMatcher{dir: resolve(dir), exprs: exprs, seen: map[string]bool{}}
}

// match reports whether one of the expressions matches file.
func (m *pathMatcher) match(file string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if hit, ok := m.seen[file]; ok {
		return hit
	}
	hit := false
	if rel, err := filepath.Rel(m.dir, resolve(file)); err == nil {
		rel = filepath.ToSlash(rel)
		hit = slices.ContainsFunc(m.exprs, func(re *regexp.Regexp) bool { return re.MatchString(rel) })
	}
	m.seen[file] = hit
	return hit
}

// resolve returns path with its symbolic links resolved, or path itself
// when they cannot be, as for a file that does not exist.
func resolve(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

// kindName is the name --exclude-mutators and --include-mutators take for
// kind: the kind in lower case with dashes, such as invert-bitwise for
// INVERT_BITWISE.
func kindName(kind mutant.Kind) string {
	return strings.ReplaceAll(strings.ToLower(string(kind)), "_", "-")
}

// kindNames returns the kind of each entry of kinds.
func kindNames(kinds []mutant.KindChange) []mutant.Kind {
	out := make([]mutant.Kind, len(kinds))
	for i, k := range kinds {
		out[i] = k.Kind
	}
	return out
}

// includedKinds returns the kinds list, the value of --include-mutators,
// names: every kind of mutant.Optional for all.
func includedKinds(list string) ([]mutant.Kind, error) {
	if strings.TrimSpace(list) == "all" {
		return slices.Clone(mutant.Optional), nil
	}
	return kindsNamed("--include-mutators", list, mutant.Optional)
}

// kindsNamed returns the kinds that list, the comma-separated value of
// flag, names, each one of allowed.
func kindsNamed(flag, list string, allowed []mutant.Kind) ([]mutant.Kind, error) {
	byName := map[string]mutant.Kind{}
	names := make([]string, 0, len(allowed))
	for _, k := range allowed {
		byName[kindName(k)] = k
		names = append(names, kindName(k))
	}
	var kinds []mutant.Kind
	for name := range strings.SplitSeq(list, ",") {
		kind, ok := byName[strings.TrimSpace(name)]
		if !ok {
			return nil, usageError(flag + " has an unknown kind " + name + "; the kinds are " + strings.Join(names, ", ") + seeHelp)
		}
		kinds = append(kinds, kind)
	}
	return kinds, nil
}

// report writes the summary to stdout, in GitHub Actions a warning on the
// line of each lived mutant, and with --output the JSON report.
func (f *runFlags) report(stdout io.Writer, dir string, pkgs []engine.Package, elapsed time.Duration) error {
	if err := report.Text(stdout, dir, pkgs, elapsed, colored(stdout)); err != nil {
		return err
	}
	// The summary counts --critical mutants only where there are some; a
	// zero is printed too, so a package the run leaves out, as with --diff
	// or --exclude, does not pass for one tested.
	if len(f.critical) > 0 && report.Count(pkgs).Critical == nil {
		if _, err := fmt.Fprintln(stdout, "--critical mutants: 0"); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
	}
	if f.matrix {
		if err := report.Matrix(stdout, pkgs); err != nil {
			return err
		}
	}
	// GitHub Actions sets GITHUB_ACTIONS and GITHUB_WORKSPACE in every step,
	// so a workflow that runs gomagi gets the warnings without asking.
	if os.Getenv("GITHUB_ACTIONS") == "true" {
		workspace := cmp.Or(os.Getenv("GITHUB_WORKSPACE"), dir)
		if err := report.Annotations(stdout, workspace, pkgs); err != nil {
			return err
		}
	}
	if f.output == "" {
		return nil
	}
	return writeReport(f.output, f.markdown(dir), pkgs, elapsed)
}

// markdown returns what the Markdown report of a run in dir shows beside
// the mutants. In GitHub Actions its places link to the lines on GitHub,
// at the commit the workflow checked out: the head of a pull request, not
// the merge GITHUB_SHA names.
func (f *runFlags) markdown(dir string) report.Markdown {
	info, ok := debug.ReadBuildInfo()
	o := report.Markdown{Root: dir, Version: version(Version, info, ok), MinScore: f.minScore, MinCoverage: f.minCoverage, Diff: f.diff != "", Failed: f.failed}
	server, repo := os.Getenv("GITHUB_SERVER_URL"), os.Getenv("GITHUB_REPOSITORY")
	sha := cmp.Or(headSHA(os.Getenv("GITHUB_EVENT_PATH")), os.Getenv("GITHUB_SHA"))
	if os.Getenv("GITHUB_ACTIONS") != "true" || server == "" || repo == "" || sha == "" {
		return o
	}
	workspace := resolved(cmp.Or(os.Getenv("GITHUB_WORKSPACE"), dir))
	root := resolved(dir)
	o.Link = func(path string, line int) string {
		r, err := filepath.Rel(workspace, filepath.Join(root, filepath.FromSlash(path)))
		if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
			return ""
		}
		parts := strings.Split(filepath.ToSlash(r), "/")
		for i, p := range parts {
			parts[i] = url.PathEscape(p)
		}
		return fmt.Sprintf("%s/%s/blob/%s/%s#L%d", server, repo, sha, strings.Join(parts, "/"), line)
	}
	return o
}

// headSHA returns the head commit of the pull request in the GitHub event
// payload at path, or "" when there is none.
func headSHA(path string) string {
	if path == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Clean(path)) // #nosec G304 G703 -- the event payload GitHub Actions names
	if err != nil {
		return ""
	}
	var event struct {
		PullRequest struct {
			Head struct {
				SHA string `json:"sha"`
			} `json:"head"`
		} `json:"pull_request"`
	}
	if json.Unmarshal(b, &event) != nil {
		return ""
	}
	return event.PullRequest.Head.SHA
}

// resolved returns path with its symbolic links resolved, as /var is
// /private/var on macOS. Where path does not exist, those of the nearest
// directory above it that does are.
func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	dir := filepath.Dir(path)
	if dir == path {
		return path
	}
	return filepath.Join(resolved(dir), filepath.Base(path))
}

// actions writes, in GitHub Actions, the Markdown report to the summary of
// the job and the counts to the outputs of the step, so a later step can
// post the report or read the score. Neither may fail the run: what cannot
// be written is noted on stderr. It returns only an error writing that
// note.
func (f *runFlags) actions(stderr io.Writer, dir string, pkgs []engine.Package) error {
	if os.Getenv("GITHUB_ACTIONS") != "true" {
		return nil
	}
	var notes []error
	if path := os.Getenv("GITHUB_STEP_SUMMARY"); path != "" {
		if err := appendTo(path, func(w io.Writer) error { return report.WriteMarkdown(w, f.markdown(dir), pkgs) }); err != nil {
			notes = append(notes, printTo(stderr, "gomagi: could not write the job summary: "+err.Error()+"\n"))
		}
	}
	if path := os.Getenv("GITHUB_OUTPUT"); path != "" {
		t := report.Count(pkgs)
		out := fmt.Sprintf("score=%.2f\ncoverage=%.2f\nkilled=%d\nlived=%d\nnot-covered=%d\ntimed-out=%d\nnot-viable=%d\n",
			t.Score(), t.Coverage(), t.Killed, t.Lived, t.NotCovered, t.TimedOut, t.NotViable)
		if err := appendTo(path, func(w io.Writer) error { return printTo(w, out) }); err != nil {
			notes = append(notes, printTo(stderr, "gomagi: could not write the step outputs: "+err.Error()+"\n"))
		}
	}
	return errors.Join(notes...)
}

// appendTo appends what write writes to the file at path.
func appendTo(path string, write func(io.Writer) error) error {
	file, err := os.OpenFile(filepath.Clean(path), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) // #nosec G304 G703 -- a file GitHub Actions names
	if err != nil {
		return err
	}
	return errors.Join(write(file), file.Close())
}

// diagnose writes "gomagi: msg" to w and returns code. When the message
// cannot be written, the exit code alone reports the failure.
func diagnose(w io.Writer, code int, msg string) int {
	return exitAfter(printTo(w, "gomagi: "+msg+"\n"), code)
}

// printTo writes s to w.
func printTo(w io.Writer, s string) error {
	_, err := io.WriteString(w, s)
	return err
}

// exitAfter returns code, or ExitFailure when the write it followed failed.
func exitAfter(err error, code int) int {
	if err != nil {
		return ExitFailure
	}
	return code
}

// checkOutput reports why the report cannot be written to path, as far as
// that shows before the run: its directory is missing or is no directory,
// or path names a directory. A run can take an hour, and its report would
// otherwise fail only at the end. It creates and changes nothing.
func checkOutput(path string) error {
	if path == "" {
		return nil
	}
	path = filepath.Clean(path)
	if info, err := os.Stat(path); err == nil {
		if info.IsDir() {
			return fmt.Errorf("--output %s is a directory", path)
		}
		return nil
	}
	parent := filepath.Dir(path)
	info, err := os.Stat(parent)
	if err != nil {
		return fmt.Errorf("--output %s: %w", path, err)
	}
	if !info.IsDir() {
		return fmt.Errorf("--output %s: %s is not a directory", path, parent)
	}
	return nil
}

// writeReport writes the report to path: HTML when it ends in .html,
// Markdown when it ends in .md, JSON otherwise.
func writeReport(path string, md report.Markdown, pkgs []engine.Package, elapsed time.Duration) error {
	file, err := os.Create(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".html":
		err = report.HTML(file, md.Root, pkgs, elapsed, md.Failed, os.ReadFile)
	case ".md":
		err = report.WriteMarkdown(file, md, pkgs)
	default:
		err = report.JSON(file, md.Root, md.Version, pkgs, os.ReadFile)
	}
	if err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close report: %w", err)
	}
	return nil
}
