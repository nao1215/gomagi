// Package report writes mutation results as a human summary, as HTML or as
// JSON in the mutation-testing-report-schema of Stryker.
package report

import (
	"cmp"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/nao1215/gomagi/internal/engine"
)

// Totals counts mutants by outcome.
type Totals struct {
	Killed     int
	Lived      int
	NotCovered int
	TimedOut   int
	NotViable  int
	// Total counts every mutant, whatever its outcome.
	Total int
	// Critical counts, by outcome, the mutants of the packages --critical
	// names (engine.Mutant Critical); nil when there are none.
	Critical *Totals
}

// Score is the mutation score: killed / (killed + lived) in percent. A
// mutant no test reaches does not count; Coverage reports those.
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
			t.add(m.Status)
			if m.Critical {
				if t.Critical == nil {
					t.Critical = &Totals{}
				}
				t.Critical.add(m.Status)
			}
		}
	}
	return t
}

// add counts one mutant whose outcome is status.
func (t *Totals) add(status engine.Status) {
	t.Total++
	switch status {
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
	if err := lines(w, root, pkgs, paint); err != nil {
		return err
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
	if c := t.Critical; c != nil {
		if _, err := fmt.Fprintf(w, "--critical mutants: %d (%s)\n", c.Total, c.outcomes()); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
	}
	return nil
}

// outcomes lists t's counts by outcome, leaving out the outcomes no mutant
// had: "killed 1, survived 2, not covered 2".
func (t Totals) outcomes() string {
	var parts []string
	for _, c := range []struct {
		n    int
		name string
	}{{t.Killed, "killed"}, {t.Lived, "survived"}, {t.NotCovered, "not covered"}, {t.TimedOut, "timed out"}, {t.NotViable, "not viable"}} {
		if c.n > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", c.name, c.n))
		}
	}
	return strings.Join(parts, ", ")
}

// effectReason says why a survivor lived, from what the recorder saw its
// operator do in one run of its package's tests without a mutant, or
// nothing when the recorder did not run for it. It names what was seen and
// where: tests of other packages, or a test the run skipped, may give the
// line other inputs.
func effectReason(m engine.Mutant) string {
	switch m.Effect {
	case engine.EffectNone:
		return "its package's tests never made it change a value"
	case engine.EffectChanged:
		return "it changed a value in its package's tests, and none failed"
	case engine.EffectRan:
		return "its package's tests ran it, and none failed"
	case engine.EffectUnknown:
	}
	return ""
}

// coveredBy names the first three tests, the order of the list, that
// reach a lived mutant, with how many more do; it is empty without any.
func coveredBy(tests []string) string {
	const shown = 3
	if len(tests) == 0 {
		return ""
	}
	if len(tests) <= shown {
		return " (covered by " + strings.Join(tests, ", ") + ")"
	}
	return fmt.Sprintf(" (covered by %s and %d more)", strings.Join(tests[:shown], ", "), len(tests)-shown)
}

// Annotations writes a GitHub Actions warning command for each lived
// mutant, on its line, with its path relative to workspace, the root of the
// repository the workflow checked out, so the warning shows on that line of
// a pull request. GitHub shows only the first ten warnings of a step.
func Annotations(w io.Writer, workspace string, pkgs []engine.Package) error {
	// The workspace can be named through a symbolic link, as /var is
	// /private/var on macOS, and the files by the real directory.
	workspace = resolved(workspace)
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			if m.Status != engine.Lived {
				continue
			}
			file := commandProperty(rel(workspace, resolved(m.File)))
			title := commandProperty("LIVED " + string(m.Kind))
			why := " survived the tests"
			if r := effectReason(m); r != "" {
				why += ": " + r
			}
			text := CommandData(m.From + " -> " + m.To + why + coveredBy(m.CoveredBy))
			if _, err := fmt.Fprintf(w, "::warning file=%s,line=%d,col=%d,title=%s::%s\n", file, m.Line, m.Column, title, text); err != nil {
				return fmt.Errorf("write annotations: %w", err)
			}
		}
	}
	return nil
}

// resolved returns path with its symbolic links resolved, those of its
// directory when the file itself is gone, or path itself when neither can
// be.
func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	if dir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(dir, filepath.Base(path))
	}
	return path
}

// CommandData escapes the message of a workflow command.
func CommandData(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A").Replace(s)
}

// commandProperty escapes a property value of a workflow command.
func commandProperty(s string) string {
	return strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C").Replace(s)
}

// lines writes a line for each lived mutant, then one for each --critical
// mutant no test reached, then one for each hint.
func lines(w io.Writer, root string, pkgs []engine.Package, paint func(code, text string) string) error {
	for _, write := range []func(io.Writer, string, []engine.Package, func(code, text string) string) error{livedLines, uncoveredCriticalLines, hintLines} {
		if err := write(w, root, pkgs, paint); err != nil {
			return fmt.Errorf("write report: %w", err)
		}
	}
	return nil
}

// livedLines writes a LIVED line for each lived mutant.
func livedLines(w io.Writer, root string, pkgs []engine.Package, paint func(code, text string) string) error {
	for _, p := range pkgs {
		with, folded := pairs(p.Mutants)
		for i, m := range p.Mutants {
			if m.Status != engine.Lived || folded[i] {
				continue
			}
			why := ""
			if r := effectReason(m); r != "" {
				why = ": " + r
			}
			if _, err := fmt.Fprintf(w, "%s %s%s%s\n", paint(boldRed, "LIVED"), change(root, p.Mutants, i, with), why, coveredBy(m.CoveredBy)); err != nil {
				return err
			}
		}
	}
	return nil
}

// change shows the mutant ms[i], with the ZERO_RETURNS mutant with names
// for it, if any: KIND file:line:column from -> to.
func change(root string, ms []engine.Mutant, i int, with map[int]int) string {
	m := ms[i]
	out := fmt.Sprintf("%s %s:%d:%d %s -> %s", m.Kind, rel(root, m.File), m.Line, m.Column, m.From, m.To)
	if j, ok := with[i]; ok {
		out += fmt.Sprintf(", and %s %s -> %s", ms[j].Kind, ms[j].From, ms[j].To)
	}
	return out
}

// removeBlocks and zeroReturns are the kinds pairs joins, by the names the
// report prints.
const (
	removeBlocks = "REMOVE_BLOCKS"
	zeroReturns  = "ZERO_RETURNS"
)

// pairs finds the mutants that one line reports together. A block whose
// first statement is a return, as in if err != nil { return err }, gets a
// REMOVE_BLOCKS mutant and a ZERO_RETURNS mutant at the same place; when
// both end the same way, on the same tests and for the same reason, they
// show one missing check, so the line of the first names the second too.
// with maps the first to the second, and folded marks the second.
func pairs(ms []engine.Mutant) (with map[int]int, folded map[int]bool) {
	type place struct {
		file         string
		line, column int
		status       engine.Status
		effect       engine.Effect
		tests        string
	}
	key := func(m engine.Mutant) place {
		return place{m.File, m.Line, m.Column, m.Status, m.Effect, strings.Join(m.CoveredBy, "\n")}
	}
	blocks := map[place]int{}
	for i, m := range ms {
		if m.Kind == removeBlocks {
			blocks[key(m)] = i
		}
	}
	with, folded = map[int]int{}, map[int]bool{}
	for j, m := range ms {
		if i, ok := blocks[key(m)]; ok && m.Kind == zeroReturns {
			with[i], folded[j] = j, true
		}
	}
	return with, folded
}

// uncoveredCriticalLines writes a NOT COVERED line for each mutant of a
// package --critical names that the coverage of its package's tests did
// not record, after the survivors: code no test runs, such as a refusal no
// test sends a caller to, is code no test checks.
func uncoveredCriticalLines(w io.Writer, root string, pkgs []engine.Package, paint func(code, text string) string) error {
	for _, p := range pkgs {
		with, folded := pairs(p.Mutants)
		for i, m := range p.Mutants {
			if !m.Critical || m.Status != engine.NotCovered || folded[i] {
				continue
			}
			if _, err := fmt.Fprintf(w, "%s %s: the coverage of its package's tests did not record it\n", paint(boldRed, "NOT COVERED"), change(root, p.Mutants, i, with)); err != nil {
				return err
			}
		}
	}
	return nil
}

// hintLines writes the hints of every package.
func hintLines(w io.Writer, _ string, pkgs []engine.Package, paint func(code, text string) string) error {
	for _, p := range pkgs {
		for _, h := range p.Hints {
			if _, err := fmt.Fprintf(w, "%s %s: %s\n", paint(yellow, "HINT"), p.ImportPath, h.Text); err != nil {
				return err
			}
		}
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

// schemaVersion is the version of the mutation-testing-report-schema of
// Stryker that the JSON report follows.
const schemaVersion = "2"

// statusNames maps each outcome to its name in that schema.
var statusNames = map[engine.Status]string{
	engine.Killed:     "Killed",
	engine.Lived:      "Survived",
	engine.NotCovered: "NoCoverage",
	engine.TimedOut:   "Timeout",
	engine.NotViable:  "CompileError",
}

type jsonReport struct {
	SchemaVersion string               `json:"schemaVersion"`
	Thresholds    jsonThresholds       `json:"thresholds"`
	Files         map[string]*jsonFile `json:"files"`
	Framework     jsonFramework        `json:"framework"`
	Performance   jsonPerformance      `json:"performance"`
	// Hints are gomagi's own: what a change to the tests would improve.
	Hints []jsonHint `json:"hints,omitempty"`
}

type jsonHint struct {
	Package string   `json:"package"`
	Kind    string   `json:"kind"`
	Tests   []string `json:"tests,omitempty"`
	// Mutants are the ids of the mutants the hint is about.
	Mutants []string `json:"mutants,omitempty"`
	// SpentMs is the run time the hint accounts for, in milliseconds.
	SpentMs int64  `json:"spentMs,omitempty"`
	Text    string `json:"text"`
}

type jsonThresholds struct {
	High int `json:"high"`
	Low  int `json:"low"`
}

type jsonFile struct {
	Language string         `json:"language"`
	Source   string         `json:"source"`
	Mutants  []jsonMutation `json:"mutants"`
}

type jsonMutation struct {
	ID           string       `json:"id"`
	MutatorName  string       `json:"mutatorName"`
	Replacement  string       `json:"replacement"`
	Location     jsonLocation `json:"location"`
	Status       string       `json:"status"`
	StatusReason string       `json:"statusReason,omitempty"`
	KilledBy     []string     `json:"killedBy,omitempty"`
	CoveredBy    []string     `json:"coveredBy,omitempty"`
	// KilledIn, Rebuilt and SuiteOnly are gomagi's own: the package
	// whose tests killed the mutant when they are not its own package's,
	// the mutant was compiled on its own, and only the whole suite, not
	// the tests that reach it, killed it.
	KilledIn  string `json:"killedIn,omitempty"`
	Rebuilt   bool   `json:"rebuilt,omitempty"`
	SuiteOnly bool   `json:"suiteOnly,omitempty"`
}

type jsonLocation struct {
	Start jsonPosition `json:"start"`
	End   jsonPosition `json:"end"`
}

type jsonPosition struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

type jsonFramework struct {
	Name     string       `json:"name"`
	Version  string       `json:"version"`
	Branding jsonBranding `json:"branding"`
}

type jsonBranding struct {
	HomepageURL string `json:"homepageUrl"`
}

// jsonPerformance holds milliseconds summed over the packages, which run
// side by side, so the sum can exceed the run's elapsed time.
type jsonPerformance struct {
	Setup      int64 `json:"setup"`
	InitialRun int64 `json:"initialRun"`
	Mutation   int64 `json:"mutation"`
}

// JSON writes the results in the mutation-testing-report-schema of Stryker,
// which the mutation-testing-elements viewer and dashboard read. Each file
// holds its source, which read returns for the absolute path. The mutant
// ids number the mutants in the order of their files, lines and columns.
func JSON(w io.Writer, root, version string, pkgs []engine.Package, read func(string) ([]byte, error)) error {
	r := jsonReport{
		SchemaVersion: schemaVersion,
		Thresholds:    jsonThresholds{High: 80, Low: 60},
		Files:         map[string]*jsonFile{},
		Framework:     jsonFramework{Name: "gomagi", Version: version, Branding: jsonBranding{HomepageURL: "https://github.com/nao1215/gomagi"}},
	}
	var mutants []engine.Mutant
	for _, p := range pkgs {
		r.Performance.Setup += p.Build.Milliseconds()
		r.Performance.InitialRun += p.Coverage.Milliseconds()
		r.Performance.Mutation += p.Mutation.Milliseconds()
		mutants = append(mutants, p.Mutants...)
	}
	slices.SortStableFunc(mutants, func(a, b engine.Mutant) int {
		return cmp.Or(strings.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
	for i, m := range mutants {
		name := rel(root, m.File)
		f, ok := r.Files[name]
		if !ok {
			src, err := read(m.File)
			if err != nil {
				return fmt.Errorf("read %s for the report: %w", m.File, err)
			}
			f = &jsonFile{Language: "go", Source: string(src)}
			r.Files[name] = f
		}
		endLine, endColumn := m.EndLine, m.EndColumn
		if endLine == 0 {
			endLine, endColumn = m.Line, m.Column+len(m.From)
		}
		jm := jsonMutation{
			ID: strconv.Itoa(i + 1), MutatorName: string(m.Kind), Replacement: m.To, Status: statusNames[m.Status],
			Location: jsonLocation{
				Start: jsonPosition{Line: m.Line, Column: charColumn(f.Source, m.Line, m.Column)},
				End:   jsonPosition{Line: endLine, Column: charColumn(f.Source, endLine, endColumn)},
			},
			KilledBy: m.KilledBy, KilledIn: m.KilledIn, CoveredBy: m.CoveredBy, Rebuilt: m.Rebuilt, SuiteOnly: m.SuiteOnly,
		}
		if m.OutOfMemory {
			jm.StatusReason = "the tests used more memory than the limit"
		}
		if m.Status == engine.Lived {
			jm.StatusReason = effectReason(m)
		}
		f.Mutants = append(f.Mutants, jm)
	}
	r.Hints = hints(pkgs, mutants)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	if err := enc.Encode(r); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// hints converts the hints of pkgs, naming each mutant by its id in the
// report: its place in mutants, counted from one.
func hints(pkgs []engine.Package, mutants []engine.Mutant) []jsonHint {
	var out []jsonHint
	for _, p := range pkgs {
		for _, h := range p.Hints {
			jh := jsonHint{Package: p.ImportPath, Kind: string(h.Kind), Tests: h.Tests, SpentMs: h.Spent.Milliseconds(), Text: h.Text}
			for _, m := range h.Mutants {
				if i := slices.IndexFunc(mutants, func(o engine.Mutant) bool { return o.File == m.File && o.ID == m.ID }); i >= 0 {
					jh.Mutants = append(jh.Mutants, strconv.Itoa(i+1))
				}
			}
			out = append(out, jh)
		}
	}
	return out
}

// charColumn converts the 1-based byte column col of line in src, as the
// go command counts, to the 1-based column in UTF-16 code units that the
// schema's JavaScript viewer counts. A line or column src does not hold is
// returned unchanged.
func charColumn(src string, line, col int) int {
	lines := strings.SplitN(src, "\n", line+1)
	if line < 1 || line > len(lines) || col <= 0 || col-1 > len(lines[line-1]) {
		return col
	}
	return len(utf16.Encode([]rune(lines[line-1][:col-1]))) + 1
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
		names, kills, unique := matrixCounts(p)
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

// matrixCounts includes tests from other packages under their qualified names.
func matrixCounts(p engine.Package) (names []string, kills, unique map[string]int) {
	kills = map[string]int{}
	unique = map[string]int{}
	names = slices.Clone(p.TestNames)
	for _, m := range p.Mutants {
		for _, name := range m.KilledBy {
			if m.KilledIn != "" {
				name = m.KilledIn + "." + name
				if kills[name] == 0 {
					names = append(names, name)
				}
			}
			kills[name]++
			if len(m.KilledBy) == 1 {
				unique[name]++
			}
		}
	}
	return names, kills, unique
}
