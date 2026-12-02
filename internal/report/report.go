// Package report writes mutation results as a human summary or as JSON. The
// JSON keeps the field names of the gremlins report, so scripts written for
// gremlins read it unchanged, and adds what gomagi knows beyond them.
package report

import (
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
)

// Totals counts mutants by outcome.
type Totals struct {
	Killed     int `json:"mutants_killed"`
	Lived      int `json:"mutants_lived"`
	NotCovered int `json:"mutants_not_covered"`
	TimedOut   int `json:"mutants_timed_out"`
	NotViable  int `json:"mutants_not_viable"`
	// Total counts every mutant, whatever its outcome.
	Total int `json:"-"`
}

// executed counts the mutants gremlins reports as mutants_total: those that
// compiled and ran to a verdict, plus those that did not compile.
func (t Totals) executed() int {
	return t.Killed + t.Lived + t.NotViable
}

// Score is the mutation score: killed / (killed + lived) in percent. A
// mutant no test reaches does not count; Coverage reports those. The JSON
// report names it test_efficacy, as gremlins does.
func (t Totals) Score() float64 {
	if t.Killed+t.Lived == 0 {
		return 0
	}
	return 100 * float64(t.Killed) / float64(t.Killed+t.Lived)
}

// Coverage is the mutant coverage: the share of the mutants some test
// executed, killed, lived or timed out, in percent, or 0 when no mutant ran
// or went uncovered.
func (t Totals) Coverage() float64 {
	ran := t.Killed + t.Lived + t.TimedOut
	if ran+t.NotCovered == 0 {
		return 0
	}
	return 100 * float64(ran) / float64(ran+t.NotCovered)
}

// Count totals the outcomes of pkgs.
func Count(pkgs []engine.Package) Totals {
	var t Totals
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			t.Total++
			switch m.Status {
			case engine.Killed:
				t.Killed++
			case engine.Lived:
				t.Lived++
			case engine.NotCovered:
				t.NotCovered++
			case engine.TimedOut:
				t.TimedOut++
			case engine.NotViable:
				t.NotViable++
			}
		}
	}
	return t
}

// Text writes the lived mutants and a summary. root is the directory paths
// are shown relative to; color adds terminal colors to the lived mutants and
// the totals.
func Text(w io.Writer, root string, pkgs []engine.Package, elapsed time.Duration, color bool) error {
	paint := func(code, text string) string {
		if !color || code == "" {
			return text
		}
		return code + text + "\x1b[0m"
	}
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			if m.Status != engine.Lived {
				continue
			}
			if _, err := fmt.Fprintf(w, "%s %s %s:%d:%d %s -> %s\n", paint(boldRed, "LIVED"), m.Kind, rel(root, m.File), m.Line, m.Column, m.From, m.To); err != nil {
				return fmt.Errorf("write report: %w", err)
			}
		}
	}
	t := Count(pkgs)
	// A count is colored only when it is not zero, so the eye goes to what
	// needs work.
	when := func(n int, code string) string {
		if n == 0 {
			return strconv.Itoa(n)
		}
		return paint(code, strconv.Itoa(n))
	}
	_, err := fmt.Fprintf(w, "\nKilled: %s, Lived: %s, Not covered: %d\nTimed out: %s, Not viable: %d\nMutation score: %s\nMutant coverage: %.2f%%\nElapsed: %s\n",
		when(t.Killed, green), when(t.Lived, boldRed), t.NotCovered, when(t.TimedOut, yellow), t.NotViable,
		paint(bold, fmt.Sprintf("%.2f%%", t.Score())), t.Coverage(), elapsed.Round(time.Millisecond))
	if err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// Terminal colors of the text summary.
const (
	bold    = "\x1b[1m"
	boldRed = "\x1b[1;31m"
	green   = "\x1b[32m"
	yellow  = "\x1b[33m"
)

type jsonReport struct {
	GoModule     string         `json:"go_module"`
	MutantsTotal int            `json:"mutants_total"`
	Statistics   map[string]int `json:"mutator_statistics"`
	Files        []jsonFile     `json:"files"`
	TestEfficacy float64        `json:"test_efficacy"`
	Coverage     float64        `json:"mutations_coverage"`
	ElapsedTime  float64        `json:"elapsed_time"`
	Packages     []jsonPackage  `json:"packages"`
	Totals
}

type jsonFile struct {
	Name      string         `json:"file_name"`
	Mutations []jsonMutation `json:"mutations"`
}

type jsonMutation struct {
	Type        string   `json:"type"`
	Status      string   `json:"status"`
	Line        int      `json:"line"`
	Column      int      `json:"column"`
	From        string   `json:"from"`
	To          string   `json:"to"`
	KilledBy    []string `json:"killed_by,omitempty"`
	Rebuilt     bool     `json:"rebuilt,omitempty"`
	SuiteOnly   bool     `json:"suite_only,omitempty"`
	OutOfMemory bool     `json:"out_of_memory,omitempty"`
}

type jsonPackage struct {
	ImportPath string  `json:"import_path"`
	Tests      int     `json:"tests"`
	Build      float64 `json:"build_seconds"`
	Coverage   float64 `json:"coverage_seconds"`
	Mutation   float64 `json:"mutation_seconds"`
	Builds     int     `json:"builds"`
	Runs       int     `json:"test_runs"`
}

// JSON writes the results in the gremlins report layout plus gomagi's fields.
func JSON(w io.Writer, root string, pkgs []engine.Package, elapsed time.Duration) error {
	t := Count(pkgs)
	// Files and Packages are empty lists rather than null when nothing
	// was mutated, as the gremlins layout readers expect.
	r := jsonReport{
		Files: []jsonFile{}, Packages: []jsonPackage{},
		MutantsTotal: t.executed(), Statistics: map[string]int{},
		TestEfficacy: t.Score(), Coverage: t.Coverage(), ElapsedTime: elapsed.Seconds(), Totals: t,
	}
	files := map[string]*jsonFile{}
	for _, p := range pkgs {
		if r.GoModule == "" {
			r.GoModule = p.Module
		}
		r.Packages = append(r.Packages, jsonPackage{
			ImportPath: p.ImportPath, Tests: p.Tests,
			Build: p.Build.Seconds(), Coverage: p.Coverage.Seconds(), Mutation: p.Mutation.Seconds(),
			Builds: p.Builds, Runs: p.Runs,
		})
		for _, m := range p.Mutants {
			name := rel(root, m.File)
			f, ok := files[name]
			if !ok {
				f = &jsonFile{Name: name}
				files[name] = f
			}
			r.Statistics[statistic(m.Kind)]++
			f.Mutations = append(f.Mutations, jsonMutation{
				Type: string(m.Kind), Status: string(m.Status), Line: m.Line, Column: m.Column,
				From: m.From, To: m.To, KilledBy: m.KilledBy, Rebuilt: m.Rebuilt, SuiteOnly: m.SuiteOnly, OutOfMemory: m.OutOfMemory,
			})
		}
	}
	for _, f := range files {
		r.Files = append(r.Files, *f)
	}
	sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Name < r.Files[j].Name })
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

func rel(root, path string) string {
	r, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(r)
}

// Matrix writes, per package, how many mutants each test kills and how many
// of those no other test kills. A test that kills nothing alone adds no
// detection the rest of the suite lacks; a test that kills nothing at all is
// listed too. The counts are complete only for a run with every covering
// test executed (engine.Options.Matrix).
func Matrix(w io.Writer, pkgs []engine.Package) error {
	var b strings.Builder
	for _, p := range pkgs {
		kills := map[string]int{}
		unique := map[string]int{}
		for _, m := range p.Mutants {
			for _, t := range m.KilledBy {
				kills[t]++
			}
			if len(m.KilledBy) == 1 {
				unique[m.KilledBy[0]]++
			}
		}
		names := slices.Clone(p.TestNames)
		sort.SliceStable(names, func(i, j int) bool { return kills[names[i]] > kills[names[j]] })
		fmt.Fprintf(&b, "\nKills by test (%s):\n", p.ImportPath)
		for _, name := range names {
			fmt.Fprintf(&b, "  %-40s %4d killed, %4d only by this test\n", name, kills[name], unique[name])
		}
	}
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// statistic returns the key under which mutator_statistics counts kind:
// its name in lower case, except for the two kinds gremlins counts under
// other names.
func statistic[K ~string](kind K) string {
	switch name := string(kind); name {
	case "INVERT_BWASSIGN":
		return "invert_bitwise_assignments"
	case "INVERT_LOOPCTRL":
		return "invert_loop_ctrl"
	default:
		return strings.ToLower(name)
	}
}
