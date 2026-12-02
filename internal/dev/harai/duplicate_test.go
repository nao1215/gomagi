package harai

import (
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// writeTree writes files, by slash-separated path relative to a new
// temporary directory, and returns the directory.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// findingStrings returns the findings in their String form, in order.
func findingStrings(fs []Finding) []string {
	out := make([]string, 0, len(fs))
	for _, f := range fs {
		out = append(out, f.String())
	}
	return out
}

func TestFindDuplicates(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		opts duplicateOptions
		want []string
	}{
		{
			// The window "I += L ; return I ;" holds 7 tokens: the scanner ends
			// it with an automatic semicolon.
			name: "a list exactly one window long is compared, and a window of exactly the fewest tokens",
			src:  "package p\n\nfunc a(x int) int {\n\tx += 2\n\treturn x\n}\n\nfunc b(y int) int {\n\ty += 3\n\treturn y\n}\n",
			opts: duplicateOptions{Statements: 2, Tokens: 7},
			want: []string{"p.go:9: [duplicate] lines 9-10 repeat p.go:4-5; share one implementation"},
		},
		{
			name: "a window of fewer tokens is not compared",
			src:  "package p\n\nfunc a(x int) int {\n\tx += 2\n\treturn x\n}\n\nfunc b(y int) int {\n\ty += 3\n\treturn y\n}\n",
			opts: duplicateOptions{Statements: 2, Tokens: 8},
			want: nil,
		},
		{
			name: "a run of calls is skipped and the windows after it are still compared",
			src:  "package p\n\nfunc a(x int) int {\n\tprintln(x)\n\tprintln(x)\n\tx += 2\n\treturn x\n}\n\nfunc b(y int) int {\n\ty += 3\n\treturn y\n}\n",
			opts: duplicateOptions{Statements: 2, Tokens: 7},
			want: []string{"p.go:11: [duplicate] lines 11-12 repeat p.go:6-7; share one implementation"},
		},
		{
			name: "a window that repeats one it overlaps is not reported",
			src:  "package p\n\nfunc a(x int) int {\n\tx += 1\n\tx += 1\n\tx += 1\n\treturn x\n}\n",
			opts: duplicateOptions{Statements: 2, Tokens: 7},
			want: nil,
		},
		{
			name: "a long copy is reported once",
			src:  "package p\n\nfunc a(x int) int {\n\tx += 1\n\tx -= 2\n\tx *= 3\n\treturn x\n}\n\nfunc b(y int) int {\n\ty += 4\n\ty -= 5\n\ty *= 6\n\treturn y\n}\n",
			opts: duplicateOptions{Statements: 2, Tokens: 7},
			want: []string{"p.go:11: [duplicate] lines 11-12 repeat p.go:4-5; share one implementation"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			root := writeTree(t, map[string]string{"p.go": c.src})
			findings, err := findDuplicates(root, c.opts)
			if err != nil {
				t.Fatal(err)
			}
			if got := findingStrings(findings); !slices.Equal(got, c.want) {
				t.Errorf("findings:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestOverlaps(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		a, b window
		want bool
	}{
		{"the same lines", window{"a.go", 3, 5}, window{"a.go", 3, 5}, true},
		{"b starts on a's last line", window{"a.go", 3, 5}, window{"a.go", 5, 7}, true},
		{"b ends on a's first line", window{"a.go", 3, 5}, window{"a.go", 1, 3}, true},
		{"b starts after a", window{"a.go", 3, 5}, window{"a.go", 6, 8}, false},
		{"b ends before a", window{"a.go", 3, 5}, window{"a.go", 1, 2}, false},
		{"the same lines of another file", window{"a.go", 3, 5}, window{"b.go", 3, 5}, false},
	}
	for _, c := range cases {
		if got := overlaps(c.a, c.b); got != c.want {
			t.Errorf("%s: overlaps(%v, %v) = %t, want %t", c.name, c.a, c.b, got, c.want)
		}
	}
}

func TestExtends(t *testing.T) {
	t.Parallel()
	reported := map[string]window{"a.go:b.go": {"b.go", 10, 13}}
	earlier := window{"a.go", 3, 6}
	cases := []struct {
		name string
		w    window
		want bool
	}{
		{"inside the reported copy", window{"b.go", 11, 14}, true},
		{"right after the reported copy", window{"b.go", 14, 17}, true},
		{"a line after the reported copy", window{"b.go", 15, 18}, false},
		{"no copy reported between the files", window{"c.go", 11, 14}, false},
	}
	for _, c := range cases {
		if got := extends(reported, earlier, c.w); got != c.want {
			t.Errorf("%s: extends(%v) = %t, want %t", c.name, c.w, got, c.want)
		}
	}
}

func TestNormalize(t *testing.T) {
	t.Parallel()
	cases := []struct {
		src  string
		want string
		n    int
	}{
		{src: "x + 1", want: "I + L ; ", n: 4},
		{src: `f("a", b)`, want: "I ( L , I ) ; ", n: 7},
		{src: "if a < 2.5 {}", want: "if I < L { } ; ", n: 7},
	}
	for _, c := range cases {
		fset := token.NewFileSet()
		file := fset.AddFile("", -1, len(c.src))
		got, n := normalize(fset, []byte(c.src), file.Pos(0), file.Pos(len(c.src)))
		if got != c.want || n != c.n {
			t.Errorf("normalize(%q) = %q, %d, want %q, %d", c.src, got, n, c.want, c.n)
		}
	}
}

func TestSourceFiles(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"go.mod":           "module example.com/m\n",
		"main.go":          "package main\n",
		"main_test.go":     "package main\n",
		"pkg/p.go":         "package pkg\n",
		"testdata/t.go":    "package t\n",
		".hidden/h.go":     "package h\n",
		"nested/go.mod":    "module example.com/nested\n",
		"nested/n.go":      "package n\n",
		"notes/readme.txt": "not Go\n",
	})
	files, err := sourceFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(files))
	for _, f := range files {
		got = append(got, relative(root, f))
	}
	if want := []string{"main.go", "pkg/p.go"}; !slices.Equal(got, want) {
		t.Errorf("source files %q, want %q", got, want)
	}
}
