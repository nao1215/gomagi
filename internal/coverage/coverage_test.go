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
		slices.SortFunc(sorted, func(a, b Block) int {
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
