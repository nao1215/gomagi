package coverage

import (
	"cmp"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const profile = `mode: count
example.com/calc/calc.go:12.31,13.13 1 1
example.com/calc/calc.go:13.13,15.3 1 0
example.com/calc/calc.go:20.2,22.10 2 7
example.com/calc/sub/other.go:1.1,9.9 1 1
`

func TestParseAndCovers(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/calc")
	file := filepath.Join(dir, "calc.go")
	got, err := Parse([]byte(profile), "example.com/calc", dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name   string
		p      Pos
		anchor Pos
		want   int64
	}{
		{"inside a block that ran", Pos{12, 40}, Pos{1, 1}, 1},
		{"inside a block that never ran, even with a ran anchor", Pos{14, 5}, Pos{12, 31}, 0},
		{"outside every block, with an anchor in a block that ran", Pos{18, 5}, Pos{20, 2}, 7},
		{"outside every block, with an anchor nowhere", Pos{18, 5}, Pos{30, 1}, 0},
		{"the end position of a block is inside it", Pos{22, 10}, Pos{1, 1}, 7},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if runs := got.Runs(file, c.p, c.anchor); runs != c.want {
				t.Errorf("Runs(%v, anchor %v) = %d, want %d", c.p, c.anchor, runs, c.want)
			}
		})
	}
	if n := len(got[filepath.Join(dir, "other.go")]); n != 0 {
		t.Errorf("a block of a sub-package was kept: %d blocks", n)
	}
}

func TestParseRejectsMalformedLines(t *testing.T) {
	t.Parallel()
	for _, line := range []string{
		"example.com/calc/calc.go",
		"example.com/calc/calc.go:12.31 1 1",
		"example.com/calc/calc.go:12.31,13 1 1",
		"example.com/calc/calc.go:x.1,13.13 1 1",
		"example.com/calc/calc.go:12.31,13.13 1 many",
	} {
		if _, err := Parse([]byte("mode: set\n"+line+"\n"), "example.com/calc", "/src"); err == nil {
			t.Errorf("Parse(%q) succeeded, want an error", line)
		}
	}
}

// FuzzParse checks that Parse never panics and that what it keeps survives
// being written back as a profile and read again.
func FuzzParse(f *testing.F) {
	f.Add([]byte("mode: count\nexample.com/p/p.go:3.14,5.2 2 7\nexample.com/q/q.go:1.1,1.9 1 0\n"))
	f.Add([]byte("mode: set\nexample.com/p/p.go:10.1,12.3 1 1\n\n"))
	f.Add([]byte("example.com/p/p.go:1.1,2.2 1\n"))
	f.Fuzz(func(t *testing.T, profile []byte) {
		dir := filepath.FromSlash("/src/p")
		got, err := Parse(profile, "example.com/p", dir)
		if err != nil {
			return
		}
		var b strings.Builder
		b.WriteString("mode: count\n")
		for file, blocks := range got {
			for _, bl := range blocks {
				fmt.Fprintf(&b, "example.com/p/%s:%d.%d,%d.%d 1 %d\n", filepath.Base(file), bl.Start.Line, bl.Start.Column, bl.End.Line, bl.End.Column, bl.Count)
			}
		}
		again, err := Parse([]byte(b.String()), "example.com/p", dir)
		if err != nil {
			t.Fatalf("a profile written from parsed blocks does not parse: %v\n%s", err, b.String())
		}
		if !reflect.DeepEqual(normalize(got), normalize(again)) {
			t.Errorf("parsed %v, after writing it back %v", got, again)
		}
	})
}

// normalize drops files without blocks and sorts the blocks, so maps that
// differ only in order compare equal.
func normalize(e Executed) Executed {
	out := Executed{}
	for file, blocks := range e {
		if len(blocks) == 0 {
			continue
		}
		sorted := slices.Clone(blocks)
		slices.SortFunc(sorted, func(a, b span) int {
			return cmp.Or(a.Start.compare(b.Start), a.End.compare(b.End), cmp.Compare(a.Count, b.Count))
		})
		out[file] = sorted
	}
	return out
}

func TestFirstInTakesTheFirstBlockOfARange(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/loop")
	file := filepath.Join(dir, "loop.go")
	cases := []struct {
		name, profile string
		want          int64
	}{
		{"the body starts at the brace (Go 1.26)", "mode: count\nexample.com/loop/loop.go:7.21,9.25 2 1\nexample.com/loop/loop.go:9.25,11.3 1 3000000\nexample.com/loop/loop.go:12.2,12.10 1 1\n", 3000000},
		{"the body starts at its first statement (Go 1.27)", "mode: count\nexample.com/loop/loop.go:8.2,9.25 2 1\nexample.com/loop/loop.go:10.3,11.1 1 3000000\nexample.com/loop/loop.go:12.2,12.10 1 1\n", 3000000},
		{"an empty body", "mode: count\nexample.com/loop/loop.go:8.2,9.25 2 1\nexample.com/loop/loop.go:12.2,12.10 1 1\n", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e, err := Parse([]byte(c.profile), "example.com/loop", dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.FirstIn(file, Pos{9, 25}, Pos{11, 2}); got != c.want {
				t.Errorf("FirstIn = %d, want %d", got, c.want)
			}
		})
	}
}

// TestRunsWithOverlappingBlocks: a block that never ran does not hide a
// block that ran and holds the same position.
func TestRunsWithOverlappingBlocks(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/calc")
	file := filepath.Join(dir, "calc.go")
	const overlapping = "mode: count\n" +
		"example.com/calc/calc.go:10.1,20.1 1 0\n" +
		"example.com/calc/calc.go:12.1,14.1 1 5\n"
	got, err := Parse([]byte(overlapping), "example.com/calc", dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		p, anchor Pos
		want      int64
	}{
		{"a position in a block that ran and one that did not", Pos{13, 1}, Pos{1, 1}, 5},
		{"an anchor in a block that ran and one that did not", Pos{30, 1}, Pos{13, 1}, 5},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if runs := got.Runs(file, c.p, c.anchor); runs != c.want {
				t.Errorf("Runs(%v, anchor %v) = %d, want %d", c.p, c.anchor, runs, c.want)
			}
		})
	}
}

func TestFirstInBounds(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/loop")
	file := filepath.Join(dir, "loop.go")
	cases := []struct {
		name, profile string
		want          int64
	}{
		{"a block that starts at the end of the range", "mode: count\nexample.com/loop/loop.go:11.2,12.1 1 4\n", 4},
		{"the earlier of two blocks, listed first", "mode: count\nexample.com/loop/loop.go:9.25,10.1 1 3\nexample.com/loop/loop.go:10.5,11.1 1 8\n", 3},
		{"the earlier of two blocks, listed last", "mode: count\nexample.com/loop/loop.go:10.5,11.1 1 8\nexample.com/loop/loop.go:9.25,10.1 1 3\n", 3},
		{"the first listed of two blocks with the same start", "mode: count\nexample.com/loop/loop.go:9.25,10.1 1 3\nexample.com/loop/loop.go:9.25,11.1 1 8\n", 3},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e, err := Parse([]byte(c.profile), "example.com/loop", dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.FirstIn(file, Pos{9, 25}, Pos{11, 2}); got != c.want {
				t.Errorf("FirstIn = %d, want %d", got, c.want)
			}
		})
	}
}

// TestParseSkipsWhatIsNoBlockOfThePackage: blank lines, blocks of other
// packages before the package's own, and lines longer than the scanner's
// first buffer do not stop the package's blocks from being read.
func TestParseSkipsWhatIsNoBlockOfThePackage(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/calc")
	file := filepath.Join(dir, "calc.go")
	cases := []struct {
		name, profile string
	}{
		{"a blank line", "mode: count\n\nexample.com/calc/calc.go:1.1,2.1 1 6\n"},
		{"another package first", "mode: count\nexample.com/other/o.go:1.1,2.1 1 1\nexample.com/calc/calc.go:1.1,2.1 1 6\n"},
		{"a line longer than 64 KiB", "mode: count\nexample.com/other/" + strings.Repeat("a", 70000) + ".go:1.1,2.1 1 1\nexample.com/calc/calc.go:1.1,2.1 1 6\n"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e, err := Parse([]byte(c.profile), "example.com/calc", dir)
			if err != nil {
				t.Fatal(err)
			}
			if got := e.Runs(file, Pos{1, 5}, Pos{1, 5}); got != 6 {
				t.Errorf("Runs = %d, want 6", got)
			}
		})
	}
}

func TestParseEachSplitsThePackages(t *testing.T) {
	t.Parallel()
	calc, sub := filepath.FromSlash("/src/calc"), filepath.FromSlash("/src/calc/sub")
	got, err := ParseEach([]byte(profile), map[string]string{
		"example.com/calc":     calc,
		"example.com/calc/sub": sub,
		"example.com/none":     filepath.FromSlash("/src/none"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := got["example.com/calc"].Runs(filepath.Join(calc, "calc.go"), Pos{Line: 21, Column: 1}, Pos{}); n != 7 {
		t.Errorf("calc.go:21 ran %d times, want 7", n)
	}
	if n := got["example.com/calc/sub"].Runs(filepath.Join(sub, "other.go"), Pos{Line: 5, Column: 1}, Pos{}); n != 1 {
		t.Errorf("sub/other.go:5 ran %d times, want 1", n)
	}
	if e, ok := got["example.com/none"]; !ok || len(e) != 0 {
		t.Errorf("a package without blocks = %v, %v; want an empty Executed", e, ok)
	}
	if _, ok := got["example.com/other"]; ok {
		t.Error("ParseEach returned a package it was not asked for")
	}
}

// TestRunsAddsTheCountsOfEveryProcess: a test and a process it starts each
// write their counts of one block, and the code ran as often as both say.
func TestRunsAddsTheCountsOfEveryProcess(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/calc")
	file := filepath.Join(dir, "calc.go")
	both := "mode: count\nexample.com/calc/calc.go:3.24,3.40 1 1\nexample.com/calc/calc.go:3.24,3.40 1 1100000\nexample.com/calc/calc.go:5.1,5.9 1 2\nexample.com/calc/calc.go:5.1,5.9 1 3\n"
	got, err := Parse([]byte(both), "example.com/calc", dir)
	if err != nil {
		t.Fatal(err)
	}
	if runs := got.Runs(file, Pos{3, 30}, Pos{3, 30}); runs != 1100001 {
		t.Errorf("inside the block: Runs = %d, want 1100001", runs)
	}
	if runs := got.Runs(file, Pos{4, 1}, Pos{5, 2}); runs != 5 {
		t.Errorf("by the anchor: Runs = %d, want 5", runs)
	}
}

// TestParseEachTakesAFileNamedByItsPath: a command built from named files,
// as go run main.go builds it, writes the path of each file where a
// package writes its import path.
func TestParseEachTakesAFileNamedByItsPath(t *testing.T) {
	t.Parallel()
	dir := filepath.FromSlash("/src/cmd")
	file := filepath.Join(dir, "main.go")
	for name, dir := range map[string]string{file: dir, `C:\src\cmd\main.go`: `C:\src\cmd`} {
		got, err := ParseEach([]byte("mode: set\n"+name+":3.13,5.2 1 1\n"), map[string]string{"example.com/cmd": dir})
		if err != nil {
			t.Fatal(err)
		}
		if n := got["example.com/cmd"].Runs(name, Pos{Line: 4, Column: 2}, Pos{}); n != 1 {
			t.Errorf("%s:4 ran %d times, want 1", name, n)
		}
	}
}
