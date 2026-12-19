package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
	"github.com/nao1215/gomagi/internal/report"
)

// progress is an engine.Observer that writes to a stream and keeps the first
// write error, which run reports after the results.
type progress interface {
	engine.Observer
	// end finishes the output, such as an open row of dots, and returns the
	// first write error.
	end() error
}

// newProgress returns dots when w is a terminal and lines otherwise, so a
// CI log keeps one line per event.
func newProgress(w io.Writer) progress {
	if !terminal(w) {
		// GitHub Actions shows a warning command on the run as it comes.
		return &lines{writer: writer{w: w}, actions: os.Getenv("GITHUB_ACTIONS") == "true"}
	}
	return &dots{writer: writer{w: w}, width: columns(), color: colored(w)}
}

// terminal reports whether w is a terminal.
func terminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// colored reports whether output to w gets terminal colors: w is a terminal
// that shows them and NO_COLOR is not set.
func colored(w io.Writer) bool {
	if !terminal(w) || os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	return ok && escapes(f)
}

// columns is the terminal width from COLUMNS, or 80.
func columns() int {
	if n, err := strconv.Atoi(os.Getenv("COLUMNS")); err == nil && n >= 20 {
		return n
	}
	return 80
}

// writer keeps the first write error of w.
type writer struct {
	w   io.Writer
	err error
}

func (o *writer) print(s string) {
	if o.err != nil {
		return
	}
	if _, err := io.WriteString(o.w, s); err != nil {
		o.err = fmt.Errorf("write progress: %w", err)
	}
}

// lines writes one line per package and per note, and one per warning: a
// workflow command when actions is set.
type lines struct {
	writer
	actions bool
}

func (o *lines) Note(line string) { o.print(line + "\n") }

func (o *lines) Started(s engine.Start) {
	if s.Mutants == 0 {
		o.print(s.ImportPath + ": no mutants\n")
		return
	}
	o.print(fmt.Sprintf("%s: %d mutants (%d rebuilt one at a time), %d tests, build %s, coverage %s\n",
		s.ImportPath, s.Mutants, s.Rebuilt, s.Tests, s.Build.Round(time.Millisecond), s.Coverage.Round(time.Millisecond)))
}

func (o *lines) Warned(importPath, text string) {
	if o.actions {
		o.print("::warning title=gomagi slow test::" + report.CommandData(importPath+": "+text) + "\n")
		return
	}
	o.print("warning: " + importPath + ": " + text + "\n")
}

func (o *lines) Finished(string, engine.Mutant) {}

func (o *lines) end() error { return o.err }

// dots writes a row per package: its path within the module, then one
// character per mutant as it finishes, wrapped at the terminal width.
type dots struct {
	writer
	width int
	color bool
	// indent is the width of the package column of the open row; col is the
	// column the next character goes to, 0 when no row is open.
	indent, col int
}

// mark is the character for each outcome of a mutant that ran: a dot for a
// killed one, so the mutants to look at stand out.
var mark = map[engine.Status]string{
	engine.Killed: ".", engine.Lived: "L", engine.TimedOut: "T", engine.NotViable: "x", engine.NotCovered: "-",
}

// paint colors each mark as atago colors its dots: a killed mutant green, a
// lived one bold red, a timed-out one yellow.
var paint = map[engine.Status]string{engine.Killed: "\x1b[32m", engine.Lived: "\x1b[1;31m", engine.TimedOut: "\x1b[33m"}

func (o *dots) Note(line string) {
	o.close()
	o.print(line + "\n")
}

// Warned closes the open row, as a note does, so a warning that comes
// while another package's marks are drawn leaves them whole below it.
func (o *dots) Warned(importPath, text string) {
	o.close()
	label := "warning:"
	if o.color {
		label = "\x1b[33m" + label + "\x1b[0m"
	}
	o.print(label + " " + importPath + ": " + text + "\n")
}

func (o *dots) Started(s engine.Start) {
	if s.Mutants == 0 {
		return
	}
	o.close()
	name := strings.TrimPrefix(strings.TrimPrefix(s.ImportPath, s.Module), "/")
	if name == "" {
		name = "."
	}
	o.print(name + " ")
	o.indent = len(name) + 1
	o.col = o.indent
}

func (o *dots) Finished(_ string, m engine.Mutant) {
	if o.col == 0 {
		// A note closed the row; the package's mutants go on below it.
		o.print(strings.Repeat(" ", o.indent))
		o.col = o.indent
	}
	if o.col >= o.width {
		o.print("\n" + strings.Repeat(" ", o.indent))
		o.col = o.indent
	}
	c := mark[m.Status]
	if p, ok := paint[m.Status]; ok && o.color {
		c = p + c + "\x1b[0m"
	}
	o.print(c)
	o.col++
}

// close ends the open row.
func (o *dots) close() {
	if o.col > 0 {
		o.print("\n")
		o.col = 0
	}
}

func (o *dots) end() error {
	o.close()
	return o.err
}
