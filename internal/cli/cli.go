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

const usage = `gomagi runs mutation testing on Go packages.

Usage:
  gomagi run [flags] [packages]
  gomagi version

Packages are go package patterns such as ./... (the default) or ./shell.

Flags of run:
`

// Run executes the command line args and returns the exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return exitAfter(printTo(stderr, usage), ExitUsage)
	}
	switch args[0] {
	case "run":
		return run(ctx, args[1:], stdout, stderr)
	case "version":
		return exitAfter(printTo(stdout, "gomagi "+Version+"\n"), ExitOK)
	case "-h", "--help", "help":
		f := newRunFlags(stdout)
		f.fs.Usage()
		return exitAfter(f.usageErr, ExitOK)
	}
	return diagnose(stderr, ExitUsage, fmt.Sprintf("unknown command %q; run gomagi help", args[0]))
}

type runFlags struct {
	fs        *flag.FlagSet
	usageErr  error
	workers   int
	timeout   float64
	tags      string
	output    string
	threshold float64
	memory    uint64
	verify    int
	confirm   string
	diff      string
	matrix    bool
	operators string
}

func newRunFlags(out io.Writer) *runFlags {
	f := &runFlags{fs: flag.NewFlagSet("run", flag.ContinueOnError)}
	f.fs.SetOutput(out)
	f.fs.IntVar(&f.workers, "workers", runtime.NumCPU()/2, "test binaries run at the same time")
	f.fs.Float64Var(&f.timeout, "timeout-coefficient", 10, "multiplier on the unmutated test time before a mutant counts as timed out")
	f.fs.StringVar(&f.tags, "tags", "", "comma-separated build tags")
	f.fs.StringVar(&f.operators, "operators", "default", `"default" for the five gremlins default kinds, "all" to add logical, loop-control, assignment and bitwise kinds`)
	f.fs.StringVar(&f.output, "output", "", "also write a JSON report to this file")
	f.fs.Float64Var(&f.threshold, "threshold-efficacy", 0, "exit 3 when test efficacy is below this percentage")
	f.fs.StringVar(&f.confirm, "confirm", "suite", `how a mutant the covering tests let live is confirmed: "suite" runs every test, "covering" trusts the covering tests`)
	f.fs.StringVar(&f.diff, "diff", "", "mutate only the lines changed since this git revision, such as origin/main")
	f.fs.BoolVar(&f.matrix, "matrix", false, "run every covering test of a mutant and report which tests kill which mutants")
	f.fs.IntVar(&f.verify, "verify", 0, "per package, compile this many switched mutants on their own and fail if an outcome differs")
	f.fs.Uint64Var(&f.memory, "memory-limit", 4096, "stop a mutant whose test process holds more than this many MiB, 0 for no limit; such a mutant counts as killed")
	f.fs.Usage = func() {
		if _, err := fmt.Fprint(f.fs.Output(), usage); err != nil {
			f.usageErr = err
			return
		}
		f.fs.PrintDefaults()
	}
	return f
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	f := newRunFlags(stderr)
	if err := f.fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitAfter(f.usageErr, ExitOK)
		}
		return ExitUsage
	}
	if f.confirm != "suite" && f.confirm != "covering" {
		return diagnose(stderr, ExitUsage, fmt.Sprintf("--confirm must be suite or covering, not %q", f.confirm))
	}
	if f.operators != "default" && f.operators != "all" {
		return diagnose(stderr, ExitUsage, fmt.Sprintf("--operators must be default or all, not %q", f.operators))
	}
	opts, err := f.options(ctx, stderr)
	if err != nil {
		return diagnose(stderr, ExitFailure, err.Error())
	}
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

var operators = map[string]mutant.Operators{"default": mutant.DefaultOperators, "all": mutant.AllOperators}

// options turns the parsed flags into engine options for the current
// directory, reading the git diff when --diff names a revision.
func (f *runFlags) options(ctx context.Context, progress io.Writer) (engine.Options, error) {
	patterns := f.fs.Args()
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	dir, err := os.Getwd()
	if err != nil {
		return engine.Options{}, fmt.Errorf("working directory: %w", err)
	}
	opts := engine.Options{
		Dir: dir, Patterns: patterns, Tags: f.tags, Operators: operators[f.operators],
		Workers: max(1, f.workers), TimeoutCoefficient: f.timeout, Progress: progress,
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
	return writeJSON(f.output, dir, pkgs, elapsed)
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

func writeJSON(path, root string, pkgs []engine.Package, elapsed time.Duration) error {
	file, err := os.Create(filepath.Clean(path))
	if err != nil {
		return fmt.Errorf("create report: %w", err)
	}
	if err := report.JSON(file, root, pkgs, elapsed); err != nil {
		return errors.Join(err, file.Close())
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close report: %w", err)
	}
	return nil
}
