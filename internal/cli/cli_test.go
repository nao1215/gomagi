package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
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
		{"no command prints usage", nil, ExitUsage, "", "Usage:\n  gomagi run"},
		{"version", []string{"version"}, ExitOK, "gomagi devel\n", ""},
		{"help lists the run flags", []string{"help"}, ExitOK, "-threshold-efficacy", ""},
		{"an unknown command", []string{"mutate"}, ExitUsage, "", "gomagi: unknown command \"mutate\"; run gomagi help\n"},
		{"an unknown flag", []string{"run", "--nope"}, ExitUsage, "", "flag provided but not defined: -nope"},
		{"run --help", []string{"run", "--help"}, ExitOK, "", "-confirm"},
		{"an unknown --confirm", []string{"run", "--confirm", "maybe"}, ExitUsage, "", "gomagi: --confirm must be suite or covering, not \"maybe\"\n"},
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
	for _, want := range []string{"Killed: 21, Lived: 2, Not covered: 2", "Kills by test (example.com/calc):"} {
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
	if err := json.Unmarshal(b, &r); err != nil || r.Killed != 21 {
		t.Errorf("report killed = %d, %v", r.Killed, err)
	}
}
