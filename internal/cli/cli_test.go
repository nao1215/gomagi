package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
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
		{"help lists the run flags", []string{"help"}, ExitOK, "  --threshold-efficacy P", ""},
		{"--help", []string{"--help"}, ExitOK, "  --workers N", ""},
		{"an unknown command", []string{"mutate"}, ExitUsage, "", "gomagi: unknown command \"mutate\"; see gomagi --help\n"},
		{"an unknown flag", []string{"run", "--nope"}, ExitUsage, "", "gomagi: unknown flag --nope; see gomagi --help\n"},
		{"a single-dash flag", []string{"run", "-workers", "2"}, ExitUsage, "", "gomagi: unknown flag -workers; flags start with --, as in --workers; see gomagi --help\n"},
		{"a flag without its value", []string{"run", "--workers"}, ExitUsage, "", "gomagi: --workers needs a value; see gomagi --help\n"},
		{"a flag with an invalid value", []string{"run", "--workers=many"}, ExitUsage, "", "gomagi: --workers has an invalid value; see gomagi --help\n"},
		{"a value given to a switch", []string{"run", "--matrix=yes"}, ExitUsage, "", "gomagi: --matrix has an invalid value; see gomagi --help\n"},
		{"run --help", []string{"run", "--help"}, ExitOK, "  --confirm suite|covering", ""},
		{"an unknown --confirm", []string{"run", "--confirm", "maybe"}, ExitUsage, "", "gomagi: --confirm must be suite or covering, not \"maybe\"\n"},
		{"--shard of a part past the count", []string{"run", "--shard", "5/4"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"5/4\"\n"},
		{"--shard without a count", []string{"run", "--shard", "2"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"2\"\n"},
		{"--shard counted from 0", []string{"run", "--shard=0/4"}, ExitUsage, "", "gomagi: --shard must be K/N with K from 1 to N, not \"0/4\"\n"},
		{"a flag after a package", []string{"run", ".", "--confirm=maybe"}, ExitUsage, "", "gomagi: --confirm must be suite or covering, not \"maybe\"\n"},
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

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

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
	code := Run(context.Background(), []string{"run", "--workers", "2", "--memory-limit", "256", "--threshold-efficacy", "95", "--matrix", "--output", report, "."}, &stdout, &stderr)
	if code != ExitThreshold {
		t.Fatalf("code = %d, want %d\nstderr: %s", code, ExitThreshold, stderr.String())
	}
	for _, want := range []string{"Killed: 20, Lived: 2, Not covered: 2", "Kills by test (example.com/calc):"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
		}
	}
	b, err := os.ReadFile(report) //nolint:gosec // a file this test wrote.
	if err != nil {
		t.Fatal(err)
	}
	var r struct {
		Killed int `json:"mutants_killed"`
	}
	if err := json.Unmarshal(b, &r); err != nil || r.Killed != 20 {
		t.Errorf("report killed = %d, %v", r.Killed, err)
	}
}

// FuzzParseRun checks that any command line either is rejected or yields
// packages that were all on it, in order.
func FuzzParseRun(f *testing.F) {
	f.Add("--workers\x002\x00./a\x00--confirm=covering\x00--\x00--b")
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
