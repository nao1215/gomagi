package docgen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestDocsMatchTheCode runs gomagi on a fixture and changes the working
// directory meanwhile, so it does not run in parallel.
func TestDocsMatchTheCode(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	problems, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range problems {
		t.Error(p)
	}
}

func TestGomagiFlags(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		text string
		want []string
	}{
		{"an inline flag", "Use `--min-score` or `--output report.html`.", []string{"--min-score", "--output"}},
		{"a flag with a value", "`--shard=1/4` splits it.", []string{"--shard"}},
		{"a gomagi command line", "gomagi run --diff origin/main --min-score 80 ./...", []string{"--diff", "--min-score"}},
		{"a workflow step", "      - run: gomagi run --covering-only ./...", []string{"--covering-only"}},
		{"another command's flags", "cosign verify-blob checksums.txt \\\n  --certificate-oidc-issuer x", nil},
		{"text outside code", "Use --nothing here, and `go test` there.", nil},
		{"the end of the flags and the decrement operator", "`--` ends the flags; `++` and `--` swap.", nil},
		{"an inline flag after a command line", "gomagi run --diff main ./...\nUse `--workers N`.", []string{"--diff", "--workers"}},
		{"flags named from a to z", "`--alpha` and `--zulu`, not `--Upper` or `--1`.", []string{"--alpha", "--zulu"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := gomagiFlags(c.text); !slices.Equal(got, c.want) {
				t.Errorf("gomagiFlags = %q, want %q", got, c.want)
			}
		})
	}
}

func TestFlagsReadTheHelp(t *testing.T) {
	t.Parallel()
	flags, err := flags()
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]flag{}
	for _, f := range flags {
		byName[f.Name] = f
	}
	if f := byName["--memory-limit"]; f.Usage != "--memory-limit MIB" || f.Meaning == "" {
		t.Errorf("--memory-limit = %+v", f)
	}
	if _, ok := byName["--help"]; !ok {
		t.Error("--help is missing")
	}
}

func TestCheckReportsDrift(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	files := map[string]string{
		"README.md":                       "<!-- BEGIN GENERATED: mutants -->\nstale\n<!-- END GENERATED: mutants -->\nUse `--operators all`.\n",
		"website/content/command-line.md": "## Exit status\n\n| Code | Meaning |\n|---|---|\n| 0 | done |\n| 1 | failed |\n",
	}
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	problems, err := Check(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"README.md: out of date; run make docs",
		"README.md: names --operators, which gomagi does not have",
		"website/content/command-line.md: documents exit codes [0 1], gomagi has [0 1 2 3]",
	}
	if !slices.Equal(problems, want) {
		t.Errorf("Check =\n%q\nwant\n%q", problems, want)
	}
}

func TestSyncRejectsMismatchedMarkers(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("<!-- BEGIN GENERATED: flags -->\n<!-- END GENERATED: mutants -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sync(root, "README.md"); err == nil || !strings.Contains(err.Error(), `section "flags" ends with "mutants"`) {
		t.Errorf("Sync = %v", err)
	}
}

// TestOutputOfAFailingRun changes the working directory, so it does not run
// in parallel.
func TestOutputOfAFailingRun(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := output(root, "testdata/mixed"); err == nil {
		t.Error("Output of a module whose tests fail succeeded")
	}
}

func TestBrieflyKeepsWhatSetsTheGoToolsApart(t *testing.T) {
	t.Parallel()
	features := "| Feature | gomagi | gremlins 1 | gomu 2 | PIT 3 |\n|---|---|---|---|---|\n" +
		"| theirs | partial | no | yes [^how] | no |\n| alone | yes [^why] | no | partial | yes |\n| shared | yes | yes | no | no |\n" +
		"| missing | no | no | no | yes |\n\n[^why]: Because.\n[^how]: So.\n"
	brief := "| Feature | gomagi | gremlins 1 | gomu 2 |\n|---|---|---|---|\n| alone | yes | no | partial |\n| theirs | partial | no | yes |\n"
	if got := briefly("features", features); got != brief {
		t.Errorf("briefly(features) = %q, want %q", got, brief)
	}
	speed := "Measured on a day.\n\nFaster.\n\n[github.com/a/b](https://x/b) at 1234567\n\n" +
		"| Tool | Wall time | Mutants |\n|---|---:|---:|\n| gomagi v1 | 1.0s | 3 |\n| gomagi v1 `--covering-only` | 0.9s | 3 |\n" +
		"| other 2 | 1m00s | 4 |\n| other 2 with --flag | 2m00s | 4 |\n\n[github.com/c/d](https://x/d) at 89abcde\n\n" +
		"| Tool | Wall time | Mutants |\n|---|---:|---:|\n| gomagi v1 | 2.0s | 5 |\n| other 2 | 3m00s | 6 |\n"
	want := "| Package | gomagi v1 | other 2 | gomagi is faster by |\n|---|---:|---:|---|\n| [a/b](https://x/b) | 1.0s | 1m00s | 60x |\n| [c/d](https://x/d) | 2.0s | 3m00s | 90x |\n"
	if got := briefly("speed", speed); got != want {
		t.Errorf("briefly(speed) = %q, want %q", got, want)
	}
	// A default run that left no report gives way to the run with a
	// longer limit, marked.
	stood := "Measured.\n\n[github.com/a/b](https://x/b) at 1234567\n\n| Tool | Wall time | Mutants |\n|---|---:|---:|\n" +
		"| gomagi v1 | 2.0s | 3 |\n| other 2 | 10.0s | no report (exit=3) |\n| other 2 with --timeout-coefficient 10 | 1m00s | 4 |\n"
	if got := briefly("speed", stood); !strings.Contains(got, "| 2.0s | 1m00s † | 30x |") || !strings.Contains(got, "† The tool stops") {
		t.Errorf("briefly(speed) with a stand-in = %q", got)
	}
	// A run stopped at the limit gives a lower bound.
	capped := strings.Replace(stood, "| 1m00s | 4 |", "| >1h | stopped at the limit |", 1)
	if got := briefly("speed", capped); !strings.Contains(got, "| 2.0s | >1h † | >1800x |") || !strings.Contains(got, "one-hour limit") {
		t.Errorf("briefly(speed) with a run stopped at the limit = %q", got)
	}
}

func TestExitCodesReadsATableOfOneColumn(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	path := filepath.Join(root, filepath.FromSlash(exitCodePage))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("## Exit status\n\n| Code |\n|---|\n| 0 |\n| 3 |\n\n## Next\n\n| 9 |\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	codes, err := exitCodes(root)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 3}; !slices.Equal(codes, want) {
		t.Errorf("exitCodes = %v, want %v", codes, want)
	}
}

func TestRatioHandlesMissingAndBoundaryMeasurements(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ base, other, want string }{
		{"1s", "9.9s", "9.9x"}, {"1s", "10s", "10x"}, {"2s", ">1h", ">1800x"}, {"", "1s", "-"}, {"1s", "", "-"}, {"0s", "1s", "-"}, {"1s", "0s", "0.0x"},
	} {
		if got := ratio(c.base, c.other); got != c.want {
			t.Errorf("ratio(%q,%q)=%q, want %q", c.base, c.other, got, c.want)
		}
	}
}

func TestFeaturesBriefKeepsAnEmptyTable(t *testing.T) {
	t.Parallel()
	text := "| Feature | gomagi | gremlins |\n|---|---|---|\n"
	if got := featuresBrief(text); got != text {
		t.Errorf("featuresBrief=%q, want %q", got, text)
	}
}

func TestSpeedRowsIgnoresTextAndIncompleteTables(t *testing.T) {
	t.Parallel()
	text := "| before package | 1s | 2 |\n[github.com/a/b](https://example.com/b) at abc123\nshort\nnot a table|1s|2\n| incomplete |\n| Tool | Time | Mutants |\n| gomagi v1 | 2s | 3 |\n"
	tools, rows := speedRows(text)
	if !slices.Equal(tools, []string{"gomagi v1"}) || len(rows) != 1 || len(rows[0].times) != 1 || rows[0].times["gomagi v1"] != "2s" {
		t.Errorf("tools=%v rows=%+v", tools, rows)
	}
}

// TestKindsBriefCountsAndKeepsTheGoTools: opt-in counts as made in full,
// a partial cell as made in part, a tool for another language goes, and an
// escaped bar stays inside its cell.
func TestKindsBriefCountsAndKeepsTheGoTools(t *testing.T) {
	t.Parallel()
	kinds := "| Change | gomagi | gomu 1 | ooze 2 |\n|---|---|---|---|\n" +
		"| `a \\|\\| b` swaps | yes | partial: some | yes |\n| `x` goes | opt-in | no | no |\n"
	want := "| Tool | Kinds it makes in full | Kinds it makes in part |\n|---|---:|---:|\n" +
		"| gomagi | 2 | 0 |\n| gomu 1 | 0 | 1 |\n\n" +
		"| Change | gomagi | gomu 1 |\n|---|---|---|\n| `a \\|\\| b` swaps | yes | partial: some |\n| `x` goes | opt-in | no |\n"
	if got := briefly("kinds", kinds); got != want {
		t.Errorf("briefly(kinds) =\n%s\nwant\n%s", got, want)
	}
}
