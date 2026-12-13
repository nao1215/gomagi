package schemata

import (
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

func TestNeedsRaise(t *testing.T) {
	t.Parallel()
	for v, want := range map[string]bool{"": true, "1.16": true, "1.20": true, "1.21": false, "1.21.0": false, "1.26": false} {
		if got := NeedsRaise(v); got != want {
			t.Errorf("NeedsRaise(%q) = %t, want %t", v, got, want)
		}
	}
}

func TestRaise(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src, constraint string
		// commented is the number of constraint lines left in a comment
		// that is not a constraint.
		commented int
	}{
		{"no constraint", "// Package p is p.\npackage p\n\nvar x = 1\n", "go1.21", 0},
		{"a go:build line", "//go:build linux || darwin\n\npackage p\n\nvar x = 1\n", "go1.21 && (linux || darwin)", 0},
		{"old +build lines", "// +build linux darwin\n// +build amd64\n\npackage p\n\nvar x = 1\n", "go1.21 && (linux || darwin) && amd64", 0},
		{"a license block first", "/*\n * Copyright.\n */\n\n// +build !windows\n\npackage p\n\nvar x = 1\n", "go1.21 && !windows", 0},
		{"a +build line in the package doc is not a constraint", "// Package p mentions +build lines.\npackage p\n\n// +build is text here\nvar x = 1\n", "go1.21", 0},
		{"a go:build line inside a block comment is not a constraint", "/*\n//go:build ignore\n*/\n\npackage p\n\nvar x = 1\n", "go1.21", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			// A //line directive with a relative path is read against the
			// file's directory, and /m/p.go is relative on Windows.
			path := filepath.Join(t.TempDir(), "p.go")
			got, err := Raise(path, []byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			if first, _, _ := strings.Cut(string(got), "\n"); first != "//go:build "+c.constraint {
				t.Errorf("first line %q, want //go:build %s\n%s", first, c.constraint, got)
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, path, got, parser.ParseComments)
			if err != nil {
				t.Fatalf("the raised file does not parse: %v\n%s", err, got)
			}
			// The //line directive gives every original line its number back.
			before, _, _ := strings.Cut(c.src, "var x")
			want := strings.Count(before, "\n") + 1
			pos := fset.Position(file.Decls[len(file.Decls)-1].Pos())
			if pos.Filename != path || pos.Line != want {
				t.Errorf("var x is at %s:%d, want %s:%d\n%s", pos.Filename, pos.Line, path, want, got)
			}
			header, _, _ := strings.Cut(string(got), "\npackage ")
			if constraints := strings.Count(header, "//go:build") + strings.Count(header, "// +build "); constraints != 1+c.commented {
				t.Errorf("%d constraint lines, want the new one and %d in comments\n%s", constraints, c.commented, got)
			}
		})
	}
}

// TestRaiseReadsAHeaderWithoutAFinalNewline: the last line of a file that
// ends without a newline is read up to the end of the file.
func TestRaiseReadsAHeaderWithoutAFinalNewline(t *testing.T) {
	t.Parallel()
	got, err := Raise("/m/p.go", []byte("//go:build linux\npackage p"))
	if err != nil {
		t.Fatal(err)
	}
	want := "//go:build go1.21 && linux\n\n//line /m/p.go:1\n//              \npackage p"
	if string(got) != want {
		t.Errorf("Raise:\n got %q\nwant %q", got, want)
	}
}

// TestRaiseKeepsAByteOrderMarkFirst: Go accepts a byte order mark only as
// the first bytes of a file, so the raised file starts with it, and the
// constraint after it is read as the file's.
func TestRaiseKeepsAByteOrderMarkFirst(t *testing.T) {
	t.Parallel()
	got, err := Raise("/m/p.go", []byte("\xef\xbb\xbf//go:build linux\npackage p\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := "\xef\xbb\xbf//go:build go1.21 && linux\n\n//line /m/p.go:1\n//              \npackage p\n"
	if string(got) != want {
		t.Errorf("Raise:\n got %q\nwant %q", got, want)
	}
}
