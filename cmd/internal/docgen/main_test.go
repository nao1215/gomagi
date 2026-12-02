package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestCheckPassesOnThisRepository calls check rather than run: a mutant of
// run's flag handling would otherwise rewrite the repository's own README
// and website, which lie outside the package and its guard.
func TestCheckPassesOnThisRepository(t *testing.T) {
	t.Parallel()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	if code := check(root, &stderr); code != 0 {
		t.Errorf("docgen --check = %d:\n%s", code, stderr.String())
	}
}

func TestFailReportsTheError(t *testing.T) {
	t.Parallel()
	var stderr bytes.Buffer
	if code := fail(&stderr, errTest); code != 1 || stderr.String() != "docgen: broken\n" {
		t.Errorf("fail = %d, %q", code, stderr.String())
	}
}

type testError string

func (e testError) Error() string { return string(e) }

const errTest = testError("broken")

// TestRunRewritesTheGeneratedSections works in a directory of its own
// and changes the working directory, so it does not run in parallel.
func TestRunRewritesTheGeneratedSections(t *testing.T) {
	root := staleDocs(t)
	t.Chdir(root)
	var stderr bytes.Buffer
	if code := run(nil, &stderr); code != 0 {
		t.Fatalf("docgen = %d:\n%s", code, stderr.String())
	}
	b, err := os.ReadFile(filepath.Join(root, "README.md")) // #nosec G304 -- a file this test wrote
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "| `ARITHMETIC_BASE` |") || strings.Contains(string(b), "stale") {
		t.Errorf("README.md was not rewritten:\n%s", b)
	}
	if code := run([]string{"--check"}, &stderr); code != 0 {
		t.Errorf("docgen --check after docgen = %d:\n%s", code, stderr.String())
	}
}

// TestRunReportsABrokenSection works in a directory of its own and changes
// the working directory, so it does not run in parallel.
func TestRunReportsABrokenSection(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("<!-- BEGIN GENERATED: nothing -->\n<!-- END GENERATED: nothing -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(root)
	for _, args := range [][]string{nil, {"--check"}} {
		var stderr bytes.Buffer
		if code := run(args, &stderr); code != 1 || !strings.Contains(stderr.String(), `no generated section "nothing"`) {
			t.Errorf("docgen %v = %d, %q", args, code, stderr.String())
		}
	}
}

// staleDocs writes, in a new directory, documentation whose generated
// section is out of date, and returns the directory.
func staleDocs(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range map[string]string{
		"README.md":                       staleREADME,
		"website/content/page.md":         "Use `--workers N`.\n",
		"bench/compare/features.md":       "| a |\n",
		"website/content/command-line.md": "## Exit status\n\n| Code | Meaning |\n|---|---|\n| 0 | done |\n| 1 | failed |\n| 2 | usage |\n| 3 | score |\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const staleREADME = "# x\n\n<!-- BEGIN GENERATED: mutants -->\nstale\n<!-- END GENERATED: mutants -->\n"

// TestRunCheckRewritesNothing works in a directory of its own and changes
// the working directory, so it does not run in parallel.
func TestRunCheckRewritesNothing(t *testing.T) {
	root := staleDocs(t)
	t.Chdir(root)
	var stderr bytes.Buffer
	if code := run([]string{"--check"}, &stderr); code != 1 || stderr.String() != "README.md: out of date; run make docs\n" {
		t.Errorf("docgen --check = %d, %q", code, stderr.String())
	}
	b, err := os.ReadFile(filepath.Join(root, "README.md")) // #nosec G304 -- a file this test wrote
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != staleREADME {
		t.Errorf("docgen --check rewrote README.md:\n%s", b)
	}
}

// failingWriter fails every write, like a closed stderr.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errTest }

func TestCheckFailsOnAClosedStderr(t *testing.T) {
	t.Parallel()
	if code := check(staleDocs(t), failingWriter{}); code != 2 {
		t.Errorf("check to a closed stderr = %d, want 2", code)
	}
}
