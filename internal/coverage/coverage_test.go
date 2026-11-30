package coverage

import (
	"path/filepath"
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
