// Package cli parses the gomagi command line and runs the requested command.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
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

// Version is the gomagi version, set at build time.
var Version = "devel"

const usage = `Usage: gomagi run [flags] [packages]
       gomagi --version
       gomagi --help

Runs mutation testing on the go packages the patterns name, ./... when none is given. One test
binary per package holds every mutant behind a run-time switch, and each mutant runs only the
tests whose coverage reaches it.

  --workers N               test binaries run at the same time (default: half the CPUs)
  --confirm suite|covering  how a mutant the covering tests let live is confirmed: suite runs the
                            rest of the tests (default), covering trusts the covering tests
  --operators default|all   default runs the five gremlins default kinds; all adds the logical,
                            loop-control, assignment and bitwise kinds
  --diff REV                mutate only the lines changed since the git revision REV, such as origin/main
  --tags TAG,...            build tags
  --output FILE             also write a report to FILE: HTML when FILE ends in .html, JSON otherwise
  --matrix                  run every covering test of a mutant and report which tests kill which mutants
  --shard K/N               run only the K-th of N equal parts of the mutants, for N parallel CI jobs
  --verify N                per package, compile N switched mutants on their own and fail when an
                            outcome differs
  --threshold-efficacy P    exit 3 when test efficacy is below P percent
  --memory-limit MIB        stop a test process that holds more than MIB MiB, 0 for no limit; the
                            mutant counts as killed (default 4096)
  --version                 print the version
  --help                    print this help

Flags may come before, between or after the packages; -- ends the flags.
Exit status: 0 done, 1 failed, 2 invalid usage, 3 below --threshold-efficacy.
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
		return exitAfter(printTo(stdout, "gomagi "+Version+"\n"), ExitOK)
	case "help", "--help", "-h":
		return exitAfter(printTo(stdout, usage), ExitOK)
	}
	return diagnose(stderr, ExitUsage, fmt.Sprintf("unknown command %q; see gomagi --help", args[0]))
}

type runFlags struct {
	workers   int
	tags      string
	output    string
	threshold float64
	memory    uint64
	verify    int
	confirm   string
	diff      string
	matrix    bool
	operators string
	shard     string
	patterns  []string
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
	fs.StringVar(&f.operators, "operators", "default", "")
	fs.StringVar(&f.output, "output", "", "")
	fs.Float64Var(&f.threshold, "threshold-efficacy", 0, "")
	fs.StringVar(&f.confirm, "confirm", "suite", "")
	fs.StringVar(&f.diff, "diff", "", "")
	fs.BoolVar(&f.matrix, "matrix", false, "")
	fs.IntVar(&f.verify, "verify", 0, "")
	fs.Uint64Var(&f.memory, "memory-limit", 4096, "")
	fs.StringVar(&f.shard, "shard", "", "")
	if err := singleDash(fs, args); err != nil {
		return nil, err
	}
	for {
		if err := fs.Parse(args); err != nil {
			return nil, flagError(err)
		}
		rest := fs.Args()
		if len(rest) == 0 {
			return f, nil
		}
		if len(rest) < len(args) && args[len(args)-len(rest)-1] == "--" {
			f.patterns = append(f.patterns, rest...)
			return f, nil
		}
		f.patterns = append(f.patterns, rest[0])
		args = rest[1:]
	}
}

// singleDash rejects a flag written with one dash, which the flag package
// would accept, so that only the two-dash spelling of the help works.
func singleDash(fs *flag.FlagSet, args []string) error {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "--":
			return nil
		case arg == "-h":
			continue
		case strings.HasPrefix(arg, "--"):
			// The value of a flag that takes one may start with a dash.
			if fl := fs.Lookup(strings.TrimPrefix(arg, "--")); fl != nil && !isSwitch(fl) {
				i++
			}
		case len(arg) > 1 && arg[0] == '-':
			name, _, _ := strings.Cut(arg[1:], "=")
			return usageError(fmt.Sprintf("unknown flag %s; flags start with --, as in --%s%s", arg, name, seeHelp))
		}
	}
	return nil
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
		// singleDash already rejected the one-dash spelling.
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
	opts, err := f.options(ctx, stderr)
	if err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	opts.Shard = shard
	start := time.Now()
	pkgs, err := engine.Run(ctx, opts)
	if err != nil && len(pkgs) == 0 {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	// Report what finished, then what failed.
	if err := f.report(stdout, opts.Dir, pkgs, time.Since(start)); err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	if err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
	if eff := report.Count(pkgs).Efficacy(); f.threshold > 0 && eff < f.threshold {
		return diagnose(stderr, ExitThreshold, fmt.Sprintf("test efficacy %.2f%% is below %.2f%%", eff, f.threshold))
	}
	return ExitOK
}

// check validates the flags that take one of a few words or a K/N pair.
func (f *runFlags) check() (engine.Shard, error) {
	if f.confirm != "suite" && f.confirm != "covering" {
		return engine.Shard{}, fmt.Errorf("--confirm must be suite or covering, not %q", f.confirm)
	}
	if f.operators != "default" && f.operators != "all" {
		return engine.Shard{}, fmt.Errorf("--operators must be default or all, not %q", f.operators)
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

var operators = map[string]mutant.Operators{"default": mutant.DefaultOperators, "all": mutant.AllOperators}

// options turns the parsed flags into engine options for the current
// directory, reading the git diff when --diff names a revision.
func (f *runFlags) options(ctx context.Context, progress io.Writer) (engine.Options, error) {
	patterns := f.patterns
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	dir, err := os.Getwd()
	if err != nil {
		return engine.Options{}, fmt.Errorf("working directory: %w", err)
	}
	opts := engine.Options{
		Dir: dir, Patterns: patterns, Tags: f.tags, Operators: operators[f.operators],
		Workers: max(1, f.workers), Progress: progress,
		MemoryLimit: f.memory << 20, Verify: f.verify, SkipSuite: f.confirm == "covering", Matrix: f.matrix,
	}
	if f.diff != "" {
		changed, err := diff.Since(ctx, dir, f.diff)
		if err != nil {
			return engine.Options{}, err
		}
		opts.Include = changed.Contains
	}
	return opts, nil
}

// report writes the summary to stdout and, with --output, the JSON report.
func (f *runFlags) report(stdout io.Writer, dir string, pkgs []engine.Package, elapsed time.Duration) error {
	if err := report.Text(stdout, dir, pkgs, elapsed); err != nil {
		return err
	}
	if f.matrix {
		if err := report.Matrix(stdout, pkgs); err != nil {
			return err
		}
	}
	if f.output == "" {
		return nil
	}
	return writeReport(f.output, dir, pkgs, elapsed)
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

// writeReport writes the JSON report to path, or the HTML report when path
// ends in .html.
func writeReport(path, root string, pkgs []engine.Package, elapsed time.Duration) error {
	file, err := os.Create(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	if strings.EqualFold(filepath.Ext(path), ".html") {
		err = report.HTML(file, root, pkgs, elapsed, os.ReadFile)
	} else {
		err = report.JSON(file, root, pkgs, elapsed)
	}
	if err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close report: %w", err)
	}
	return nil
}
