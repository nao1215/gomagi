package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
	"github.com/nao1215/gomagi/internal/mutant"
)

func results(root string) []engine.Package {
	file := filepath.Join(root, "calc", "calc.go")
	return []engine.Package{{
		ImportPath: "example.com/calc", Module: "example.com/calc", Tests: 3, Build: time.Second,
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
