package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"maps"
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
			{ID: 1, Kind: mutant.ConditionalsBoundary, File: file, Line: 3, Column: 7, From: "<", To: "<=", Status: engine.Lived},
			{ID: 2, Kind: mutant.ConditionalsNegation, File: file, Line: 3, Column: 7, From: "<", To: ">=", Status: engine.Killed, KilledBy: []string{"TestClamp"}},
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
	if c := got.coverage(); c != 75 {
		t.Errorf("Coverage = %v, want 75", c)
	}
	if (Totals{}).Score() != 0 || (Totals{}).coverage() != 0 {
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
	want := "LIVED CONDITIONALS_BOUNDARY calc/calc.go:3:7 < -> <=\n\nKilled: 2, Lived: 1, Not covered: 1\nTimed out: 0, Not viable: 0\nMutation score: 66.67%\nMutant coverage: 75.00%\nElapsed: 1.5s\n"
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
	want := "\x1b[1;31mLIVED\x1b[0m CONDITIONALS_BOUNDARY calc/calc.go:3:7 < -> <=\n\n" +
		"Killed: \x1b[32m2\x1b[0m, Lived: \x1b[1;31m1\x1b[0m, Not covered: 1\n" +
		"Timed out: 0, Not viable: 0\n" +
		"Mutation score: \x1b[1m66.67%\x1b[0m\nMutant coverage: 75.00%\nElapsed: 1.5s\n"
	if b.String() != want {
		t.Errorf("Text:\n%q\nwant:\n%q", b.String(), want)
	}
}

func TestJSON(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := JSON(&b, root, results(root), time.Second); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Files []struct {
			Name      string `json:"file_name"`
			Mutations []struct {
				Status      string   `json:"status"`
				KilledBy    []string `json:"killed_by"`
				OutOfMemory bool     `json:"out_of_memory"`
			} `json:"mutations"`
		} `json:"files"`
		Killed     int            `json:"mutants_killed"`
		GoModule   string         `json:"go_module"`
		Total      int            `json:"mutants_total"`
		Statistics map[string]int `json:"mutator_statistics"`
		Efficacy   float64        `json:"test_efficacy"`
		Packages   []struct {
			ImportPath string  `json:"import_path"`
			Build      float64 `json:"build_seconds"`
		} `json:"packages"`
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 1 || got.Files[0].Name != "calc/calc.go" || len(got.Files[0].Mutations) != 4 {
		t.Fatalf("files = %+v", got.Files)
	}
	m := got.Files[0].Mutations
	if m[1].KilledBy[0] != "TestClamp" || !m[3].OutOfMemory || m[2].Status != "NOT COVERED" {
		t.Errorf("mutations = %+v", m)
	}
	if got.GoModule != "example.com/calc" || got.Total != 3 || got.Statistics["conditionals_boundary"] != 1 || got.Statistics["arithmetic_base"] != 1 {
		t.Errorf("gremlins fields = module %q, total %d, statistics %v", got.GoModule, got.Total, got.Statistics)
	}
	if got.Killed != 2 || got.Packages[0].ImportPath != "example.com/calc" || got.Packages[0].Build != 1 {
		t.Errorf("totals = %+v", got)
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
		"JSON":   func() error { return JSON(failingWriter{}, root, results(root), time.Second) },
		"Matrix": func() error { return Matrix(failingWriter{}, results(root)) },
		"HTML":   func() error { return HTML(failingWriter{}, root, results(root), time.Second, read) },
	}
	for name, write := range writers {
		if err := write(); err == nil {
			t.Errorf("%s to a closed writer succeeded", name)
		}
	}
}

// TestJSONNamesKindsAsGremlins: gremlins 0.6 writes the type of a bitwise
// assignment mutant as INVERT_BWASSIGN and counts loop control mutants
// under invert_loop_ctrl, though its other names follow one pattern.
func TestJSONNamesKindsAsGremlins(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	file := filepath.Join(root, "a.go")
	pkgs := []engine.Package{{ImportPath: "example.com/r", Module: "example.com/r", Mutants: []engine.Mutant{
		{ID: 1, Kind: mutant.InvertBitwiseAssignments, File: file, Line: 1, Column: 1, From: "&=", To: "|=", Status: engine.Killed},
		{ID: 2, Kind: mutant.InvertLoopCtrl, File: file, Line: 2, Column: 1, From: "break", To: "continue", Status: engine.Killed},
		{ID: 3, Kind: mutant.InvertLogical, File: file, Line: 3, Column: 1, From: "&&", To: "||", Status: engine.Killed},
	}}}
	var b bytes.Buffer
	if err := JSON(&b, root, pkgs, time.Second); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Files []struct {
			Mutations []struct {
				Type string `json:"type"`
			} `json:"mutations"`
		} `json:"files"`
		Statistics map[string]int `json:"mutator_statistics"`
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var types []string
	for _, m := range got.Files[0].Mutations {
		types = append(types, m.Type)
	}
	if want := []string{"INVERT_BWASSIGN", "INVERT_LOOPCTRL", "INVERT_LOGICAL"}; !slices.Equal(types, want) {
		t.Errorf("types = %q, want %q", types, want)
	}
	if want := map[string]int{"invert_bitwise_assignments": 1, "invert_loop_ctrl": 1, "invert_logical": 1}; !maps.Equal(got.Statistics, want) {
		t.Errorf("statistics = %v, want %v", got.Statistics, want)
	}
}

func TestJSONWritesEmptyListsForARunWithoutMutants(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	if err := JSON(&b, "/m", []engine.Package{{ImportPath: "example.com/m/zap", Module: "example.com/m"}}, time.Second); err != nil {
		t.Fatal(err)
	}
	// Tools that read the gremlins layout iterate over files; a null
	// stops them, as it stopped embargo's mutation gate.
	if !strings.Contains(b.String(), `"files": []`) {
		t.Errorf("the report does not hold an empty files list:\n%s", b.String())
	}
}

func TestJSONSortsFilesAndCountsNotViable(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	pkgs := results(root)
	pkgs[0].Mutants = append(pkgs[0].Mutants, engine.Mutant{ID: 5, Kind: mutant.ArithmeticBase, File: filepath.Join(root, "calc", "a.go"), Line: 1, Column: 1, From: "+", To: "-", Status: engine.NotViable})
	var b bytes.Buffer
	if err := JSON(&b, root, pkgs, time.Second); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Files []struct {
			Name string `json:"file_name"`
		} `json:"files"`
		NotViable int `json:"mutants_not_viable"`
	}
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Files) != 2 || got.Files[0].Name != "calc/a.go" || got.Files[1].Name != "calc/calc.go" || got.NotViable != 1 {
		t.Errorf("files %+v, not viable %d", got.Files, got.NotViable)
	}
}

// TestJSONMatchesItsGolden fixes every field of the JSON report, whose
// gremlins field names other tools read.
func TestJSONMatchesItsGolden(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	if err := JSON(&b, root, results(root), 1500*time.Millisecond); err != nil {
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
// mutant once, under its file, and its totals are those Count gives.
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
		if err := JSON(&b, root, pkgs, time.Second); err != nil {
			t.Fatal(err)
		}
		var got struct {
			Files []struct {
				Name      string `json:"file_name"`
				Mutations []struct {
					Status string `json:"status"`
				} `json:"mutations"`
			} `json:"files"`
			Totals
		}
		if err := json.Unmarshal(b.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		want := Count(pkgs)
		var listed Totals
		for _, f := range got.Files {
			for _, m := range f.Mutations {
				switch engine.Status(m.Status) {
				case engine.Killed:
					listed.Killed++
				case engine.Lived:
					listed.Lived++
				case engine.NotCovered:
					listed.NotCovered++
				case engine.TimedOut:
					listed.TimedOut++
				case engine.NotViable:
					listed.NotViable++
				}
			}
		}
		listed.Total = want.Total
		got.Total = want.Total
		if got.Totals != want || listed != want {
			t.Fatalf("totals %+v, listed %+v, Count %+v", got.Totals, listed, want)
		}
	})
}

func TestTotalsRatios(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name            string
		totals          Totals
		executed        int
		score, coverage float64
	}{
		{"killed and lived alike", Totals{Killed: 1, Lived: 1}, 2, 50, 100},
		{"not viable counts as executed", Totals{Killed: 1, NotViable: 2}, 3, 100, 100},
		{"timed out counts as covered", Totals{Killed: 1, TimedOut: 1, NotCovered: 2}, 1, 100, 50},
		{"as many covered as not covered", Totals{Lived: 2, NotCovered: 2}, 2, 0, 50},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := c.totals.executed(); got != c.executed {
				t.Errorf("executed = %d, want %d", got, c.executed)
			}
			if got := c.totals.Score(); got != c.score {
				t.Errorf("Score = %v, want %v", got, c.score)
			}
			if got := c.totals.coverage(); got != c.coverage {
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
