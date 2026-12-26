package report

import (
	"bytes"
	"fmt"
	"html/template"
	"io"
	"sort"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
)

// htmlFile is one source file of the HTML report: its mutants, grouped by
// line, with the text of each line.
type htmlFile struct {
	Name  string
	Lines []htmlLine
	Lived int
	Total int
}

type htmlLine struct {
	Number  int
	Code    string
	Mutants []engine.Mutant
}

type htmlReport struct {
	Totals
	Score    float64
	Coverage float64
	Elapsed  string
	Failed   bool
	Files    []htmlFile
}

// HTML writes one self-contained page: the totals, then every file with the
// lines that hold mutants, their source text and what happened to each
// mutant. read returns the source of a file by its path; a file it cannot
// read is listed without its text. failed says that the run ended with an
// error, so the page says that it holds only what finished before it.
func HTML(w io.Writer, root string, pkgs []engine.Package, elapsed time.Duration, failed bool, read func(string) ([]byte, error)) error {
	t := Count(pkgs)
	r := htmlReport{Totals: t, Score: t.Score(), Coverage: t.Coverage(), Elapsed: elapsed.Round(time.Millisecond).String(), Failed: failed}
	byFile := map[string][]engine.Mutant{}
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			byFile[m.File] = append(byFile[m.File], m)
		}
	}
	for path, mutants := range byFile {
		source, err := read(path)
		r.Files = append(r.Files, htmlFileOf(rel(root, path), mutants, source, err))
	}
	sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Name < r.Files[j].Name })
	if err := page.Execute(w, r); err != nil {
		return fmt.Errorf("write report: %w", err)
	}
	return nil
}

// htmlFileOf groups mutants by line; source is the file's text, or nothing
// when readErr is set.
func htmlFileOf(name string, mutants []engine.Mutant, source []byte, readErr error) htmlFile {
	var lines [][]byte
	if readErr == nil {
		lines = bytes.Split(source, []byte("\n"))
	}
	sort.SliceStable(mutants, func(i, j int) bool {
		if mutants[i].Line != mutants[j].Line {
			return mutants[i].Line < mutants[j].Line
		}
		return mutants[i].Column < mutants[j].Column
	})
	f := htmlFile{Name: name, Total: len(mutants)}
	for _, m := range mutants {
		if m.Status == engine.Lived {
			f.Lived++
		}
		if n := len(f.Lines); n > 0 && f.Lines[n-1].Number == m.Line {
			f.Lines[n-1].Mutants = append(f.Lines[n-1].Mutants, m)
			continue
		}
		line := htmlLine{Number: m.Line, Mutants: []engine.Mutant{m}}
		if m.Line >= 1 && m.Line <= len(lines) {
			line.Code = string(lines[m.Line-1])
		}
		f.Lines = append(f.Lines, line)
	}
	return f
}

// statusClass is the CSS class that colors each outcome.
var statusClass = map[engine.Status]string{
	engine.Killed: "killed", engine.Lived: "lived", engine.TimedOut: "timed-out",
	engine.NotViable: "not-viable", engine.NotCovered: "not-covered",
}

var page = template.Must(template.New("report").Funcs(template.FuncMap{
	"class": func(s engine.Status) string { return statusClass[s] },
}).Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>gomagi report</title>
<style>
:root { color-scheme: light dark; --lived: #c92a2a; --killed: #2b8a3e; --muted: #868e96; }
body { font: 14px/1.5 system-ui, sans-serif; margin: 2rem auto; max-width: 72rem; padding: 0 1rem; }
code, pre { font: 13px/1.4 ui-monospace, monospace; }
table { border-collapse: collapse; width: 100%; }
th, td { text-align: left; padding: .25rem .5rem; vertical-align: top; }
.totals td { padding-right: 1.5rem; }
details { border-top: 1px solid var(--muted); padding: .5rem 0; }
summary { cursor: pointer; }
pre { margin: 0; white-space: pre-wrap; }
.killed { color: var(--killed); }
.lived { color: var(--lived); font-weight: bold; }
.timed-out, .not-covered, .not-viable { color: var(--muted); }
</style>
</head>
<body>
<h1>gomagi report</h1>
{{if .Failed}}<p class="lived">The run failed, and this is what finished before it.</p>
{{end}}<table class="totals">
<tr><td>Killed {{.Killed}}</td><td class="lived">Lived {{.Lived}}</td><td>Not covered {{.NotCovered}}</td><td>Timed out {{.TimedOut}}</td><td>Not viable {{.NotViable}}</td></tr>
<tr><td colspan="2">Mutation score {{printf "%.2f" .Score}}%</td><td colspan="2">Mutant coverage {{printf "%.2f" .Coverage}}%</td><td>Elapsed {{.Elapsed}}</td></tr>
</table>
{{range .Files}}
<details{{if .Lived}} open{{end}}>
<summary><code>{{.Name}}</code>: {{.Lived}} lived of {{.Total}}</summary>
<table>
{{range .Lines}}
<tr><td><code>{{.Number}}</code></td><td colspan="3"><pre>{{.Code}}</pre></td></tr>
{{range .Mutants}}<tr><td></td><td><code>{{.Column}}: {{.From}} -&gt; {{.To}}</code></td><td class="{{class .Status}}">{{.Status}}</td><td>{{range $i, $t := .KilledBy}}{{if $i}}, {{end}}{{$t}}{{end}}{{with .KilledIn}} in {{.}}{{end}}</td></tr>
{{end}}{{end}}
</table>
</details>
{{end}}
</body>
</html>
`))
