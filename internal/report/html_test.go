package report

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
)

var update = flag.Bool("update", false, "rewrite the golden files from the current output")

func TestHTML(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	source := []byte("package calc\n\nfunc Clamp(n int) int { if n < 0 { return 0 }; return n }\n\n\n\n" +
		"func Add(a, b int) int {\n\t// add\n\treturn a + b // <script>\n}\nfunc Down(n int) {\n\tfor n > 0 { n-- }\n}\n")
	read := func(path string) ([]byte, error) {
		if path != filepath.Join(root, "calc", "calc.go") {
			return nil, os.ErrNotExist
		}
		return source, nil
	}
	var b bytes.Buffer
	if err := HTML(&b, root, results(root), 1500*time.Millisecond, false, read); err != nil {
		t.Fatal(err)
	}
	golden := filepath.Join("testdata", "report.html.golden")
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
		t.Errorf("HTML differs from %s; run go test ./internal/report -update and review the diff\n%s", golden, b.String())
	}
}

func TestHTMLWithoutSource(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	var b bytes.Buffer
	read := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if err := HTML(&b, root, results(root), time.Second, false, read); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(b.Bytes(), []byte("calc/calc.go")) {
		t.Error("a file whose source cannot be read is left out")
	}
}

// TestHTMLFileOfShowsTheFirstAndLastLines: a mutant on the first line, or on
// the last line of a file without a final newline, is shown with its code.
func TestHTMLFileOfShowsTheFirstAndLastLines(t *testing.T) {
	t.Parallel()
	source := []byte("first\nmiddle\nlast")
	mutants := []engine.Mutant{{Line: 3, Status: engine.Killed}, {Line: 1, Status: engine.Lived}, {Line: 4, Status: engine.Killed}}
	f := htmlFileOf("a.go", mutants, source, nil)
	want := []struct {
		number int
		code   string
	}{{1, "first"}, {3, "last"}, {4, ""}}
	if len(f.Lines) != len(want) {
		t.Fatalf("lines = %+v, want %d lines", f.Lines, len(want))
	}
	for i, w := range want {
		if f.Lines[i].Number != w.number || f.Lines[i].Code != w.code {
			t.Errorf("line %d = %d %q, want %d %q", i, f.Lines[i].Number, f.Lines[i].Code, w.number, w.code)
		}
	}
}

func TestHTMLListsFilesByName(t *testing.T) {
	t.Parallel()
	root := filepath.FromSlash("/r")
	pkgs := results(root)
	pkgs[0].Mutants = append(pkgs[0].Mutants, engine.Mutant{File: filepath.Join(root, "calc", "a.go"), Line: 1, Status: engine.Killed})
	var b bytes.Buffer
	read := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	if err := HTML(&b, root, pkgs, time.Second, false, read); err != nil {
		t.Fatal(err)
	}
	a := bytes.Index(b.Bytes(), []byte("<code>calc/a.go</code>"))
	calc := bytes.Index(b.Bytes(), []byte("<code>calc/calc.go</code>"))
	if a < 0 || calc < 0 || a > calc {
		t.Errorf("calc/a.go at %d and calc/calc.go at %d, want both and calc/a.go first:\n%s", a, calc, b.String())
	}
}

// TestHTMLSaysThatTheRunFailed: a run that failed still writes what
// finished before it, and the totals of that part alone read as a whole
// run that passed.
func TestHTMLSaysThatTheRunFailed(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	read := func(string) ([]byte, error) { return nil, os.ErrNotExist }
	const note = "The run failed, and this is what finished before it."
	for _, failed := range []bool{false, true} {
		var b bytes.Buffer
		if err := HTML(&b, root, results(root), time.Second, failed, read); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(b.String(), note); got != failed {
			t.Errorf("failed %v: the note is there: %v", failed, got)
		}
	}
}
