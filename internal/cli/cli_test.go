package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
	"github.com/nao1215/gomagi/internal/mutant"
	"github.com/nao1215/gomagi/internal/report"
)

func TestRunCommands(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{"no command prints usage", nil, ExitUsage, "", "Usage: gomagi run [flags] [packages]"},
		{"version", []string{"version"}, ExitOK, "gomagi devel\n", ""},
		{"--version", []string{"--version"}, ExitOK, "gomagi devel\n", ""},
		{"help lists the run flags", []string{"help"}, ExitOK, "  --min-score P", ""},
		{"--help", []string{"--help"}, ExitOK, "  --workers N", ""},
		{"help explains the score gate when no mutant has a score", []string{"run", "--help"}, ExitOK, "with P > 0, a run with mutants but none killed or lived also exits 3", ""},
		{"an unknown command", []string{"mutate"}, ExitUsage, "", "gomagi: unknown command \"mutate\"; see gomagi --help\n"},
		{"an unknown flag", []string{"run", "--nope"}, ExitUsage, "", "gomagi: unknown flag --nope; see gomagi --help\n"},
		{"a single-dash flag", []string{"run", "-workers", "2"}, ExitUsage, "", "gomagi: unknown flag -workers; flags start with --, as in --workers; see gomagi --help\n"},
		{"a single-dash flag after -h", []string{"run", "-h", "-workers", "2"}, ExitUsage, "", "gomagi: unknown flag -workers; flags start with --, as in --workers; see gomagi --help\n"},
		{"a flag without its value", []string{"run", "--workers"}, ExitUsage, "", "gomagi: --workers needs a value; see gomagi --help\n"},
		{"opposite suite flags", []string{"run", "--covering-only", "--whole-suite"}, ExitUsage, "", "gomagi: --covering-only and --whole-suite cannot be used together; see gomagi --help\n"},
		{"opposite suite flags before --", []string{"run", "--whole-suite", "--covering-only", "--", "."}, ExitUsage, "", "gomagi: --covering-only and --whole-suite cannot be used together; see gomagi --help\n"},
		{"a flag with an invalid value", []string{"run", "--workers=many"}, ExitUsage, "", "gomagi: --workers has an invalid value; see gomagi --help\n"},
		{"a value given to a switch", []string{"run", "--matrix=yes"}, ExitUsage, "", "gomagi: --matrix has an invalid value; see gomagi --help\n"},
		{"run --help", []string{"run", "--help"}, ExitOK, "  --covering-only", ""},
		{"a removed flag", []string{"run", "--operators", "all"}, ExitUsage, "", "gomagi: unknown flag --operators; see gomagi --help\n"},
		{"--shard of a part past the count", []string{"run", "--shard", "5/4"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"5/4\"\n"},
		{"--shard without a count", []string{"run", "--shard", "2"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"2\"\n"},
		{"--min-score that is not a number", []string{"run", "--min-score", "NaN"}, ExitUsage, "", "gomagi: --min-score must be a percentage from 0 to 100, not NaN\n"},
		{"--min-score above 100", []string{"run", "--min-score", "101"}, ExitUsage, "", "gomagi: --min-score must be a percentage from 0 to 100, not 101\n"},
		{"--min-coverage below 0", []string{"run", "--min-coverage", "-1"}, ExitUsage, "", "gomagi: --min-coverage must be a percentage from 0 to 100, not -1\n"},
		{"--memory-limit past what bytes can hold", []string{"run", "--memory-limit", "17592186044416"}, ExitUsage, "", "gomagi: --memory-limit must be at most 17592186044415 MiB\n"},
		{"--shard counted from 0", []string{"run", "--shard=0/4"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"0/4\"\n"},
		{"a flag after a package", []string{"run", ".", "--shard=9/2"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"9/2\"\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), c.args, &stdout, &stderr)
			if code != c.code || !strings.Contains(stdout.String(), c.stdout) || !strings.Contains(stderr.String(), c.stderr) {
				t.Errorf("Run(%q) = %d\nstdout %q\nstderr %q\nwant %d, stdout containing %q, stderr containing %q", c.args, code, stdout.String(), stderr.String(), c.code, c.stdout, c.stderr)
			}
		})
	}
}

func TestParseRunTakesFlagsAnywhere(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		args     []string
		workers  int
		patterns []string
	}{
		{"flags before the packages", []string{"--workers", "3", "./a", "./b"}, 3, []string{"./a", "./b"}},
		{"flags between and after the packages", []string{"./a", "--workers=3", "./b"}, 3, []string{"./a", "./b"}},
		{"-- ends the flags", []string{"--workers", "3", "--", "--workers"}, 3, []string{"--workers"}},
		{"no packages", []string{"--workers", "3"}, 3, nil},
		{"flags before and after a package", []string{"--workers", "3", "./a", "--matrix"}, 3, []string{"./a"}},
		{"-- keeps every later argument as a package", []string{"--", "./a", "--matrix"}, runtime.NumCPU() / 2, []string{"./a", "--matrix"}},
		{"a lone dash is a package", []string{"-"}, runtime.NumCPU() / 2, []string{"-"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f, err := parseRun(c.args)
			if err != nil {
				t.Fatal(err)
			}
			if f.workers != c.workers || !reflect.DeepEqual(f.patterns, c.patterns) {
				t.Errorf("parseRun(%q) = workers %d, packages %q; want %d, %q", c.args, f.workers, f.patterns, c.workers, c.patterns)
			}
		})
	}
}

// failingWriter fails every write, like a closed stdout.
type failingWriter struct{}

var errClosed = errors.New("closed")

func (failingWriter) Write([]byte) (int, error) { return 0, errClosed }

func TestRunReportsAFailedWrite(t *testing.T) {
	t.Parallel()
	if code := Run(context.Background(), []string{"version"}, failingWriter{}, failingWriter{}); code != ExitFailure {
		t.Errorf("version to a closed stdout = %d, want %d", code, ExitFailure)
	}
}

// TestRunOnFixture changes the working directory, so it does not run in
// parallel with the other tests of the package.
func TestRunOnFixture(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	report := filepath.Join(t.TempDir(), "report.json")
	var stdout, stderr bytes.Buffer
	code := Run(context.Background(), []string{"run", "--workers", "2", "--memory-limit", "256", "--min-score", "96", "--matrix", "--output", report, "."}, &stdout, &stderr)
	if code != ExitThreshold {
		t.Fatalf("code = %d, want %d\nstderr: %s", code, ExitThreshold, stderr.String())
	}
	for _, want := range []string{"Killed: 22, Lived: 1, Not covered: 2", "Kills by test (example.com/calc):"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
		}
	}
	b, err := os.ReadFile(report) // #nosec G304 -- a file this test wrote.
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Files map[string]struct {
			Mutants []struct {
				Status string `json:"status"`
			} `json:"mutants"`
		} `json:"files"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	killed := 0
	for _, f := range r.Files {
		for _, m := range f.Mutants {
			if m.Status == "Killed" {
				killed++
			}
		}
	}
	if killed != 22 {
		t.Errorf("the report lists %d killed mutants, want 22", killed)
	}
}

// FuzzParseRun checks that any command line either is rejected or yields
// packages that were all on it, in order.
func FuzzParseRun(f *testing.F) {
	f.Add("--workers\x002\x00./a\x00--covering-only\x00--\x00--b")
	f.Add("-workers=2\x00.")
	f.Add("--shard\x001/2\x00--matrix\x00./...")
	f.Fuzz(func(t *testing.T, line string) {
		args := strings.Split(line, "\x00")
		r, err := parseRun(args)
		if err != nil {
			return
		}
		rest := args
		for _, p := range r.patterns {
			i := slices.Index(rest, p)
			if i < 0 {
				t.Fatalf("package %q is not on the command line %q", p, args)
			}
			rest = rest[i+1:]
		}
	})
}

func TestWriteReportToAMissingDirectory(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"report.json", "report.html", "report.md"} {
		path := filepath.Join(t.TempDir(), "missing", name)
		if err := writeReport(path, report.Markdown{Root: t.TempDir()}, nil, time.Second); err == nil {
			t.Errorf("writeReport(%s) succeeded", path)
		}
	}
}

// TestRunDefaultsToEveryPackage changes the working directory, so it does
// not run in parallel with the other tests of the package.
func TestRunDefaultsToEveryPackage(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "order"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--workers", "1", "--tags", "unused"}, &stdout, &stderr); code != ExitOK {
		t.Fatalf("code = %d\nstderr: %s", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "example.com/order: 1 mutants") {
		t.Errorf("./... did not reach the package:\n%s", stderr.String())
	}
}

func TestJudgeMutantCoverage(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		minScore float64
		minCover float64
		totals   report.Totals
		code     int
		stderr   string
	}{
		{"no threshold", 0, 0, report.Totals{NotCovered: 5}, ExitOK, ""},
		{"at the threshold", 0, 75, report.Totals{Killed: 2, Lived: 1, NotCovered: 1}, ExitOK, ""},
		{"timed out mutants are covered", 0, 75, report.Totals{Killed: 1, TimedOut: 2, NotCovered: 1}, ExitOK, ""},
		{"below the threshold", 0, 76, report.Totals{Killed: 2, Lived: 1, NotCovered: 1}, ExitThreshold, "mutant coverage 75.00% is below --min-coverage 76.00%"},
		{"no mutant at all", 0, 80, report.Totals{NotViable: 1}, ExitOK, ""},
		{"only lived and not covered", 0, 80, report.Totals{Lived: 2, NotCovered: 1}, ExitThreshold, "mutant coverage 66.67% is below"},
		{"only timed out and not covered", 0, 80, report.Totals{TimedOut: 2, NotCovered: 1}, ExitThreshold, "mutant coverage 66.67% is below"},
		{"only lived and more not covered", 0, 80, report.Totals{Lived: 1, NotCovered: 2}, ExitThreshold, "mutant coverage 33.33% is below"},
		{"both thresholds fail", 90, 90, report.Totals{Killed: 1, Lived: 1, NotCovered: 2}, ExitThreshold, "mutation score 50.00% is below --min-score 90.00%\ngomagi: mutant coverage 50.00% is below --min-coverage 90.00%"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			f := &runFlags{minScore: c.minScore, minCoverage: c.minCover}
			if code := f.judge(&stderr, c.totals); code != c.code || !strings.Contains(stderr.String(), c.stderr) {
				t.Errorf("judge = %d, %q; want %d with %q", code, stderr.String(), c.code, c.stderr)
			}
		})
	}
}

func TestJudge(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		minScore float64
		totals   report.Totals
		code     int
		stderr   string
	}{
		{"no threshold", 0, report.Totals{Lived: 1}, ExitOK, ""},
		{"no threshold and only mutants no test covers", 0, report.Totals{NotCovered: 2}, ExitOK, ""},
		{"a score beside mutants no test covers", 50, report.Totals{Killed: 1, Lived: 1, NotCovered: 1}, ExitOK, ""},
		// Every mutant timed out or failed to build: the gate used to pass.
		{"only mutants that timed out or were not viable", 80, report.Totals{NotViable: 2, TimedOut: 1}, ExitThreshold, "1 timed out and 2 were not viable"},
		{"only mutants that timed out", 80, report.Totals{TimedOut: 4}, ExitThreshold, "4 timed out and 0 were not viable"},
		{"a timed-out mutant beside a killed one", 80, report.Totals{Killed: 1, TimedOut: 4}, ExitOK, ""},
		{"no threshold and only mutants that timed out", 0, report.Totals{TimedOut: 4}, ExitOK, ""},
		{"no mutant at all", 80, report.Totals{}, ExitOK, "nothing to judge"},
		// No test reaches the changed code: the gate used to pass.
		{"only mutants no test covers", 80, report.Totals{NotCovered: 3}, ExitThreshold, "3 mutants are not covered by any test"},
		{"at the threshold", 50, report.Totals{Killed: 1, Lived: 1}, ExitOK, ""},
		{"below the threshold", 51, report.Totals{Killed: 1, Lived: 1}, ExitThreshold, "mutation score 50.00% is below --min-score 51.00%"},
		// 22 of 24 is 91.666…%: two digits would show the same number twice.
		{"below the threshold by a ten billionth", 50.0000000001, report.Totals{Killed: 1, Lived: 1}, ExitThreshold, "mutation score 50.0000000000% is below --min-score 50.0000000001%"},
		{"below the threshold by less than a hundredth", 91.67, report.Totals{Killed: 22, Lived: 2}, ExitThreshold, "mutation score 91.667% is below --min-score 91.670%"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var stderr bytes.Buffer
			f := &runFlags{minScore: c.minScore}
			if code := f.judge(&stderr, c.totals); code != c.code || !strings.Contains(stderr.String(), c.stderr) {
				t.Errorf("judge = %d, %q; want %d with %q", code, stderr.String(), c.code, c.stderr)
			}
		})
	}
}

func TestVersionFallsBackToTheVersionTheGoCommandRecorded(t *testing.T) {
	t.Parallel()
	built := func(v string) *debug.BuildInfo { return &debug.BuildInfo{Main: debug.Module{Version: v}} }
	tests := []struct {
		name string
		set  string
		info *debug.BuildInfo
		ok   bool
		want string
	}{
		{name: "set by ldflags", set: "v0.2.0", info: built("v0.1.0"), ok: true, want: "v0.2.0"},
		{name: "go install with a version", set: "devel", info: built("v0.1.0"), ok: true, want: "v0.1.0"},
		{name: "built in the repository", set: "devel", info: built("(devel)"), ok: true, want: "devel"},
		{name: "no build info", set: "devel", info: nil, ok: false, want: "devel"},
		{name: "empty version", set: "devel", info: built(""), ok: true, want: "devel"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := version(tt.set, tt.info, tt.ok); got != tt.want {
				t.Errorf("version(%q, %v, %v) = %q, want %q", tt.set, tt.info, tt.ok, got, tt.want)
			}
		})
	}
}

func TestCheckAcceptsTheLimits(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		flags runFlags
		want  engine.Shard
	}{
		{"--min-score 100", runFlags{minScore: 100}, engine.Shard{}},
		{"--min-coverage 100", runFlags{minCoverage: 100}, engine.Shard{}},
		{"the largest --memory-limit", runFlags{memory: maxMemoryMiB}, engine.Shard{}},
		{"the first shard", runFlags{shard: "1/2"}, engine.Shard{Index: 1, Count: 2}},
		{"the last shard", runFlags{shard: "2/2"}, engine.Shard{Index: 2, Count: 2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := c.flags.check()
			if err != nil {
				t.Fatal(err)
			}
			if got != c.want {
				t.Errorf("check = %+v, want %+v", got, c.want)
			}
		})
	}
}

// TestParseRunTellsAGivenMemoryLimitFromTheDefault: only a run that names
// no limit takes the one that fits the machine.
func TestParseRunTellsAGivenMemoryLimitFromTheDefault(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--workers", "2", "./..."})
	if err != nil {
		t.Fatal(err)
	}
	if f.memorySet || f.memoryLimit() != engine.DefaultMemoryLimit(2) {
		t.Errorf("without the flag: set %v, limit %d, want the default %d", f.memorySet, f.memoryLimit(), engine.DefaultMemoryLimit(2))
	}
	for _, args := range [][]string{{"--memory-limit", "4096"}, {"--memory-limit=0", "./..."}} {
		f, err := parseRun(args)
		if err != nil {
			t.Fatal(err)
		}
		if !f.memorySet || f.memoryLimit() != f.memory<<20 {
			t.Errorf("%v: set %v, limit %d, want what the flag says", args, f.memorySet, f.memoryLimit())
		}
	}
}

func TestOptions(t *testing.T) {
	t.Parallel()
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Skipf("no cache directory here: %v", err)
	}
	cases := []struct {
		name     string
		flags    runFlags
		patterns []string
		memory   uint64
		cacheDir string
		include  bool
	}{
		{"no packages", runFlags{memory: 256, memorySet: true}, []string{"./..."}, 256 << 20, "", false},
		{"named packages", runFlags{memory: 1, memorySet: true, patterns: []string{"./a"}}, []string{"./a"}, 1 << 20, "", false},
		{"--cache", runFlags{cache: true, memorySet: true}, []string{"./..."}, 0, filepath.Join(cache, "gomagi"), false},
		{"--diff", runFlags{diff: "HEAD", memorySet: true}, []string{"./..."}, 0, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			opts, err := c.flags.options(context.Background(), nil)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(opts.Patterns, c.patterns) || opts.MemoryLimit != c.memory || opts.CacheDir != c.cacheDir || (opts.Include != nil) != c.include {
				t.Errorf("options = patterns %q, memory %d, cache %q, include %v; want %q, %d, %q, %v",
					opts.Patterns, opts.MemoryLimit, opts.CacheDir, opts.Include != nil, c.patterns, c.memory, c.cacheDir, c.include)
			}
		})
	}
}

// TestExcludeLeavesOutTheFilesItMatches: --exclude matches each regular
// expression against the path of a file relative to the directory gomagi
// runs in, with slashes, and leaves out
// the files any of them matches.
func TestExcludeLeavesOutTheFilesItMatches(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--exclude", `\.pb\.go$`, "./...", "--exclude=^cmd/"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err := f.options(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		file string
		want bool
	}{
		{"a.go", true},
		{"api/v1/a.pb.go", false},
		{"cmd/tool/main.go", false},
		{"internal/cmd/run.go", true},
		{"a.pb.go.txt.go", true},
	}
	for _, c := range cases {
		if got := opts.Include(filepath.Join(dir, filepath.FromSlash(c.file)), 1); got != c.want {
			t.Errorf("include %s = %t, want %t", c.file, got, c.want)
		}
	}
}

func TestExcludeRejectsAnInvalidExpression(t *testing.T) {
	t.Parallel()
	_, err := parseRun([]string{"--exclude", "cmd/["})
	if want := "--exclude has an invalid value: error parsing regexp: missing closing ]: `[`" + seeHelp; err == nil || err.Error() != want {
		t.Errorf("parseRun error = %v, want %q", err, want)
	}
}

// TestCriticalTakesPackagePatterns: --critical takes package patterns,
// written as the packages of the command line are, and may repeat; the
// engine resolves them. Without it no package is critical.
func TestCriticalTakesPackagePatterns(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--critical", "./internal/auth/...", "./...", "--critical=./middleware"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err := f.options(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"./internal/auth/...", "./middleware"}; !slices.Equal(opts.Critical, want) {
		t.Errorf("Critical = %q, want %q", opts.Critical, want)
	}
	if want := []string{"./..."}; !slices.Equal(opts.Patterns, want) {
		t.Errorf("Patterns = %q, want %q", opts.Patterns, want)
	}
	plain, err := parseRun([]string{"./..."})
	if err != nil {
		t.Fatal(err)
	}
	if opts, err := plain.options(context.Background(), nil); err != nil || opts.Critical != nil {
		t.Errorf("without --critical: Critical = %q, error %v", opts.Critical, err)
	}
}

// TestCriticalRejectsWhatIsNotAPackagePattern: go list would read a value
// that starts with a dash as its own flag, and a Go file as a package of
// that file alone.
func TestCriticalRejectsWhatIsNotAPackagePattern(t *testing.T) {
	t.Parallel()
	for _, value := range []string{"-m", "./auth/auth_test.go", ""} {
		_, err := parseRun([]string{"--critical", value, "./..."})
		if want := "--critical takes a package pattern, such as ./internal/auth/..., not " + strconv.Quote(value) + seeHelp; err == nil || err.Error() != want {
			t.Errorf("--critical %q: error %v, want %q", value, err, want)
		}
	}
}

// TestExcludeMutatorsTakesKindNames: --exclude-mutators takes the kinds in lower case with
// dashes, comma separated and repeated.
func TestExcludeMutatorsTakesKindNames(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--exclude-mutators", "invert-bitwise,invert-bitwise-assignments", "--exclude-mutators=invert-loopctrl"})
	if err != nil {
		t.Fatal(err)
	}
	opts, err := f.options(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []mutant.Kind{mutant.InvertBitwise, mutant.InvertBitwiseAssignments, mutant.InvertLoopCtrl}; !slices.Equal(opts.Disable, want) {
		t.Errorf("disable = %v, want %v", opts.Disable, want)
	}
}

func TestExcludeMutatorsRejectsAnUnknownKind(t *testing.T) {
	t.Parallel()
	_, err := parseRun([]string{"--exclude-mutators", "invert-bitwise,statement-removal"})
	want := "--exclude-mutators has an unknown kind statement-removal; the kinds are arithmetic-base, conditionals-boundary, conditionals-negation, " +
		"increment-decrement, invert-negatives, invert-logical, invert-loopctrl, invert-assignments, remove-self-assignments, invert-bitwise, invert-bitwise-assignments, remove-calls, zero-returns, remove-blocks, remove-assignments, remove-operands, force-conditions, remove-not, invert-booleans, change-numbers, change-strings, remove-statements, nil-errors, replace-arithmetic, replace-comparisons, replace-bitwise, force-loops, run-now, break-ranges, zero-fields, nil-contexts, unwrap-errors, ignore-recovers, remove-select-cases, negate-conditions, true-returns, detach-contexts, remove-loopctrl, swap-min-max, swap-calls, buffer-channels, empty-returns" + seeHelp
	if err == nil || err.Error() != want {
		t.Errorf("parseRun error = %v, want %q", err, want)
	}
}

// TestIncludeMutatorsAllMakesEveryOptionalKind: all names every kind a run
// leaves out unless asked, and only for --include-mutators.
func TestIncludeMutatorsAllMakesEveryOptionalKind(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--include-mutators", "all"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.optional, mutant.Optional) {
		t.Errorf("optional = %v, want %v", f.optional, mutant.Optional)
	}
	if _, err := parseRun([]string{"--exclude-mutators", "all"}); err == nil || !strings.Contains(err.Error(), "--exclude-mutators has an unknown kind all") {
		t.Errorf("--exclude-mutators all: error = %v, want an unknown kind", err)
	}
}

// TestIncludeMutatorsTakesOnlyTheOptionalKinds: the kinds every run makes
// need no flag, so --include-mutators names only the others.
func TestIncludeMutatorsTakesOnlyTheOptionalKinds(t *testing.T) {
	t.Parallel()
	f, err := parseRun([]string{"--include-mutators", "zero-returns", "--include-mutators", "remove-calls"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []mutant.Kind{mutant.ZeroReturns, mutant.RemoveCalls}; !slices.Equal(f.optional, want) {
		t.Errorf("optional = %v, want %v", f.optional, want)
	}
	_, err = parseRun([]string{"--include-mutators", "invert-bitwise"})
	want := "--include-mutators has an unknown kind invert-bitwise; the kinds are remove-calls, zero-returns, remove-blocks, remove-assignments, remove-operands, force-conditions, remove-not, invert-booleans, change-numbers, change-strings, remove-statements, nil-errors, replace-arithmetic, replace-comparisons, replace-bitwise, force-loops, run-now, break-ranges, zero-fields, nil-contexts, unwrap-errors, ignore-recovers, remove-select-cases, negate-conditions, true-returns, detach-contexts, remove-loopctrl, swap-min-max, swap-calls, buffer-channels, empty-returns" + seeHelp
	if err == nil || err.Error() != want {
		t.Errorf("parseRun error = %v, want %q", err, want)
	}
}

// TestWriteReportToAFullDevice writes each format through a link to
// /dev/full, where every write fails.
func TestWriteReportToAFullDevice(t *testing.T) {
	t.Parallel()
	if _, err := os.Stat("/dev/full"); err != nil {
		t.Skipf("no /dev/full here: %v", err)
	}
	for _, name := range []string{"report.json", "report.html", "report.md"} {
		path := filepath.Join(t.TempDir(), name)
		if err := os.Symlink("/dev/full", path); err != nil {
			t.Skipf("cannot make a symbolic link here: %v", err)
		}
		if err := writeReport(path, report.Markdown{Root: t.TempDir()}, nil, time.Second); err == nil {
			t.Errorf("writeReport(%s) to a full device succeeded", name)
		}
	}
}

// TestRunReportsWhatFinishedBeforeTheFailure changes the working directory,
// so it does not run in parallel with the other tests of the package.
func TestRunReportsWhatFinishedBeforeTheFailure(t *testing.T) {
	cases := []struct {
		name, fixture, pattern string
		stdout, stderr         string
	}{
		{"one package of two fails", "mixed", "./...", "Killed: 1, Lived: 0, Not covered: 0", "gomagi: example.com/mixed/bad: the tests fail before any mutation"},
		{"nothing loads", "calc", "./missing", "", "gomagi: load packages:"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", c.fixture))
			if err != nil {
				t.Fatal(err)
			}
			t.Chdir(dir)
			var stdout, stderr bytes.Buffer
			code := Run(context.Background(), []string{"run", "--workers", "2", c.pattern}, &stdout, &stderr)
			if code != ExitFailure || !strings.Contains(stderr.String(), c.stderr) {
				t.Errorf("code = %d, stderr %q; want %d with %q", code, stderr.String(), ExitFailure, c.stderr)
			}
			if got := stdout.String(); !strings.Contains(got, c.stdout) || (c.stdout == "" && got != "") {
				t.Errorf("stdout = %q, want %q", stdout.String(), c.stdout)
			}
		})
	}
}

// TestPathMatcherResolvesSymbolicLinks: gomagi run in a directory reached
// through a symbolic link gets the files of its packages by their real
// paths; --exclude still matches the path inside the directory.
func TestPathMatcherResolvesSymbolicLinks(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	if err := os.MkdirAll(filepath.Join(target, "auth"), 0o750); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(target, "auth", "token.go")
	if err := os.WriteFile(file, []byte("package auth\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "work")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link: %v", err)
	}
	m := newPathMatcher(link, []*regexp.Regexp{regexp.MustCompile(`^auth/`)})
	for _, path := range []string{file, filepath.Join(link, "auth", "token.go")} {
		if !m.match(path) {
			t.Errorf("%s does not match ^auth/ from %s", path, link)
		}
	}
	if m.match(filepath.Join(target, "other.go")) {
		t.Error("other.go matches ^auth/")
	}
}

// TestActionsWritesTheSummaryAndTheOutputs: in GitHub Actions the Markdown
// report goes to the job summary, its places linked at the head of the
// pull request, and the counts to the step outputs. It sets environment
// variables, so it does not run in parallel.
func TestActionsWritesTheSummaryAndTheOutputs(t *testing.T) {
	dir := t.TempDir()
	event := filepath.Join(dir, "event.json")
	if err := os.WriteFile(event, []byte(`{"pull_request":{"head":{"sha":"headsha"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	summary, outputs := filepath.Join(dir, "summary.md"), filepath.Join(dir, "outputs")
	for k, v := range map[string]string{
		"GITHUB_ACTIONS": "true", "GITHUB_SERVER_URL": "https://github.com", "GITHUB_REPOSITORY": "o/r",
		"GITHUB_SHA": "mergesha", "GITHUB_EVENT_PATH": event, "GITHUB_WORKSPACE": dir,
		"GITHUB_STEP_SUMMARY": summary, "GITHUB_OUTPUT": outputs,
	} {
		t.Setenv(k, v)
	}
	// A # in a directory name would end the path of the URL.
	module := filepath.Join(dir, "module#1")
	pkgs := []engine.Package{{Mutants: []engine.Mutant{
		{File: filepath.Join(module, "a.go"), Line: 7, From: "<", To: "<=", Status: engine.Lived},
		{File: filepath.Join(module, "a.go"), Line: 8, From: "+", To: "-", Status: engine.Killed},
	}}}
	f := &runFlags{minScore: 90}
	var stderr strings.Builder
	if err := f.actions(&stderr, module, pkgs); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(summary) // #nosec G304 -- a file of the test
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "1 of 2 mutants lived, below --min-score 90 (score 50.0%).") ||
		!strings.Contains(string(got), "- [a.go:7](https://github.com/o/r/blob/headsha/module%231/a.go#L7) `<` to `<=`") {
		t.Errorf("summary:\n%s", got)
	}
	out, err := os.ReadFile(outputs) // #nosec G304 -- a file of the test
	if err != nil {
		t.Fatal(err)
	}
	if want := "score=50.00\ncoverage=100.00\nkilled=1\nlived=1\nnot-covered=0\ntimed-out=0\nnot-viable=0\n"; string(out) != want {
		t.Errorf("outputs %q, want %q", out, want)
	}
	if stderr.Len() > 0 {
		t.Errorf("stderr: %s", stderr.String())
	}
	// A summary that cannot be written is noted and fails nothing.
	t.Setenv("GITHUB_STEP_SUMMARY", filepath.Join(dir, "missing", "summary.md"))
	stderr.Reset()
	if err := f.actions(&stderr, module, pkgs); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr.String(), "gomagi: could not write the job summary") {
		t.Errorf("stderr: %q", stderr.String())
	}
}

// TestResolvedThroughALinkAboveAMissingPath: the links above a path that
// does not exist are resolved, as macOS names its temporary directory by
// /var, a link to /private/var.
func TestResolvedThroughALinkAboveAMissingPath(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "real")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "link")); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	base := resolved(dir)
	if got, want := resolved(filepath.Join(dir, "link", "missing", "a.go")), filepath.Join(base, "real", "missing", "a.go"); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestDoubleDashAsFlagValue(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		args     []string
		matrix   bool
		patterns []string
	}{
		{[]string{"--output", "--", ".", "--matrix"}, true, []string{"."}},
		{[]string{"--output", "--", ".", "--", "--matrix"}, false, []string{".", "--matrix"}},
	} {
		f, err := parseRun(tc.args)
		if err != nil {
			t.Fatal(err)
		}
		if f.output != "--" || f.matrix != tc.matrix || !reflect.DeepEqual(f.patterns, tc.patterns) {
			t.Errorf("%q: output %q, matrix %t, packages %q", tc.args, f.output, f.matrix, f.patterns)
		}
	}
}

// TestRunRefusesAReportItCannotWriteBeforeItRuns: a run can take an hour,
// and a report whose directory is missing would fail only after it.
func TestRunRefusesAReportItCannotWriteBeforeItRuns(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	kept := filepath.Join(dir, "kept.json")
	if err := os.WriteFile(kept, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{
		"a directory":         dir,
		"a missing directory": filepath.Join(dir, "missing", "report.json"),
		"a file as directory": filepath.Join(kept, "report.json"),
	} {
		var stdout, stderr bytes.Buffer
		// The package pattern names nothing, so a run that got as far as
		// loading would fail with another message.
		code := Run(context.Background(), []string{"run", "--output", path, "./no/such/package"}, &stdout, &stderr)
		if code != ExitUsage || !strings.Contains(stderr.String(), "--output") {
			t.Errorf("%s: exit %d, stderr %q, want exit %d and a message about --output", name, code, stderr.String(), ExitUsage)
		}
	}
	if err := checkOutput(filepath.Join(dir, "new.json")); err != nil {
		t.Errorf("a new file in a directory that exists: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "new.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the check left new.json behind: %v", err)
	}
	if err := checkOutput(kept); err != nil {
		t.Errorf("a file that exists: %v", err)
	}
	if b, err := os.ReadFile(kept); err != nil || string(b) != "old" { // #nosec G304 -- a file of the test.
		t.Errorf("the check changed kept.json: %q %v", b, err)
	}
	if err := checkOutput(""); err != nil {
		t.Errorf("no report: %v", err)
	}
	if err := checkOutput(os.DevNull); err != nil {
		t.Errorf("the null device: %v", err)
	}
}

// TestRunDoesNotPassAThresholdInTheMarkdownOfAFailedRun changes the working
// directory, so it does not run in parallel with the other tests of the
// package. One package of two fails before any mutation, and the other
// alone meets --min-score.
func TestRunDoesNotPassAThresholdInTheMarkdownOfAFailedRun(t *testing.T) {
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mixed"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	out := filepath.Join(t.TempDir(), "report.md")
	var stdout, stderr bytes.Buffer
	if code := Run(context.Background(), []string{"run", "--workers", "2", "--min-score", "100", "--output", out, "./..."}, &stdout, &stderr); code != ExitFailure {
		t.Fatalf("code = %d, want %d; stderr %q", code, ExitFailure, stderr.String())
	}
	b, err := os.ReadFile(out) // #nosec G304 -- the report this test wrote
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); strings.Contains(got, "meets --min-score") || !strings.Contains(got, "The run failed") {
		t.Errorf("the report of a failed run passes --min-score:\n%s", got)
	}
}
