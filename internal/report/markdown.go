package report

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"github.com/nao1215/gomagi/internal/engine"
)

// MarkdownMarker opens every Markdown report, so a workflow that posts the
// report as a pull request comment can find its earlier comment and
// rewrite it. GitHub does not show it.
const MarkdownMarker = "<!-- gomagi -->"

// Markdown is what a Markdown report shows beside the mutants: what the
// run was judged by and where its lines link to.
type Markdown struct {
	// Root is the directory paths are shown relative to.
	Root string
	// Version is gomagi's version, for the footer.
	Version string
	// MinScore and MinCoverage are --min-score and --min-coverage; 0 is
	// no threshold.
	MinScore, MinCoverage float64
	// Diff reports that only the changed lines were mutated, as --diff
	// does.
	Diff bool
	// Failed reports that the run ended with an error, so the packages
	// reported are those that finished before it.
	Failed bool
	// Link returns the URL of a line of a file, by its path relative to
	// Root, or "" to show the place without a link.
	Link func(path string, line int) string
}

// Markdown report limits: the lived mutants listed before the rest fold
// away, and the length a list stops growing at, under the 65,536
// characters of a GitHub comment with room for the rest of the report.
const (
	markdownShown = 20
	markdownLimit = 60000
	// markdownWarnings is the most slow-test warnings the report shows.
	markdownWarnings = 10
)

// WriteMarkdown writes the report of pkgs in Markdown, for a pull request
// comment or the summary of a GitHub Actions job: a heading, one sentence
// with the verdict, a line for each lived mutant, those of the packages
// --critical names first, with the first twenty shown and the rest folded,
// and a footer. A list too long for a comment ends with how many it leaves
// out.
func WriteMarkdown(w io.Writer, o Markdown, pkgs []engine.Package) error {
	var b strings.Builder
	b.WriteString(MarkdownMarker + "\n## Mutation testing\n\n" + verdict(o, Count(pkgs)) + "\n")
	warnings := writeWarnings(&b, pkgs)
	items, mutants := livedItems(o, pkgs)
	if len(items) > 0 {
		b.WriteString("\n")
	}
	room := markdownLimit - warnings
	folded := false
	for i, item := range items {
		if room -= len(item) + 1; room < 0 {
			fmt.Fprintf(&b, "\n%d more lived %s not shown.\n", sum(mutants[i:]), plural(sum(mutants[i:]), "mutant is", "mutants are"))
			break
		}
		if i == markdownShown {
			more := sum(mutants[markdownShown:])
			fmt.Fprintf(&b, "\n<details><summary>%d more lived %s</summary>\n\n", more, plural(more, "mutant", "mutants"))
			folded = true
		}
		b.WriteString(item + "\n")
	}
	if folded {
		b.WriteString("\n</details>\n")
	}
	b.WriteString("\n---\n\nReported by [gomagi](https://github.com/nao1215/gomagi) " + o.Version + "\n")
	if _, err := io.WriteString(w, b.String()); err != nil {
		return fmt.Errorf("write Markdown report: %w", err)
	}
	return nil
}

// verdict is the sentence under the heading: how many of the mutants the
// tests ran lived, against --min-score, and the coverage when it falls
// below --min-coverage.
func verdict(o Markdown, t Totals) string {
	if o.Failed {
		// What finished can meet a threshold that the run does not.
		rest := o
		rest.Failed = false
		if t.Killed+t.Lived > 0 && t.Score() >= o.MinScore {
			rest.MinScore = 0
		}
		return "The run failed, and this is what finished before it. " + verdict(rest, t)
	}
	where := ""
	if o.Diff {
		where = " on the changed lines"
	}
	ran := t.Killed + t.Lived
	if ran == 0 {
		if t.Total == 0 {
			return "No mutant" + where + "."
		}
		// The run fails --min-score, as it has mutants and no score.
		s := "No mutant" + where + " was killed or lived: " + t.outcomes()
		if o.MinScore > 0 {
			s += "; --min-score " + percent(o.MinScore) + " fails"
		}
		return s + "." + coverageBelow(o, t)
	}
	s := fmt.Sprintf("%d of %d %s%s lived", t.Lived, ran, plural(ran, "mutant", "mutants"), where)
	if t.Lived == 0 {
		s = fmt.Sprintf("None of %d %s%s lived", ran, plural(ran, "mutant", "mutants"), where)
	}
	if o.MinScore > 0 {
		judged := "meets"
		if t.Score() < o.MinScore {
			judged = "below"
		}
		s += ", " + judged + " --min-score " + percent(o.MinScore)
	}
	s += " (score " + shown(t.Score(), o.MinScore) + "%)."
	return s + coverageBelow(o, t)
}

// coverageBelow is the sentence that says the mutant coverage is below
// --min-coverage, or nothing when it is not. A run whose mutants are all
// not viable has no coverage to judge, as the CLI decides too.
func coverageBelow(o Markdown, t Totals) string {
	if t.Killed+t.Lived+t.TimedOut+t.NotCovered == 0 {
		return ""
	}
	if c := t.Coverage(); o.MinCoverage > 0 && c < o.MinCoverage {
		return " Mutant coverage " + shown(c, o.MinCoverage) + "% is below --min-coverage " + percent(o.MinCoverage) + "."
	}
	return ""
}

// livedItems returns a list item for each lived mutant, those of the
// packages --critical names first, each group by file and line, and how
// many mutants each item stands for: two when it reports a pair.
func livedItems(o Markdown, pkgs []engine.Package) (items []string, mutants []int) {
	var all []livedItem
	for _, p := range pkgs {
		with, folded := pairs(p.Mutants)
		for i, m := range p.Mutants {
			if m.Status == engine.Lived && !folded[i] {
				all = append(all, newLivedItem(o, p.Mutants, i, with))
			}
		}
	}
	slices.SortStableFunc(all, func(a, b livedItem) int {
		return cmp.Or(-boolCompare(a.critical, b.critical), strings.Compare(a.file, b.file), a.line-b.line)
	})
	for _, l := range all {
		items = append(items, l.text)
		mutants = append(mutants, l.mutants)
	}
	return items, mutants
}

// sum adds up ns.
func sum(ns []int) int {
	total := 0
	for _, n := range ns {
		total += n
	}
	return total
}

// livedItem is the list item of a lived mutant, with what orders it.
type livedItem struct {
	critical bool
	file     string
	line     int
	text     string
	// mutants is how many mutants the item reports.
	mutants int
}

// newLivedItem returns the item of ms[i], with the mutant with names for
// it, if any: its place, the change and the first test that ran it.
func newLivedItem(o Markdown, ms []engine.Mutant, i int, with map[int]int) livedItem {
	m := ms[i]
	path := rel(o.Root, m.File)
	place := fmt.Sprintf("%s:%d", path, m.Line)
	if url := o.link(path, m.Line); url != "" {
		place = "[" + place + "](" + url + ")"
	}
	text := "- " + place + " " + code(m.From) + " to " + code(m.To)
	mutants := 1
	if j, ok := with[i]; ok {
		text += ", and " + code(ms[j].From) + " to " + code(ms[j].To)
		mutants = 2
	}
	if len(m.CoveredBy) > 0 {
		text += ", covered by " + m.CoveredBy[0]
		if more := len(m.CoveredBy) - 1; more > 0 {
			text += " +" + strconv.Itoa(more)
		}
	}
	return livedItem{m.Critical, path, m.Line, text, mutants}
}

// link returns the URL of a line, or "" without o.Link.
func (o Markdown) link(path string, line int) string {
	if o.Link == nil {
		return ""
	}
	return o.Link(path, line)
}

// boolCompare orders false before true.
func boolCompare(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// code returns s on one line as Markdown code, fenced with one more
// backtick than the longest run in s.
func code(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if s == "" {
		return "nothing"
	}
	fence, run := 1, 0
	for _, r := range s {
		if r != '`' {
			run = 0
			continue
		}
		run++
		fence = max(fence, run+1)
	}
	f := strings.Repeat("`", fence)
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return f + " " + s + " " + f
	}
	return f + s + f
}

// percent formats a threshold without trailing zeros: 90, 87.5.
// shown formats got with one digit after the point, or as many more as it
// takes to tell it from the threshold it is below, which percent prints,
// and for a got that meets the threshold not to print as a number below it.
func shown(got, threshold float64) string {
	for digits := 1; digits < 15; digits++ {
		g := strconv.FormatFloat(got, 'f', digits, 64)
		if got < threshold && g != strconv.FormatFloat(threshold, 'f', digits, 64) {
			return g
		}
		if printed, err := strconv.ParseFloat(g, 64); got >= threshold && err == nil && printed >= threshold {
			return g
		}
	}
	// The shortest digits that give got back differ from the threshold's.
	return strconv.FormatFloat(got, 'f', -1, 64)
}

func percent(p float64) string {
	return strconv.FormatFloat(p, 'f', -1, 64)
}

// plural returns one when n is 1 and many otherwise.
func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// writeWarnings writes, in a GitHub alert under the verdict, the tests
// that may take most of the run, each after its package's path within the
// module, the first markdownWarnings of them, and returns how long it is.
func writeWarnings(b *strings.Builder, pkgs []engine.Package) int {
	var items []string
	for _, p := range pkgs {
		name := cmp.Or(strings.TrimPrefix(strings.TrimPrefix(p.ImportPath, p.Module), "/"), ".")
		for _, w := range p.Warnings {
			items = append(items, "> - "+code(name)+": "+w)
		}
	}
	if len(items) == 0 {
		return 0
	}
	start := b.Len()
	b.WriteString("\n> [!WARNING]\n> These tests may take most of the run:\n>\n" + strings.Join(items[:min(len(items), markdownWarnings)], "\n") + "\n")
	if n := len(items) - markdownWarnings; n > 0 {
		fmt.Fprintf(b, ">\n> %d more in the log of the run.\n", n)
	}
	return b.Len() - start
}
