package report

import (
	"fmt"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/engine"
)

func TestWriteMarkdownShowsTheVerdictAndEachLivedMutant(t *testing.T) {
	t.Parallel()
	pkgs := []engine.Package{{ImportPath: "example.com/flags", Mutants: []engine.Mutant{
		{Kind: "CONDITIONALS_BOUNDARY", File: "/m/flag.go", Line: 412, From: "<", To: "<=", Status: engine.Lived, CoveredBy: []string{"TestParse", "TestArgs", "TestMore"}},
		{Kind: "CONDITIONALS_NEGATION", File: "/m/flag.go", Line: 412, From: "<", To: ">=", Status: engine.Killed},
		{Kind: "CHANGE_STRINGS", File: "/m/auth/token.go", Line: 9, From: "\"a`b\"", To: "\"\"", Status: engine.Lived, Critical: true, CoveredBy: []string{"TestToken"}},
		{Kind: "ARITHMETIC_BASE", File: "/m/flag.go", Line: 30, From: "+", To: "-", Status: engine.Lived},
		{Kind: "ARITHMETIC_BASE", File: "/m/flag.go", Line: 31, From: "+", To: "-", Status: engine.NotCovered},
	}}}
	o := Markdown{Root: "/m", Version: "v0.8.0", MinScore: 90, Link: func(path string, line int) string {
		return fmt.Sprintf("https://github.com/o/r/blob/abc/%s#L%d", path, line)
	}}
	var b strings.Builder
	if err := WriteMarkdown(&b, o, pkgs); err != nil {
		t.Fatal(err)
	}
	want := `<!-- gomagi -->
## Mutation testing

3 of 4 mutants lived, below --min-score 90 (score 25.0%).

- [auth/token.go:9](https://github.com/o/r/blob/abc/auth/token.go#L9) ` + "``\"a`b\"`` to `\"\"`" + `, covered by TestToken
- [flag.go:30](https://github.com/o/r/blob/abc/flag.go#L30) ` + "`+` to `-`" + `
- [flag.go:412](https://github.com/o/r/blob/abc/flag.go#L412) ` + "`<` to `<=`" + `, covered by TestParse +2

---

Reported by [gomagi](https://github.com/nao1215/gomagi) v0.8.0
`
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

func TestVerdict(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		o    Markdown
		t    Totals
		want string
	}{
		{"no mutant", Markdown{}, Totals{}, "No mutant."},
		{"no mutant on a diff", Markdown{Diff: true}, Totals{}, "No mutant on the changed lines."},
		{"none ran", Markdown{MinScore: 80}, Totals{Total: 3, NotCovered: 3}, "No mutant was killed or lived: not covered 3; --min-score 80 fails."},
		{"none ended", Markdown{}, Totals{Total: 3, TimedOut: 2, NotViable: 1}, "No mutant was killed or lived: timed out 2, not viable 1."},
		{"none viable", Markdown{MinCoverage: 80}, Totals{Total: 1, NotViable: 1}, "No mutant was killed or lived: not viable 1."},
		{"one ran and timed out", Markdown{MinCoverage: 80}, Totals{Total: 2, TimedOut: 1, NotCovered: 1}, "No mutant was killed or lived: not covered 1, timed out 1. Mutant coverage 50.0% is below --min-coverage 80."},
		{"all killed", Markdown{MinScore: 87.5}, Totals{Total: 4, Killed: 4}, "None of 4 mutants lived, meets --min-score 87.5 (score 100.0%)."},
		{"a score that rounds to the threshold", Markdown{MinScore: 66.7}, Totals{Total: 3, Killed: 2, Lived: 1}, "1 of 3 mutants lived, below --min-score 66.7 (score 66.67%)."},
		{"a score that meets the threshold and rounds below it", Markdown{MinScore: 83.33}, Totals{Total: 6, Killed: 5, Lived: 1}, "1 of 6 mutants lived, meets --min-score 83.33 (score 83.33%)."},
		{"a score fifteen digits do not tell apart", Markdown{MinScore: 1.754385964912281}, Totals{Total: 57, Killed: 1, Lived: 56}, "56 of 57 mutants lived, below --min-score 1.754385964912281 (score 1.7543859649122806%)."},
		{"a coverage that rounds to the threshold", Markdown{MinCoverage: 66.7}, Totals{Total: 3, Killed: 2, NotCovered: 1}, "None of 2 mutants lived (score 100.0%). Mutant coverage 66.67% is below --min-coverage 66.7."},
		{"one", Markdown{}, Totals{Total: 1, Lived: 1}, "1 of 1 mutant lived (score 0.0%)."},
		{"diff", Markdown{Diff: true}, Totals{Total: 2, Killed: 1, Lived: 1}, "1 of 2 mutants on the changed lines lived (score 50.0%)."},
		{"low coverage", Markdown{MinCoverage: 80}, Totals{Total: 4, Killed: 1, NotCovered: 3}, "None of 1 mutant lived (score 100.0%). Mutant coverage 25.0% is below --min-coverage 80."},
		{"enough coverage", Markdown{MinCoverage: 20}, Totals{Total: 4, Killed: 1, NotCovered: 3}, "None of 1 mutant lived (score 100.0%)."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := verdict(c.o, c.t); got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestWriteMarkdownFoldsAndCapsALongList: past twenty the lived mutants
// fold away, and a list longer than a comment holds ends with how many it
// leaves out, the folding still closed.
func TestWriteMarkdownFoldsAndCapsALongList(t *testing.T) {
	t.Parallel()
	lived := func(n int, from string) []engine.Package {
		p := engine.Package{}
		for i := range n {
			p.Mutants = append(p.Mutants, engine.Mutant{File: "/m/a.go", Line: i + 1, From: from, To: "x", Status: engine.Lived})
		}
		return []engine.Package{p}
	}
	var b strings.Builder
	if err := WriteMarkdown(&b, Markdown{Root: "/m"}, lived(25, "y")); err != nil {
		t.Fatal(err)
	}
	if got := b.String(); strings.Count(got, "\n- ") != 25 || !strings.Contains(got, "- a.go:20 `y` to `x`\n\n<details><summary>5 more lived mutants</summary>\n\n- a.go:21 ") || !strings.Contains(got, "</details>") {
		t.Errorf("25 lived mutants:\n%s", got)
	}
	b.Reset()
	if err := WriteMarkdown(&b, Markdown{Root: "/m"}, lived(400, strings.Repeat("z", 500))); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	if len(got) > 65536 || !strings.Contains(got, " more lived mutants are not shown.") || !strings.Contains(got, "</details>") || !strings.HasSuffix(got, "Reported by [gomagi](https://github.com/nao1215/gomagi) \n") {
		t.Errorf("400 long lived mutants: %d characters, ending\n%s", len(got), got[max(0, len(got)-400):])
	}
}

func TestCode(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"a < b":      "`a < b`",
		"x\n\ty":     "`x y`",
		"":           "nothing",
		"a`b":        "``a`b``",
		"`raw`":      "`` `raw` ``",
		"a``b":       "```a``b```",
		"err != nil": "`err != nil`",
	} {
		if got := code(in); got != want {
			t.Errorf("code(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestWriteMarkdownTruncatesBeforeTheFold(t *testing.T) {
	t.Parallel()
	var p engine.Package
	path := "/m/" + strings.Repeat("long-directory/", 230) + "a.go"
	for i := range markdownShown + 1 {
		p.Mutants = append(p.Mutants, engine.Mutant{File: path, Line: i + 1, From: "+", To: "-", Status: engine.Lived})
	}
	var b strings.Builder
	if err := WriteMarkdown(&b, Markdown{Root: "/m"}, []engine.Package{p}); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	if !strings.Contains(got, "mutants are not shown.") || strings.Contains(got, "</details>") {
		t.Errorf("unexpected truncated report ending: %q", got[len(got)-160:])
	}
}

func TestWriteMarkdownWarnsOfSlowTests(t *testing.T) {
	t.Parallel()
	pkgs := []engine.Package{
		{ImportPath: "example.com/m/p", Module: "example.com/m", Warnings: []string{"TestSlow takes 10s alone", "TestWait takes 6s alone"}, Mutants: []engine.Mutant{{Status: engine.Killed}}},
		{ImportPath: "example.com/m", Module: "example.com/m", Warnings: []string{"TestRoot takes 8s alone"}},
	}
	var b strings.Builder
	if err := WriteMarkdown(&b, Markdown{Version: "v0.10.0"}, pkgs); err != nil {
		t.Fatal(err)
	}
	want := "<!-- gomagi -->\n## Mutation testing\n\nNone of 1 mutant lived (score 100.0%).\n\n" +
		"> [!WARNING]\n> These tests may take most of the run:\n>\n" +
		"> - `p`: TestSlow takes 10s alone\n> - `p`: TestWait takes 6s alone\n> - `.`: TestRoot takes 8s alone\n" +
		"\n---\n\nReported by [gomagi](https://github.com/nao1215/gomagi) v0.10.0\n"
	if b.String() != want {
		t.Errorf("got\n%s\nwant\n%s", b.String(), want)
	}
}

// TestWriteMarkdownKeepsWarningsWithinTheLimit: the warnings come under the
// verdict, at most markdownWarnings of them, and count toward the size of
// the comment, so a long list of lived mutants still fits.
func TestWriteMarkdownKeepsWarningsWithinTheLimit(t *testing.T) {
	t.Parallel()
	var pkgs []engine.Package
	for i := range 60 {
		p := engine.Package{ImportPath: fmt.Sprintf("example.com/m/p%d", i), Module: "example.com/m"}
		for j := range 3 {
			p.Warnings = append(p.Warnings, fmt.Sprintf("Test%d takes 10s %s", j, strings.Repeat("w", 300)))
		}
		for j := range 8 {
			p.Mutants = append(p.Mutants, engine.Mutant{File: "/m/a.go", Line: i*10 + j + 1, From: strings.Repeat("z", 500), To: "x", Status: engine.Lived})
		}
		pkgs = append(pkgs, p)
	}
	var b strings.Builder
	if err := WriteMarkdown(&b, Markdown{Root: "/m"}, pkgs); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	if len(got) > 65536 {
		t.Errorf("%d characters, over the limit of a comment", len(got))
	}
	if n := strings.Count(got, "\n> - "); n != markdownWarnings {
		t.Errorf("%d warnings shown, want %d", n, markdownWarnings)
	}
	if !strings.Contains(got, "> 170 more in the log of the run.\n") {
		t.Errorf("the warnings left out are not counted:\n%s", got[:min(len(got), 3000)])
	}
	if strings.Index(got, "[!WARNING]") > strings.Index(got, "\n- ") {
		t.Error("the warnings do not come before the lived mutants")
	}
}

// TestVerdictOfARunThatFailed: the packages that finished can meet
// --min-score while the run failed, and the report must not pass it.
func TestVerdictOfARunThatFailed(t *testing.T) {
	t.Parallel()
	got := verdict(Markdown{MinScore: 80, Failed: true}, Totals{Total: 4, Killed: 4})
	want := "The run failed, and this is what finished before it. None of 4 mutants lived (score 100.0%)."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	got = verdict(Markdown{MinScore: 80, Failed: true}, Totals{Total: 4, Killed: 1, Lived: 3})
	want = "The run failed, and this is what finished before it. 3 of 4 mutants lived, below --min-score 80 (score 25.0%)."
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestWriteMarkdownCountsBothMutantsOfAFoldedLine: two mutants that share
// a line of the list are two lived mutants in what the fold says it holds.
func TestWriteMarkdownCountsBothMutantsOfAFoldedLine(t *testing.T) {
	t.Parallel()
	var ms []engine.Mutant
	for i := range markdownShown + 1 {
		file := fmt.Sprintf("/m/f%02d.go", i)
		ms = append(ms,
			engine.Mutant{Kind: removeBlocks, File: file, Line: 3, Column: 1, From: "{ return 1 }", To: "{}", Status: engine.Lived},
			engine.Mutant{Kind: zeroReturns, File: file, Line: 3, Column: 1, From: "return 1", To: "return 0", Status: engine.Lived})
	}
	var b strings.Builder
	if err := WriteMarkdown(&b, Markdown{Root: "/m"}, []engine.Package{{Mutants: ms}}); err != nil {
		t.Fatal(err)
	}
	if strings.Count(b.String(), "\n- ") != markdownShown+1 {
		t.Fatalf("the pairs do not share a line each:\n%s", b.String())
	}
	if !strings.Contains(b.String(), "<summary>2 more lived mutants</summary>") {
		t.Errorf("the fold does not count both mutants of its line:\n%s", b.String())
	}
}
