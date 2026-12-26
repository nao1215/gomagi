package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/nao1215/gomagi/internal/engine"
	"github.com/nao1215/gomagi/internal/mutant"
)

func results(root string) []engine.Package {
	file := filepath.Join(root, "calc", "calc.go")
	return []engine.Package{{
		ImportPath: "example.com/calc", Module: "example.com/calc", Tests: 3, Build: time.Second, Builds: 3, Runs: 11,
		Mutants: []engine.Mutant{
			{ID: 1, Kind: mutant.ConditionalsBoundary, File: file, Line: 3, Column: 7, From: "<", To: "<=", Status: engine.Lived, CoveredBy: []string{"TestClamp", "TestMean"}},
			{ID: 2, Kind: mutant.ConditionalsNegation, File: file, Line: 3, Column: 7, From: "<", To: ">=", Status: engine.Killed, KilledBy: []string{"TestClamp"}, CoveredBy: []string{"TestClamp"}},
			{ID: 3, Kind: mutant.ArithmeticBase, File: file, Line: 9, Column: 3, From: "+", To: "-", Status: engine.NotCovered},
			{ID: 4, Kind: mutant.IncrementDecrement, File: file, Line: 12, Column: 2, From: "--", To: "++", Status: engine.Killed, OutOfMemory: true},
		},
	}}
}

func TestCount(t *testing.T) {
	t.Parallel()
	got := Count(results("/r"))
	want := Totals{Killed: 2, Lived: 1, NotCovered: 1, Total: 4}
	if got != want {
		t.Fatalf("Count = %+v, want %+v", got, want)
	}
	if e := got.Score(); e < 66.66 || e > 66.67 {
		t.Errorf("Score = %v, want 66.67", e)
	}
	if c := got.Coverage(); c != 75 {
		t.Errorf("Coverage = %v, want 75", c)
	}
	if (Totals{}).Score() != 0 || (Totals{}).Coverage() != 0 {
		t.Error("an empty run must report 0, not NaN")
	}
}

func TestText(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := Text(&b, root, results(root), 1500*time.Millisecond, false); err != nil {
		t.Fatal(err)
	}
	want := "LIVED CONDITIONALS_BOUNDARY calc/calc.go:3:7 < -> <= (covered by TestClamp, TestMean)\n\nKilled: 2, Lived: 1, Not covered: 1\nTimed out: 0, Not viable: 0\nMutation score: 66.67%\nMutant coverage: 75.00%\nElapsed: 1.5s\n"
	if b.String() != want {
		t.Errorf("Text:\n%s\nwant:\n%s", b.String(), want)
	}
}

func TestTextInColor(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := Text(&b, root, results(root), 1500*time.Millisecond, true); err != nil {
		t.Fatal(err)
	}
	want := "\x1b[1;31mLIVED\x1b[0m CONDITIONALS_BOUNDARY calc/calc.go:3:7 < -> <= (covered by TestClamp, TestMean)\n\n" +
		"Killed: \x1b[32m2\x1b[0m, Lived: \x1b[1;31m1\x1b[0m, Not covered: 1\n" +
		"Timed out: 0, Not viable: 0\n" +
		"Mutation score: \x1b[1m66.67%\x1b[0m\nMutant coverage: 75.00%\nElapsed: 1.5s\n"
	if b.String() != want {
		t.Errorf("Text:\n%q\nwant:\n%q", b.String(), want)
	}
}

// source stands for os.ReadFile: every file holds the same line.
func source(string) ([]byte, error) { return []byte("package calc\n"), nil }

type strykerReport struct {
	SchemaVersion string `json:"schemaVersion"`
	Files         map[string]struct {
		Language string `json:"language"`
		Source   string `json:"source"`
		Mutants  []struct {
			ID          string `json:"id"`
			MutatorName string `json:"mutatorName"`
			Replacement string `json:"replacement"`
			Location    struct {
				Start, End struct{ Line, Column int }
			} `json:"location"`
			Status       string   `json:"status"`
			StatusReason string   `json:"statusReason"`
			KilledBy     []string `json:"killedBy"`
		} `json:"mutants"`
	} `json:"files"`
	Framework struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"framework"`
	Performance struct {
		Setup      int64 `json:"setup"`
		InitialRun int64 `json:"initialRun"`
		Mutation   int64 `json:"mutation"`
	} `json:"performance"`
}

func TestJSON(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := JSON(&b, root, "v1.2.3", results(root), source); err != nil {
		t.Fatal(err)
	}
	var got strykerReport
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	f, ok := got.Files["calc/calc.go"]
	if len(got.Files) != 1 || !ok || len(f.Mutants) != 4 || f.Language != "go" || f.Source != "package calc\n" {
		t.Fatalf("files = %+v", got.Files)
	}
	m := f.Mutants
	if m[0].Status != "Survived" || m[1].Status != "Killed" || m[1].KilledBy[0] != "TestClamp" || m[2].Status != "NoCoverage" || m[3].StatusReason == "" {
		t.Errorf("mutants = %+v", m)
	}
	if m[3].ID != "4" || m[3].MutatorName != "INCREMENT_DECREMENT" || m[3].Replacement != "++" || m[3].Location.Start.Column != 2 || m[3].Location.End.Column != 4 {
		t.Errorf("mutant 4 = %+v", m[3])
	}
	if got.SchemaVersion != "2" || got.Framework.Name != "gomagi" || got.Framework.Version != "v1.2.3" || got.Performance.Setup != 1000 {
		t.Errorf("report = %+v", got)
	}
}

func TestJSONLocatesTheSourceOfMultilineCalls(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := "package p\r\ntype Box[T any] struct{}\r\nfunc (Box[T]) Use(T) {}\r\nfunc f(b Box[string]) {\r\n\tb.Use(\r\n\t\t\"🚀\")\r\n}\r\n"
	for file, data := range map[string]string{"go.mod": "module example.com/p\ngo 1.21\n", "p.go": src} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	pkgs, err := engine.Run(t.Context(), engine.Options{Dir: dir, Patterns: []string{"."}, Workers: 1, Enable: []mutant.Kind{mutant.RemoveCalls}})
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	if err := JSON(&b, dir, "test", pkgs, os.ReadFile); err != nil {
		t.Fatal(err)
	}
	var r jsonReport
	if err := json.Unmarshal(b.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	f := r.Files["p.go"]
	if f == nil || len(f.Mutants) != 1 {
		t.Fatalf("unexpected report: %s", &b)
	}
	want := jsonLocation{Start: jsonPosition{Line: 5, Column: 2}, End: jsonPosition{Line: 6, Column: 8}}
	if got := f.Mutants[0].Location; got != want {
		t.Errorf("location = %+v, want %+v", got, want)
	}
}

func TestMatrix(t *testing.T) {
	t.Parallel()
	pkgs := []engine.Package{{
		ImportPath: "example.com/calc",
		TestNames:  []string{"TestNothing", "TestA", "TestB"},
		Mutants: []engine.Mutant{
			{Status: engine.Killed, KilledBy: []string{"TestA", "TestB"}},
			{Status: engine.Killed, KilledBy: []string{"TestB"}},
			{Status: engine.Lived},
		},
	}}
	var b bytes.Buffer
	if err := Matrix(&b, pkgs); err != nil {
		t.Fatal(err)
	}
	want := "\nKills by test (example.com/calc):\n" +
		"  TestB                                       2 killed,    1 only by this test\n" +
		"  TestA                                       1 killed,    0 only by this test\n" +
		"  TestNothing                                 0 killed,    0 only by this test\n"
	if b.String() != want {
		t.Errorf("Matrix:\n%q\nwant:\n%q", b.String(), want)
	}
}

// failingWriter fails every write, like a closed stdout.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("closed") }

func TestReportsFailOnAClosedWriter(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	read := func(string) ([]byte, error) { return nil, errors.New("unreadable") }
	writers := map[string]func() error{
		"Text":   func() error { return Text(failingWriter{}, root, results(root), time.Second, false) },
		"JSON":   func() error { return JSON(failingWriter{}, root, "devel", results(root), source) },
		"Matrix": func() error { return Matrix(failingWriter{}, results(root)) },
		"HTML":   func() error { return HTML(failingWriter{}, root, results(root), time.Second, false, read) },
	}
	for name, write := range writers {
		if err := write(); err == nil {
			t.Errorf("%s to a closed writer succeeded", name)
		}
	}
}

func TestJSONWritesAnEmptyFilesObjectForARunWithoutMutants(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := JSON(&b, "/m", "devel", []engine.Package{{ImportPath: "example.com/m/zap", Module: "example.com/m"}}, source); err != nil {
		t.Fatal(err)
	}
	// The schema requires files; a null would stop readers that iterate
	// over it.
	if !strings.Contains(b.String(), `"files": {}`) {
		t.Errorf("the report does not hold an empty files object:\n%s", b.String())
	}
}

func TestCharColumn(t *testing.T) {
	t.Parallel()
	// The last line has no newline after it, so it is the last element
	// the split yields.
	src := "x := \"é\" + y\n\ts := \"😀\" + z"
	cases := []struct {
		name            string
		line, col, want int
	}{
		{"a two-byte letter counts once", 1, 11, 10},
		{"the first column", 1, 1, 1},
		{"an emoji counts as two UTF-16 units", 2, 13, 11},
		{"the end of the last line", 2, 17, 15},
		{"one past the end of a line", 2, 18, 18},
		{"a line past the end", 3, 4, 4},
		{"line 0", 0, 11, 11},
		{"no column", 1, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := charColumn(src, c.line, c.col); got != c.want {
				t.Errorf("charColumn(%d, %d) = %d, want %d", c.line, c.col, got, c.want)
			}
		})
	}
}

func TestJSONSumsPerformanceAndSortsMutants(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	a, b := filepath.Join(root, "a.go"), filepath.Join(root, "b.go")
	pkgs := []engine.Package{
		{Build: 1 * time.Millisecond, Coverage: 2 * time.Millisecond, Mutation: 3 * time.Millisecond, Mutants: []engine.Mutant{
			{Kind: mutant.ArithmeticBase, File: b, Line: 1, Column: 1, From: "+", To: "-", Status: engine.Killed},
			{Kind: mutant.ArithmeticBase, File: a, Line: 2, Column: 5, From: "+", To: "-", Status: engine.Killed},
		}},
		{Build: 10 * time.Millisecond, Coverage: 20 * time.Millisecond, Mutation: 30 * time.Millisecond, Mutants: []engine.Mutant{
			{Kind: mutant.ArithmeticBase, File: a, Line: 2, Column: 1, From: "+", To: "-", Status: engine.Lived},
			{Kind: mutant.ArithmeticBase, File: a, Line: 1, Column: 9, From: "+", To: "-", Status: engine.Lived},
		}},
	}
	var out bytes.Buffer
	if err := JSON(&out, root, "devel", pkgs, source); err != nil {
		t.Fatal(err)
	}
	var got strykerReport
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, name := range []string{"a.go", "b.go"} {
		for _, m := range got.Files[name].Mutants {
			order = append(order, fmt.Sprintf("%s %s:%d:%d", m.ID, name, m.Location.Start.Line, m.Location.Start.Column))
		}
	}
	want := []string{"1 a.go:1:9", "2 a.go:2:1", "3 a.go:2:5", "4 b.go:1:1"}
	if !slices.Equal(order, want) {
		t.Errorf("mutants %q, want %q", order, want)
	}
	if p := got.Performance; p.Setup != 11 || p.InitialRun != 22 || p.Mutation != 33 {
		t.Errorf("performance %+v, want 11, 22 and 33 ms", p)
	}
}

func TestJSONFailsOnAnUnreadableSource(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	read := func(string) ([]byte, error) { return nil, errors.New("unreadable") }
	if err := JSON(&bytes.Buffer{}, root, "devel", results(root), read); err == nil || !strings.Contains(err.Error(), "unreadable") {
		t.Errorf("error %v, want the read error", err)
	}
}

func TestJSONNumbersMutantsInFileOrder(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	pkgs := results(root)
	pkgs[0].Mutants = append(pkgs[0].Mutants, engine.Mutant{ID: 5, Kind: mutant.ArithmeticBase, File: filepath.Join(root, "calc", "a.go"), Line: 1, Column: 1, From: "+", To: "-", Status: engine.NotViable})
	var b bytes.Buffer
	if err := JSON(&b, root, "devel", pkgs, source); err != nil {
		t.Fatal(err)
	}
	var got strykerReport
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	a := got.Files["calc/a.go"].Mutants
	if len(got.Files) != 2 || len(a) != 1 || a[0].ID != "1" || a[0].Status != "CompileError" || got.Files["calc/calc.go"].Mutants[0].ID != "2" {
		t.Errorf("files %+v", got.Files)
	}
}

// TestJSONMatchesItsGolden fixes every field of the JSON report, which
// other tools read.
func TestJSONMatchesItsGolden(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := JSON(&b, root, "v1.2.3", results(root), source); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "report.json.golden")
	if *update {
		if err := os.WriteFile(golden, b.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden) // #nosec G304 -- a fixed file of this package.
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(b.Bytes(), want) {
		t.Errorf("JSON differs from %s; run go test ./internal/report -update and review the diff\n%s", golden, b.String())
	}
}

// TestJSONAgreesWithCount: whatever the results, the report lists each
// mutant once, under its file, with the status Count counts it under.
func TestJSONAgreesWithCount(t *testing.T) {
	t.Parallel()
	statuses := []engine.Status{engine.Killed, engine.Lived, engine.NotCovered, engine.TimedOut, engine.NotViable}
	kinds := []mutant.Kind{mutant.ArithmeticBase, mutant.ConditionalsBoundary, mutant.InvertLogical}
	rapid.Check(t, func(t *rapid.T) {
		root := filepath.FromSlash("/r")
		var pkgs []engine.Package
		for p := range rapid.IntRange(0, 3).Draw(t, "packages") {
			pkg := engine.Package{ImportPath: "example.com/p" + strconv.Itoa(p), Module: "example.com"}
			for i := range rapid.IntRange(0, 6).Draw(t, "mutants") {
				pkg.Mutants = append(pkg.Mutants, engine.Mutant{
					ID:     i + 1,
					Kind:   rapid.SampledFrom(kinds).Draw(t, "kind"),
					File:   filepath.Join(root, "p"+strconv.Itoa(p), rapid.SampledFrom([]string{"a.go", "b.go"}).Draw(t, "file")),
					Line:   rapid.IntRange(1, 50).Draw(t, "line"),
					Status: rapid.SampledFrom(statuses).Draw(t, "status"),
				})
			}
			pkgs = append(pkgs, pkg)
		}
		var b bytes.Buffer
		if err := JSON(&b, root, "devel", pkgs, source); err != nil {
			t.Fatal(err)
		}
		var got strykerReport
		if err := json.Unmarshal(b.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := Count(pkgs)
		listed := Totals{Total: want.Total}
		ids := map[string]bool{}
		for _, f := range got.Files {
			for _, m := range f.Mutants {
				ids[m.ID] = true
				switch m.Status {
				case "Killed":
					listed.Killed++
				case "Survived":
					listed.Lived++
				case "NoCoverage":
					listed.NotCovered++
				case "Timeout":
					listed.TimedOut++
				case "CompileError":
					listed.NotViable++
				}
			}
		}
		if listed != want || len(ids) != want.Total {
			t.Fatalf("listed %+v with %d ids, Count %+v", listed, len(ids), want)
		}
	})
}

func TestTotalsRatios(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		totals          Totals
		score, coverage float64
	}{
		{"killed and lived alike", Totals{Killed: 1, Lived: 1}, 50, 100},
		{"not viable counts as neither", Totals{Killed: 1, NotViable: 2}, 100, 100},
		{"timed out counts as covered", Totals{Killed: 1, TimedOut: 1, NotCovered: 2}, 100, 50},
		{"as many covered as not covered", Totals{Lived: 2, NotCovered: 2}, 0, 50},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := c.totals.Score(); got != c.score {
				t.Errorf("Score = %v, want %v", got, c.score)
			}
			if got := c.totals.Coverage(); got != c.coverage {
				t.Errorf("coverage = %v, want %v", got, c.coverage)
			}
		})
	}
}

// TestTextListsALivedMutantAfterAKilledOne: the lived mutants of a package
// are listed whatever outcome precedes them.
func TestTextListsALivedMutantAfterAKilledOne(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	file := filepath.Join(root, "a.go")
	pkgs := []engine.Package{{Mutants: []engine.Mutant{
		{Kind: mutant.ArithmeticBase, File: file, Line: 1, Column: 2, From: "+", To: "-", Status: engine.Killed},
		{Kind: mutant.ArithmeticBase, File: file, Line: 4, Column: 5, From: "*", To: "/", Status: engine.Lived},
	}}}
	var b bytes.Buffer
	if err := Text(&b, root, pkgs, time.Second, false); err != nil {
		t.Fatal(err)
	}
	if want := "LIVED ARITHMETIC_BASE a.go:4:5 * -> /\n"; !strings.HasPrefix(b.String(), want) {
		t.Errorf("Text:\n%s\nwant it to start with:\n%s", b.String(), want)
	}
}

// TestTextNamesTheTestsThatReachALivedMutant: a LIVED line names the tests
// that ran the mutant and let it live, the first three of them, so the line
// says where a stronger assertion belongs.
func TestTextNamesTheTestsThatReachALivedMutant(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		coveredBy []string
		want      string
	}{
		{"none, as when only the whole suite ran it", nil, "LIVED ARITHMETIC_BASE a.go:4:5 * -> /\n"},
		{"one", []string{"TestA"}, "LIVED ARITHMETIC_BASE a.go:4:5 * -> / (covered by TestA)\n"},
		{"three", []string{"TestA", "TestB", "TestC"}, "LIVED ARITHMETIC_BASE a.go:4:5 * -> / (covered by TestA, TestB, TestC)\n"},
		{"more than three", []string{"TestA", "TestB", "TestC", "TestD", "TestE"}, "LIVED ARITHMETIC_BASE a.go:4:5 * -> / (covered by TestA, TestB, TestC and 2 more)\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := filepath.FromSlash("/r")
			pkgs := []engine.Package{{Mutants: []engine.Mutant{
				{Kind: mutant.ArithmeticBase, File: filepath.Join(root, "a.go"), Line: 4, Column: 5, From: "*", To: "/", Status: engine.Lived, CoveredBy: c.coveredBy},
			}}}
			var b bytes.Buffer
			if err := Text(&b, root, pkgs, time.Second, false); err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(b.String(), c.want) {
				t.Errorf("Text:\n%s\nwant it to start with:\n%s", b.String(), c.want)
			}
		})
	}
}

// TestMatrixKeepsTheOrderOfTestsThatKillAsMany: tests with equal kills are
// listed in the order the package declares them.
func TestMatrixKeepsTheOrderOfTestsThatKillAsMany(t *testing.T) {
	t.Parallel()
	pkgs := []engine.Package{{
		ImportPath: "example.com/calc",
		TestNames:  []string{"TestA", "TestB", "TestC"},
		Mutants: []engine.Mutant{
			{Status: engine.Killed, KilledBy: []string{"TestA", "TestB", "TestC"}},
		},
	}}
	var b bytes.Buffer
	if err := Matrix(&b, pkgs); err != nil {
		t.Fatal(err)
	}
	want := "\nKills by test (example.com/calc):\n" +
		"  TestA                                       1 killed,    0 only by this test\n" +
		"  TestB                                       1 killed,    0 only by this test\n" +
		"  TestC                                       1 killed,    0 only by this test\n"
	if b.String() != want {
		t.Errorf("Matrix:\n%q\nwant:\n%q", b.String(), want)
	}
}

func TestHintsComeBeforeTheTotalsAndInTheJSON(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	pkgs := results(root)
	pkgs[0].Hints = []engine.Hint{{
		Kind: engine.HintBlocking, Mutants: pkgs[0].Mutants[3:], Spent: 2 * time.Second,
		Text: "calc.go:12:2: mutants blocked until the time limit",
	}}
	var b bytes.Buffer
	if err := Text(&b, root, pkgs, time.Second, false); err != nil {
		t.Fatal(err)
	}
	if want := "HINT example.com/calc: calc.go:12:2: mutants blocked until the time limit\n\nKilled:"; !strings.Contains(b.String(), want) {
		t.Errorf("Text:\n%s\nwant it to hold %q", b.String(), want)
	}
	b.Reset()
	if err := JSON(&b, root, "v1", pkgs, source); err != nil {
		t.Fatal(err)
	}
	var r struct {
		Hints []struct {
			Package, Kind, Text string
			Mutants             []string
			SpentMs             int64
		} `json:"hints"`
	}
	if err := json.Unmarshal(b.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if len(r.Hints) != 1 || r.Hints[0].Kind != "blocking-mutants" || r.Hints[0].SpentMs != 2000 || !slices.Equal(r.Hints[0].Mutants, []string{"4"}) {
		t.Errorf("hints %+v", r.Hints)
	}
}

func TestHintsResolveTheFirstMutantAndIgnoreMissingOnes(t *testing.T) {
	t.Parallel()
	ms := []engine.Mutant{{ID: 7, File: "a.go"}, {ID: 7, File: "b.go"}}
	pkgs := []engine.Package{{ImportPath: "p", Hints: []engine.Hint{{Kind: engine.HintBlocking, Mutants: []engine.Mutant{ms[0], ms[1], {ID: 8, File: "a.go"}}}}}}
	got := hints(pkgs, ms)
	if len(got) != 1 || !slices.Equal(got[0].Mutants, []string{"1", "2"}) {
		t.Errorf("hints=%+v", got)
	}
}

// TestAnnotations: each lived mutant becomes a GitHub Actions warning on
// its line, with the path from the workspace root, so it lands on the line
// of the pull request even when gomagi ran in a subdirectory. Characters
// the workflow command syntax reserves are escaped.
func TestAnnotations(t *testing.T) {
	t.Parallel()
	workspace := filepath.FromSlash("/ws")
	pkgs := []engine.Package{{Mutants: []engine.Mutant{
		{Kind: mutant.ArithmeticBase, File: filepath.Join(workspace, "sub", "a.go"), Line: 1, Column: 2, From: "+", To: "-", Status: engine.Killed},
		{Kind: mutant.ConditionalsBoundary, File: filepath.Join(workspace, "sub", "a.go"), Line: 4, Column: 5, From: "<", To: "<=", Status: engine.Lived, CoveredBy: []string{"TestA"}},
		{Kind: mutant.ArithmeticBase, File: filepath.Join(workspace, "sub", "100%,b:c.go"), Line: 7, Column: 1, From: "%", To: "*", Status: engine.Lived},
	}}}
	var b bytes.Buffer
	if err := Annotations(&b, workspace, pkgs); err != nil {
		t.Fatal(err)
	}
	want := "::warning file=sub/a.go,line=4,col=5,title=LIVED CONDITIONALS_BOUNDARY::< -> <= survived the tests (covered by TestA)\n" +
		"::warning file=sub/100%25%2Cb%3Ac.go,line=7,col=1,title=LIVED ARITHMETIC_BASE::%25 -> * survived the tests\n"
	if b.String() != want {
		t.Errorf("Annotations:\n%s\nwant:\n%s", b.String(), want)
	}
}

// TestAnnotationsThroughASymlink: the workspace can be named through a
// symbolic link, as /var is /private/var on macOS, while gomagi names the
// files by the real directory; the path must still start at the workspace.
func TestAnnotationsThroughASymlink(t *testing.T) {
	t.Parallel()
	target := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(target, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	pkgs := []engine.Package{{Mutants: []engine.Mutant{
		{Kind: mutant.ArithmeticBase, File: filepath.Join(target, "sub", "a.go"), Line: 4, Column: 5, From: "*", To: "/", Status: engine.Lived},
	}}}
	var b bytes.Buffer
	if err := Annotations(&b, link, pkgs); err != nil {
		t.Fatal(err)
	}
	if want := "::warning file=sub/a.go,line=4,col=5,"; !strings.HasPrefix(b.String(), want) {
		t.Errorf("Annotations:\n%s\nwant it to start with:\n%s", b.String(), want)
	}
}

// TestTextListsTheCriticalMutantsNoTestCatches: a mutant of a package
// --critical names that survives gets a LIVED line like any other, one that
// no test of its package reached gets a NOT COVERED line after the
// survivors, and the summary counts the mutants of those packages by
// outcome. A run with no such mutant prints neither, as one without
// --critical.
func TestTextListsTheCriticalMutantsNoTestCatches(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	file := filepath.Join(root, "auth.go")
	cases := []struct {
		name    string
		mutants []engine.Mutant
		want    string
	}{
		{
			"critical mutants no test catches, the uncovered after the survivors",
			[]engine.Mutant{
				{Kind: mutant.RemoveBlocks, File: file, Line: 3, Column: 3, From: "if !ok { … }", To: "if !ok {}", Status: engine.Lived, CoveredBy: []string{"TestLogin"}, Critical: true},
				{Kind: mutant.ZeroReturns, File: file, Line: 9, Column: 3, From: "return errNo", To: "return nil", Status: engine.NotCovered, Critical: true},
				{Kind: mutant.ZeroReturns, File: file, Line: 12, Column: 3, From: "return errBad", To: "return nil", Status: engine.Killed, Critical: true},
				{Kind: mutant.ArithmeticBase, File: file, Line: 20, Column: 9, From: "+", To: "-", Status: engine.Lived, Critical: true},
			},
			"LIVED REMOVE_BLOCKS auth.go:3:3 if !ok { … } -> if !ok {} (covered by TestLogin)\n" +
				"LIVED ARITHMETIC_BASE auth.go:20:9 + -> -\n" +
				"NOT COVERED ZERO_RETURNS auth.go:9:3 return errNo -> return nil: the coverage of its package's tests did not record it\n" +
				"\nKilled: 1, Lived: 2, Not covered: 1\nTimed out: 0, Not viable: 0\nMutation score: 33.33%\nMutant coverage: 75.00%\nElapsed: 1s\n" +
				"--critical mutants: 4 (killed 1, survived 2, not covered 1)\n",
		},
		{
			"a mutant that only timed out is counted as such, not as one a test caught",
			[]engine.Mutant{
				{Kind: mutant.RemoveBlocks, File: file, Line: 5, Column: 3, From: "for { … }", To: "for {}", Status: engine.TimedOut, Critical: true},
			},
			"\nKilled: 0, Lived: 0, Not covered: 0\nTimed out: 1, Not viable: 0\nMutation score: 0.00%\nMutant coverage: 100.00%\nElapsed: 1s\n" +
				"--critical mutants: 1 (timed out 1)\n",
		},
		{
			"no critical mutant, no critical line",
			[]engine.Mutant{
				{Kind: mutant.ZeroReturns, File: file, Line: 9, Column: 3, From: "return errNo", To: "return nil", Status: engine.NotCovered},
			},
			"\nKilled: 0, Lived: 0, Not covered: 1\nTimed out: 0, Not viable: 0\nMutation score: 0.00%\nMutant coverage: 0.00%\nElapsed: 1s\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var b bytes.Buffer
			if err := Text(&b, root, []engine.Package{{Mutants: c.mutants}}, time.Second, false); err != nil {
				t.Fatal(err)
			}
			if b.String() != c.want {
				t.Errorf("Text:\n%s\nwant:\n%s", b.String(), c.want)
			}
		})
	}
}

// TestJSONLeavesCriticalSelectionOut: a mutant of a package --critical
// names is reported in the JSON like any other, with no field of gomagi's
// own.
func TestJSONLeavesCriticalSelectionOut(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	file := filepath.Join(root, "auth.go")
	pkgs := []engine.Package{{Mutants: []engine.Mutant{
		{Kind: mutant.ZeroReturns, File: file, Line: 1, Column: 1, From: "package", To: "return nil", Status: engine.Lived, Critical: true},
	}}}
	var b bytes.Buffer
	if err := JSON(&b, root, "v0", pkgs, source); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), `"critical"`) {
		t.Errorf("JSON names the critical selection:\n%s", b.String())
	}
}

// TestReportsSayWhyASurvivorLived: what the recorder saw a survivor do goes
// on its LIVED line, its annotation and its statusReason in the JSON, and a
// survivor the recorder did not run for says nothing.
func TestReportsSayWhyASurvivorLived(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "a.go")
	if err := os.WriteFile(file, []byte("package a\n\nfunc f(a, b int) int {\n\treturn a * b\n}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		effect             engine.Effect
		line, note, reason string
	}{
		{engine.EffectNone, ": its package's tests never made it change a value", ": its package's tests never made it change a value", "its package's tests never made it change a value"},
		{engine.EffectChanged, ": it changed a value in its package's tests, and none failed", ": it changed a value in its package's tests, and none failed", "it changed a value in its package's tests, and none failed"},
		{engine.EffectUnknown, "", "", ""},
	}
	for _, c := range cases {
		pkgs := []engine.Package{{Mutants: []engine.Mutant{
			{Kind: mutant.ArithmeticBase, File: file, Line: 4, Column: 11, From: "*", To: "/", Status: engine.Lived, CoveredBy: []string{"TestA"}, Effect: c.effect},
		}}}
		var text, notes, js bytes.Buffer
		if err := Text(&text, dir, pkgs, time.Second, false); err != nil {
			t.Fatal(err)
		}
		if want := "LIVED ARITHMETIC_BASE a.go:4:11 * -> /" + c.line + " (covered by TestA)\n"; !strings.HasPrefix(text.String(), want) {
			t.Errorf("Text:\n%s\nwant it to start with:\n%s", text.String(), want)
		}
		if err := Annotations(&notes, dir, pkgs); err != nil {
			t.Fatal(err)
		}
		if want := "::warning file=a.go,line=4,col=11,title=LIVED ARITHMETIC_BASE::* -> / survived the tests" + c.note + " (covered by TestA)\n"; notes.String() != want {
			t.Errorf("Annotations:\n%s\nwant:\n%s", notes.String(), want)
		}
		if err := JSON(&js, dir, "devel", pkgs, os.ReadFile); err != nil {
			t.Fatal(err)
		}
		var r struct {
			Files map[string]struct {
				Mutants []struct {
					StatusReason string `json:"statusReason"`
				} `json:"mutants"`
			} `json:"files"`
		}
		if err := json.Unmarshal(js.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if got := r.Files["a.go"].Mutants[0].StatusReason; got != c.reason {
			t.Errorf("statusReason %q, want %q", got, c.reason)
		}
	}
}

// TestReasonOfAKindNotedWhenItRuns: the recorder notes an emptied block
// whenever it runs, so its reason says only that the tests ran it.
func TestReasonOfAKindNotedWhenItRuns(t *testing.T) {
	t.Parallel()
	m := engine.Mutant{Kind: mutant.RemoveBlocks, Status: engine.Lived, Effect: engine.EffectRan}
	if got, want := effectReason(m), "its package's tests ran it, and none failed"; got != want {
		t.Errorf("effectReason = %q, want %q", got, want)
	}
}

// TestTextGivesABlockAndItsReturnOneLine: the REMOVE_BLOCKS mutant of a
// block that starts with a return and the ZERO_RETURNS mutant of that
// return share a line when they end the same way on the same tests;
// otherwise each keeps its own.
func TestTextGivesABlockAndItsReturnOneLine(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	file := filepath.Join(root, "v.go")
	block := engine.Mutant{Kind: mutant.RemoveBlocks, File: file, Line: 7, Column: 3, From: "if err != nil { … }", To: "if err != nil {}", Status: engine.Lived, CoveredBy: []string{"TestV"}, Critical: true}
	zero := engine.Mutant{Kind: mutant.ZeroReturns, File: file, Line: 7, Column: 3, From: "return err", To: "return nil", Status: engine.Lived, CoveredBy: []string{"TestV"}, Critical: true}
	otherTests, killed, uncoveredBlock, uncoveredZero := zero, zero, block, zero
	otherTests.CoveredBy = []string{"TestW"}
	killed.Status = engine.Killed
	uncoveredBlock.Status, uncoveredBlock.CoveredBy = engine.NotCovered, nil
	uncoveredZero.Status, uncoveredZero.CoveredBy = engine.NotCovered, nil
	cases := []struct {
		name    string
		mutants []engine.Mutant
		want    []string
	}{
		{"both lived on the same tests", []engine.Mutant{block, zero}, []string{
			"LIVED REMOVE_BLOCKS v.go:7:3 if err != nil { … } -> if err != nil {}, and ZERO_RETURNS return err -> return nil (covered by TestV)",
		}},
		{"other tests covered the return", []engine.Mutant{block, otherTests}, []string{
			"LIVED REMOVE_BLOCKS v.go:7:3 if err != nil { … } -> if err != nil {} (covered by TestV)",
			"LIVED ZERO_RETURNS v.go:7:3 return err -> return nil (covered by TestW)",
		}},
		{"a test caught the return", []engine.Mutant{block, killed}, []string{
			"LIVED REMOVE_BLOCKS v.go:7:3 if err != nil { … } -> if err != nil {} (covered by TestV)",
		}},
		{"no test reached either", []engine.Mutant{uncoveredBlock, uncoveredZero}, []string{
			"NOT COVERED REMOVE_BLOCKS v.go:7:3 if err != nil { … } -> if err != nil {}, and ZERO_RETURNS return err -> return nil: the coverage of its package's tests did not record it",
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var b bytes.Buffer
			if err := Text(&b, root, []engine.Package{{Mutants: c.mutants}}, time.Second, false); err != nil {
				t.Fatal(err)
			}
			var got []string
			for line := range strings.Lines(b.String()) {
				if strings.HasPrefix(line, "LIVED") || strings.HasPrefix(line, "NOT COVERED") {
					got = append(got, strings.TrimSuffix(line, "\n"))
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("lines:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(c.want, "\n"))
			}
		})
	}
}

func TestMatrixDistinguishesKillingTestsFromAnotherPackage(t *testing.T) {
	t.Parallel()
	pkgs := []engine.Package{{
		ImportPath: "example.com/lib",
		TestNames:  []string{"TestSame"},
		Mutants: []engine.Mutant{
			{Status: engine.Killed, KilledBy: []string{"TestSame"}},
			{Status: engine.Killed, KilledIn: "example.com/app", KilledBy: []string{"TestSame"}},
			{Status: engine.Killed, KilledIn: "example.com/app", KilledBy: []string{"TestOther"}},
		},
	}}
	var out bytes.Buffer
	if err := Matrix(&out, pkgs); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"TestSame", "example.com/app.TestSame", "example.com/app.TestOther"} {
		if !strings.Contains(out.String(), fmt.Sprintf("  %-40s %4d killed, %4d only by this test\n", name, 1, 1)) {
			t.Errorf("missing kill by %s:\n%s", name, out.String())
		}
	}
}
