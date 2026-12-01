package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime/debug"
	"slices"
	"strings"
	"testing"
	"time"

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
		{"an unknown command", []string{"mutate"}, ExitUsage, "", "gomagi: unknown command \"mutate\"; see gomagi --help\n"},
		{"an unknown flag", []string{"run", "--nope"}, ExitUsage, "", "gomagi: unknown flag --nope; see gomagi --help\n"},
		{"a single-dash flag", []string{"run", "-workers", "2"}, ExitUsage, "", "gomagi: unknown flag -workers; flags start with --, as in --workers; see gomagi --help\n"},
		{"a flag without its value", []string{"run", "--workers"}, ExitUsage, "", "gomagi: --workers needs a value; see gomagi --help\n"},
		{"a flag with an invalid value", []string{"run", "--workers=many"}, ExitUsage, "", "gomagi: --workers has an invalid value; see gomagi --help\n"},
		{"a value given to a switch", []string{"run", "--matrix=yes"}, ExitUsage, "", "gomagi: --matrix has an invalid value; see gomagi --help\n"},
		{"run --help", []string{"run", "--help"}, ExitOK, "  --covering-only", ""},
		{"a removed flag", []string{"run", "--operators", "all"}, ExitUsage, "", "gomagi: unknown flag --operators; see gomagi --help\n"},
		{"--shard of a part past the count", []string{"run", "--shard", "5/4"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"5/4\"\n"},
		{"--shard without a count", []string{"run", "--shard", "2"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"2\"\n"},
		{"--min-score that is not a number", []string{"run", "--min-score", "NaN"}, ExitUsage, "", "gomagi: --min-score must be a percentage from 0 to 100, not NaN\n"},
		{"--min-score above 100", []string{"run", "--min-score", "101"}, ExitUsage, "", "gomagi: --min-score must be a percentage from 0 to 100, not 101\n"},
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
	code := Run(context.Background(), []string{"run", "--workers", "2", "--memory-limit", "256", "--min-score", "95", "--matrix", "--output", report, "."}, &stdout, &stderr)
	if code != ExitThreshold {
		t.Fatalf("code = %d, want %d\nstderr: %s", code, ExitThreshold, stderr.String())
	}
	for _, want := range []string{"Killed: 22, Lived: 2, Not covered: 2", "Kills by test (example.com/calc):"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
		}
	}
	b, err := os.ReadFile(report) // #nosec G304 -- a file this test wrote.
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Killed int `json:"mutants_killed"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Killed != 22 {
		t.Errorf("report killed = %d, %v", r.Killed, err)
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
	for _, name := range []string{"report.json", "report.html"} {
		path := filepath.Join(t.TempDir(), "missing", name)
		if err := writeReport(path, t.TempDir(), nil, time.Second); err == nil {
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
		{"nothing to judge", 80, report.Totals{NotViable: 2, TimedOut: 1}, ExitOK, "nothing to judge"},
		{"no mutant at all", 80, report.Totals{}, ExitOK, "nothing to judge"},
		// No test reaches the changed code: the gate used to pass.
		{"only mutants no test covers", 80, report.Totals{NotCovered: 3}, ExitThreshold, "3 mutants are not covered by any test"},
		{"at the threshold", 50, report.Totals{Killed: 1, Lived: 1}, ExitOK, ""},
		{"below the threshold", 51, report.Totals{Killed: 1, Lived: 1}, ExitThreshold, "mutation score 50.00% is below --min-score 51.00%"},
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
