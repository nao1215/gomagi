// Package docgen keeps the README and the website in step with the code.
//
// Parts that restate the code are generated between markers:
//
//	<!-- BEGIN GENERATED: flags -->
//	...
//	<!-- END GENERATED: flags -->
//
// and a command's output shown in the documentation is produced by running
// gomagi on a fixture module:
//
//	<!-- output: testdata/calc -->
//	```text
//	...
//	```
//
// Check reports what Sync would change, with durations ignored, and every
// flag the documentation names that gomagi does not have. `make docs`
// rewrites the files; the test of this package fails when they drift.
package docgen

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/nao1215/gomagi/internal/cli"
	"github.com/nao1215/gomagi/internal/mutant"
)

// Files are the Markdown files docgen reads, relative to the repository root.
func Files(root string) ([]string, error) {
	pages, err := filepath.Glob(filepath.Join(root, "website", "content", "*.md"))
	if err != nil {
		return nil, err
	}
	files := []string{"README.md"}
	for _, p := range pages {
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return nil, err
		}
		files = append(files, filepath.ToSlash(rel))
	}
	return files, nil
}

var (
	generatedRE = regexp.MustCompile(`(?s)(<!-- BEGIN GENERATED: ([a-z-]+) -->\n)(.*?)(<!-- END GENERATED: ([a-z-]+) -->)`)
	outputRE    = regexp.MustCompile("(?s)(<!-- output: ([^ ]+) -->\n```text\n)(.*?)(```\n)")
	durationRE  = regexp.MustCompile(`\d+(\.\d+)?(ns|µs|ms|s)\b`)
	flagRE      = regexp.MustCompile(`(?:^|[\s(` + "`" + `])(--[a-z][a-z-]+)`)
)

// Sync returns the content of the file rel under root with every generated
// section and every command output brought up to date.
func Sync(root, rel string) (string, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a documentation file of this repository
	if err != nil {
		return "", err
	}
	text := string(data)
	var errs []error
	text = generatedRE.ReplaceAllStringFunc(text, func(block string) string {
		m := generatedRE.FindStringSubmatch(block)
		if m[2] != m[5] {
			errs = append(errs, fmt.Errorf("%s: section %q ends with %q", rel, m[2], m[5]))
			return block
		}
		body, err := section(root, m[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, err))
			return block
		}
		return m[1] + body + m[4]
	})
	text = outputRE.ReplaceAllStringFunc(text, func(block string) string {
		m := outputRE.FindStringSubmatch(block)
		out, err := output(root, m[2])
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", rel, err))
			return block
		}
		return m[1] + out + m[4]
	})
	return text, errors.Join(errs...)
}

// section renders the generated section name; root is the repository root,
// for sections kept in a file of their own.
func section(root, name string) (string, error) {
	switch name {
	case "features", "speed", "gomu", "kinds", "speed-table", "speed-conditions", "features-brief", "speed-brief", "kinds-brief":
		// The tables are kept next to the scripts that measure them. The
		// website shows them whole; the README takes the brief form.
		base, brief := strings.CutSuffix(name, "-brief")
		b, err := os.ReadFile(filepath.Join(root, "bench", "compare", base+".md")) // #nosec G304 -- a file of this repository
		if err != nil || !brief {
			return string(b), err
		}
		return briefly(base, string(b)), nil
	case "flags":
		flags, err := flags()
		if err != nil {
			return "", err
		}
		var b strings.Builder
		b.WriteString("| Flag | Meaning |\n|---|---|\n")
		for _, f := range flags {
			fmt.Fprintf(&b, "| `%s` | %s |\n", f.Usage, f.Meaning)
		}
		return b.String(), nil
	case "mutants":
		var b strings.Builder
		b.WriteString("| Kind | Change |\n|---|---|\n")
		for _, k := range mutant.Kinds {
			fmt.Fprintf(&b, "| `%s` | %s |\n", k.Kind, k.Change)
		}
		return b.String(), nil
	}
	return "", fmt.Errorf("no generated section %q", name)
}

// footnoteRE matches a footnote reference, such as " [^cache]".
var footnoteRE = regexp.MustCompile(` \[\^[a-z]+\]`)

// briefly shortens a comparison for the README.
func briefly(name, text string) string {
	switch name {
	case "speed":
		return speedBrief(text)
	case "kinds":
		return kindsBrief(text)
	}
	return featuresBrief(text)
}

// kindsBrief keeps from the table of kinds the Go tools, after a table of
// how many kinds each makes in full, opt-in included, and in part.
func kindsBrief(text string) string {
	rows, keep := goColumns(text)
	if rows == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("| Tool | Kinds it makes in full | Kinds it makes in part |\n|---|---:|---:|\n")
	for _, i := range keep[1:] {
		whole, part := countKinds(rows[2:], i)
		fmt.Fprintf(&b, "| %s | %d | %d |\n", strings.TrimSpace(rows[0][i]), whole, part)
	}
	b.WriteString("\n")
	for _, r := range rows {
		b.WriteString("|")
		for _, i := range keep {
			if i < len(r) {
				b.WriteString(r[i])
			}
			b.WriteString("|")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// goColumns returns the rows of the table in text, without footnotes, and
// the columns of the first cell and of the Go tools; no rows when the text
// holds no table.
func goColumns(text string) ([][]string, []int) {
	var rows [][]string
	for line := range strings.SplitSeq(text, "\n") {
		if strings.HasPrefix(line, "|") {
			rows = append(rows, cells(footnoteRE.ReplaceAllString(line, "")))
		}
	}
	if len(rows) < 2 {
		return nil, nil
	}
	keep := []int{0}
	for i, cell := range rows[0] {
		tool, _, _ := strings.Cut(strings.TrimSpace(cell), " ")
		if i > 0 && slices.Contains(goTools, tool) {
			keep = append(keep, i)
		}
	}
	return rows, keep
}

// countKinds returns how many of rows column col says the tool makes in
// full, opt-in included, and in part.
func countKinds(rows [][]string, col int) (whole, part int) {
	for _, r := range rows {
		if col >= len(r) {
			continue
		}
		switch c := strings.TrimSpace(r[col]); {
		case c == "yes" || c == "opt-in":
			whole++
		case strings.HasPrefix(c, "partial"):
			part++
		}
	}
	return whole, part
}

// cells splits a row of a Markdown table at its unescaped bars, keeping
// the spaces around each cell and an escaped bar inside one.
func cells(line string) []string {
	var out []string
	var cur strings.Builder
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line) && line[i+1] == '|':
			cur.WriteString("\\|")
			i++
		case line[i] == '|':
			out = append(out, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(line[i])
		}
	}
	// The text before the first bar and after the last is no cell.
	if len(out) > 0 {
		out = out[1:]
	}
	return out
}

// goTools are the column headings, up to the first space, of the tools
// for Go that the README compares gomagi with.
var goTools = []string{"gomagi", "gomu", "gremlins", "go-mutesting"}

// featuresBrief keeps from the features table the Go tools and, without
// the footnotes, first the rows where gomagi does what none of the others
// does in full, then those where another of them does in full what gomagi
// does not.
func featuresBrief(text string) string {
	rows, keep := goColumns(text)
	if rows == nil {
		return ""
	}
	var b strings.Builder
	line := func(cells []string) {
		b.WriteString("|")
		for _, i := range keep {
			b.WriteString(cells[i] + "|")
		}
		b.WriteString("\n")
	}
	line(rows[0])
	line(rows[1])
	var theirs [][]string
	for _, r := range rows[2:] {
		switch {
		case len(r) < len(rows[0]):
		case onlyFirst(r, keep[1:]):
			line(r)
		case !full(r[keep[1]]) && slices.ContainsFunc(keep[2:], func(i int) bool { return full(r[i]) }):
			theirs = append(theirs, r)
		}
	}
	for _, r := range theirs {
		line(r)
	}
	return b.String()
}

// full reports whether a cell of the features table says yes.
func full(cell string) bool {
	return strings.TrimSpace(cell) == "yes"
}

// onlyFirst reports whether, of the cells of row at cols, the first is yes
// and none of the others is.
func onlyFirst(row []string, cols []int) bool {
	return full(row[cols[0]]) && !slices.ContainsFunc(cols[1:], func(i int) bool { return full(row[i]) })
}

// speedLinkRE matches the line that names a measured package, such as
// "[github.com/spf13/cobra](https://...) at adbc881".
var speedLinkRE = regexp.MustCompile(`^\[([^\]]+)\]\(([^)]+)\) at `)

// speedRow is a measured package of the speed tables: the wall time of
// each tool's default run and, for a tool whose default run left no
// report, that of the run with a longer limit that stands in for it.
type speedRow struct {
	pkg, url     string
	times, stand map[string]string
}

// speedBrief turns the speed tables into one: a row per package with
// each tool's wall time and how many times as long as gomagi each other
// tool took, in the order of the columns, every tool run as it is by
// default.
func speedBrief(text string) string {
	tools, rows := speedRows(text)
	if len(tools) == 0 {
		return ""
	}
	base := tools[0]
	stood := false
	var table strings.Builder
	table.WriteString("| Package |")
	for _, t := range tools {
		table.WriteString(" " + t + " |")
	}
	table.WriteString(" " + strings.Fields(base)[0] + " is faster by |\n|---|" + strings.Repeat("---:|", len(tools)) + "---|\n")
	for _, r := range rows {
		fmt.Fprintf(&table, "| [%s](%s) |", r.pkg, r.url)
		wall := map[string]string{}
		for _, t := range tools {
			cell := r.times[t]
			wall[t] = cell
			if cell == "" && r.stand[t] != "" {
				wall[t], cell, stood = r.stand[t], r.stand[t]+" †", true
			}
			table.WriteString(" " + cell + " |")
		}
		var ratios []string
		for _, t := range tools[1:] {
			ratios = append(ratios, ratio(wall[base], wall[t]))
		}
		table.WriteString(" " + strings.Join(ratios, " / ") + " |\n")
	}
	if stood {
		// The flag is the other tool's, so it is not set as code, which
		// the check of gomagi's flags reads.
		note := "the time is with its " + standIn
		if strings.Contains(table.String(), "| >") {
			note = "with its " + standIn + " it ran until the one-hour limit of the measurement stopped it"
		}
		table.WriteString("\n† The tool stops before any mutant with its defaults, as the suite takes longer than its ten-second limit; " + note + ".\n")
	}
	return table.String()
}

// speedRows reads the speed tables: the tools, in the order of their
// first rows, and a row per measured package.
func speedRows(text string) ([]string, []speedRow) {
	var tools []string
	var rows []speedRow
	for line := range strings.SplitSeq(text, "\n") {
		if m := speedLinkRE.FindStringSubmatch(line); m != nil {
			rows = append(rows, speedRow{strings.TrimPrefix(m[1], "github.com/"), m[2], map[string]string{}, map[string]string{}})
			continue
		}
		cells := strings.Split(strings.Trim(line, "|"), "|")
		if len(rows) == 0 || len(cells) < 3 || !strings.HasPrefix(line, "| ") {
			continue
		}
		tool, wall := strings.TrimSpace(cells[0]), strings.TrimSpace(cells[1])
		failed := strings.HasPrefix(strings.TrimSpace(cells[2]), "no report")
		r := &rows[len(rows)-1]
		if base, ok := strings.CutSuffix(tool, " with "+standIn); ok && !failed {
			r.stand[base] = wall
			continue
		}
		if tool == "Tool" || strings.Contains(tool, " with ") || strings.Contains(tool, "`") {
			continue
		}
		if !slices.Contains(tools, tool) {
			tools = append(tools, tool)
		}
		if !failed {
			r.times[tool] = wall
		}
	}
	return tools, rows
}

// ratio is how many times as long as base the wall time other is, with
// the > of a run stopped at a limit kept, or - when either is missing.
func ratio(base, other string) string {
	bound, rest := "", other
	if r, ok := strings.CutPrefix(rest, ">"); ok {
		bound, rest = ">", r
	}
	b, okB := wallSeconds(base)
	o, okO := wallSeconds(rest)
	if !okB || !okO || b == 0 {
		return "-"
	}
	return bound + times(o/b)
}

// standIn is the setting of the run that stands in for a tool's default
// run when that run left no report.
const standIn = "--timeout-coefficient 10"

// times writes a ratio as 5.1x below ten and 17x from ten up.
func times(r float64) string {
	if r < 10 {
		return fmt.Sprintf("%.1fx", r)
	}
	return fmt.Sprintf("%.0fx", r)
}

// wallSeconds reads a wall time of the speed tables, such as 6.4s, 1m50s
// or 1h.
func wallSeconds(s string) (float64, bool) {
	d, err := time.ParseDuration(s)
	return d.Seconds(), err == nil
}

// flag is one flag of gomagi run as its help describes it.
type flag struct {
	// Name is the flag with its dashes, such as --workers.
	Name string
	// Usage is the name with its argument, such as --workers N.
	Usage string
	// Meaning is the help text, continuation lines joined.
	Meaning string
}

// flags reads the flags of gomagi run from its help, which is the one place
// they are described.
func flags() ([]flag, error) {
	var out, errOut bytes.Buffer
	if code := cli.Run(context.Background(), []string{"--help"}, &out, &errOut); code != cli.ExitOK {
		return nil, fmt.Errorf("gomagi --help exited %d: %s", code, errOut.String())
	}
	var flags []flag
	for line := range strings.SplitSeq(out.String(), "\n") {
		switch {
		case strings.HasPrefix(line, "  --"):
			usage, meaning, _ := strings.Cut(strings.TrimSpace(line), "  ")
			name, _, _ := strings.Cut(usage, " ")
			flags = append(flags, flag{Name: name, Usage: usage, Meaning: strings.TrimSpace(meaning)})
		case strings.HasPrefix(line, "     ") && len(flags) > 0:
			flags[len(flags)-1].Meaning += " " + strings.TrimSpace(line)
		}
	}
	if len(flags) == 0 {
		return nil, errors.New("gomagi --help lists no flags")
	}
	return flags, nil
}

// output runs gomagi run --workers 2 on the fixture module dir, relative to
// root, and returns what it writes, progress first, as a terminal shows it
// when both streams go to one place. A terminal is not a GitHub Actions step,
// so the warnings gomagi writes there are left out, also when docgen itself
// runs in one.
func output(root, dir string) (string, error) {
	if err := os.Unsetenv("GITHUB_ACTIONS"); err != nil {
		return "", err
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if err := os.Chdir(filepath.Join(root, filepath.FromSlash(dir))); err != nil {
		return "", err
	}
	var out bytes.Buffer
	code := cli.Run(context.Background(), []string{"run", "--workers", "2", "."}, &out, &out)
	if err := os.Chdir(wd); err != nil {
		return "", err
	}
	if code != cli.ExitOK {
		return "", fmt.Errorf("gomagi run in %s exited %d:\n%s", dir, code, out.String())
	}
	return out.String(), nil
}

// Check returns what differs between the documentation under root and the
// code: generated sections or outputs out of date, durations aside, and
// flags gomagi does not have.
func Check(root string) ([]string, error) {
	files, err := Files(root)
	if err != nil {
		return nil, err
	}
	flags, err := flags()
	if err != nil {
		return nil, err
	}
	known := map[string]bool{"--help": true, "--version": true}
	for _, f := range flags {
		known[f.Name] = true
	}
	var problems []string
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel))) // #nosec G304 -- a documentation file of this repository
		if err != nil {
			return nil, err
		}
		want, err := Sync(root, rel)
		if err != nil {
			return nil, err
		}
		if durationRE.ReplaceAllString(want, "D") != durationRE.ReplaceAllString(string(data), "D") {
			problems = append(problems, rel+": out of date; run make docs")
		}
		for _, name := range gomagiFlags(string(data)) {
			if !known[name] {
				problems = append(problems, fmt.Sprintf("%s: names %s, which gomagi does not have", rel, name))
			}
		}
	}
	codes, err := exitCodes(root)
	if err != nil {
		return nil, err
	}
	if want := []int{cli.ExitOK, cli.ExitFailure, cli.ExitUsage, cli.ExitThreshold}; !slices.Equal(codes, want) {
		problems = append(problems, fmt.Sprintf("%s: documents exit codes %v, gomagi has %v", exitCodePage, codes, want))
	}
	return problems, nil
}

// exitCodePage holds the table of exit codes under its Exit status heading.
const exitCodePage = "website/content/command-line.md"

// exitCodes returns the codes in the first column of the exit status table.
func exitCodes(root string) ([]int, error) {
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(exitCodePage))) // #nosec G304 -- a documentation file of this repository
	if err != nil {
		return nil, err
	}
	_, section, ok := strings.Cut(string(data), "## Exit status\n")
	if !ok {
		return nil, fmt.Errorf("%s has no Exit status section", exitCodePage)
	}
	section, _, _ = strings.Cut(section, "\n## ")
	var codes []int
	for line := range strings.SplitSeq(section, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 3 {
			continue
		}
		if code, err := strconv.Atoi(strings.TrimSpace(cells[1])); err == nil {
			codes = append(codes, code)
		}
	}
	return codes, nil
}

// gomagiFlags returns the flags text names for gomagi: those in an inline
// code span of their own and those on a command line that runs gomagi.
// Flags of other commands, such as cosign in a code block, are left out.
func gomagiFlags(text string) []string {
	var names []string
	for line := range strings.SplitSeq(text, "\n") {
		trimmed := strings.TrimLeft(strings.TrimSpace(line), "-$ ")
		if strings.HasPrefix(trimmed, "gomagi ") || strings.Contains(line, "run: gomagi ") {
			for _, m := range flagRE.FindAllStringSubmatch(line, -1) {
				names = append(names, m[1])
			}
			continue
		}
		spans := strings.Split(line, "`")
		for i := 1; i < len(spans); i += 2 {
			// A flag has a name; -- alone ends the flags, or is the
			// decrement operator.
			if span := spans[i]; len(span) > 2 && strings.HasPrefix(span, "--") && span[2] >= 'a' && span[2] <= 'z' {
				name, _, _ := strings.Cut(span, " ")
				name, _, _ = strings.Cut(name, "=")
				names = append(names, name)
			}
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
