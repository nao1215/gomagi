package cli

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/nao1215/gomagi/internal/engine"
)

func TestDots(t *testing.T) {
	t.Parallel()
	killed := engine.Mutant{Status: engine.Killed}
	lived := engine.Mutant{Status: engine.Lived}
	timedOut := engine.Mutant{Status: engine.TimedOut}
	cases := []struct {
		name  string
		color bool
		run   func(o *dots)
		want  string
	}{
		{
			name: "a row per package, named within its module",
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m", Module: "example.com/m", Mutants: 2})
				o.Finished("", killed)
				o.Finished("", lived)
				o.Started(engine.Start{ImportPath: "example.com/m/none", Module: "example.com/m"})
				o.Started(engine.Start{ImportPath: "example.com/m/shell", Module: "example.com/m", Mutants: 1})
				o.Finished("", timedOut)
			},
			want: ". .L\nshell T\n",
		},
		{
			name: "a long row wraps under the first mark",
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m/ab", Module: "example.com/m", Mutants: 20})
				for range 20 {
					o.Finished("", killed)
				}
			},
			want: "ab ...........\n   .........\n",
		},
		{
			name: "a note closes the row and the marks go on below it",
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m/p", Module: "example.com/m", Mutants: 2})
				o.Finished("", killed)
				o.Note("example.com/m/p: verified 1 mutants against separate builds, 0 disagree")
				o.Finished("", lived)
			},
			want: "p .\nexample.com/m/p: verified 1 mutants against separate builds, 0 disagree\n  L\n",
		},
		{
			name: "a warning goes above the package's row, which stays whole",
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m/a", Module: "example.com/m", Mutants: 1})
				o.Finished("", killed)
				o.Warned("example.com/m/p", "TestSlow takes 10s")
				o.Started(engine.Start{ImportPath: "example.com/m/p", Module: "example.com/m", Mutants: 2})
				o.Finished("", killed)
				o.Finished("", lived)
			},
			want: "a .\nwarning: example.com/m/p: TestSlow takes 10s\np .L\n",
		},
		{
			name: "a warning amid a row closes it and the marks go on below it",
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m/a", Module: "example.com/m", Mutants: 2})
				o.Finished("", killed)
				o.Warned("example.com/m/p", "TestSlow takes 10s")
				o.Finished("", lived)
			},
			want: "a .\nwarning: example.com/m/p: TestSlow takes 10s\n  L\n",
		},
		{
			name:  "color paints the warning label yellow",
			color: true,
			run: func(o *dots) {
				o.Warned("example.com/m/p", "TestSlow takes 10s")
			},
			want: "\x1b[33mwarning:\x1b[0m example.com/m/p: TestSlow takes 10s\n",
		},
		{
			name:  "color marks killed green, lived red and timed out yellow",
			color: true,
			run: func(o *dots) {
				o.Started(engine.Start{ImportPath: "example.com/m", Module: "example.com/m", Mutants: 3})
				o.Finished("", killed)
				o.Finished("", lived)
				o.Finished("", timedOut)
			},
			want: ". \x1b[32m.\x1b[0m\x1b[1;31mL\x1b[0m\x1b[33mT\x1b[0m\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var b bytes.Buffer
			o := &dots{writer: writer{w: &b}, width: 14, color: c.color}
			c.run(o)
			if err := o.end(); err != nil {
				t.Fatal(err)
			}
			if b.String() != c.want {
				t.Errorf("got\n%q\nwant\n%q", b.String(), c.want)
			}
		})
	}
}

func TestLines(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	o := &lines{writer: writer{w: &b}}
	o.Started(engine.Start{ImportPath: "example.com/calc", Mutants: 27, Rebuilt: 1, Tests: 9, Build: 208 * time.Millisecond, Coverage: 11 * time.Millisecond})
	o.Warned("example.com/calc", "TestSlow takes 10s alone")
	o.Finished("example.com/calc", engine.Mutant{Status: engine.Lived})
	o.Note("example.com/calc: verified 5 mutants against separate builds, 0 disagree")
	o.Started(engine.Start{ImportPath: "example.com/calc/none"})
	if err := o.end(); err != nil {
		t.Fatal(err)
	}
	want := "example.com/calc: 27 mutants (1 rebuilt one at a time), 9 tests, build 208ms, coverage 11ms\n" +
		"warning: example.com/calc: TestSlow takes 10s alone\n" +
		"example.com/calc: verified 5 mutants against separate builds, 0 disagree\n" +
		"example.com/calc/none: no mutants\n"
	if b.String() != want {
		t.Errorf("got\n%q\nwant\n%q", b.String(), want)
	}
}

func TestLinesInGitHubActionsWarnWithAWorkflowCommand(t *testing.T) {
	t.Parallel()
	var b bytes.Buffer
	o := &lines{writer: writer{w: &b}, actions: true}
	o.Warned("example.com/calc", "TestSlow takes 10s alone, 50% of it")
	if err := o.end(); err != nil {
		t.Fatal(err)
	}
	want := "::warning title=gomagi slow test::example.com/calc: TestSlow takes 10s alone, 50%25 of it\n"
	if b.String() != want {
		t.Errorf("got\n%q\nwant\n%q", b.String(), want)
	}
}

func TestProgressKeepsTheFirstWriteError(t *testing.T) {
	t.Parallel()
	o := &dots{writer: writer{w: failingWriter{}}, width: 80}
	o.Started(engine.Start{ImportPath: "example.com/m", Module: "example.com/m", Mutants: 1})
	o.Finished("", engine.Mutant{Status: engine.Killed})
	if err := o.end(); !errors.Is(err, errClosed) {
		t.Errorf("end() = %v, want the write error", err)
	}
}

func TestNewProgressWritesLinesToAPipe(t *testing.T) {
	t.Parallel()
	if _, ok := newProgress(&bytes.Buffer{}).(*lines); !ok {
		t.Error("a buffer is not a terminal; want lines")
	}
}

// TestColumns sets COLUMNS, so it does not run in parallel.
func TestColumns(t *testing.T) {
	cases := []struct {
		env  string
		want int
	}{
		{"", 80},
		{"120", 120},
		{"10", 80},
		{"20", 20},
		{"wide", 80},
	}
	for _, c := range cases {
		t.Setenv("COLUMNS", c.env)
		if got := columns(); got != c.want {
			t.Errorf("COLUMNS=%q: columns() = %d, want %d", c.env, got, c.want)
		}
	}
}

// TestTerminal: a pipe and a regular file are no terminal.
func TestTerminal(t *testing.T) {
	t.Parallel()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
		if err := w.Close(); err != nil {
			t.Error(err)
		}
	})
	file, err := os.Create(filepath.Join(t.TempDir(), "log"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := file.Close(); err != nil {
			t.Error(err)
		}
	})
	for name, f := range map[string]*os.File{"a pipe": w, "a regular file": file} {
		if terminal(f) {
			t.Errorf("%s is reported as a terminal", name)
		}
	}
}

func TestEscapesOnAFileThatIsNoConsole(t *testing.T) {
	t.Parallel()
	f, err := os.Create(filepath.Join(t.TempDir(), "out"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	})
	// A Windows console shows escape sequences only once asked to, and a
	// file is no console. Elsewhere terminals take them as they are.
	if got, want := escapes(f), runtime.GOOS != "windows"; got != want {
		t.Errorf("escapes(file) = %t, want %t", got, want)
	}
}
