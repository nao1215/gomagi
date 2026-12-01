package schemata

import (
	"go/parser"
	"go/token"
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
	}{
		{"no constraint", "// Package p is p.\npackage p\n\nvar x = 1\n", "go1.21"},
		{"a go:build line", "//go:build linux || darwin\n\npackage p\n\nvar x = 1\n", "go1.21 && (linux || darwin)"},
		{"old +build lines", "// +build linux darwin\n// +build amd64\n\npackage p\n\nvar x = 1\n", "go1.21 && (linux || darwin) && amd64"},
		{"a license block first", "/*\n * Copyright.\n */\n\n// +build !windows\n\npackage p\n\nvar x = 1\n", "go1.21 && !windows"},
		{"a +build line in the package doc is not a constraint", "// Package p mentions +build lines.\npackage p\n\n// +build is text here\nvar x = 1\n", "go1.21"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := Raise("/m/p.go", []byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			if first, _, _ := strings.Cut(string(got), "\n"); first != "//go:build "+c.constraint {
				t.Errorf("first line %q, want //go:build %s\n%s", first, c.constraint, got)
			}
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "/m/p.go", got, parser.ParseComments)
			if err != nil {
				t.Fatalf("the raised file does not parse: %v\n%s", err, got)
			}
			// The //line directive gives every original line its number back.
			before, _, _ := strings.Cut(c.src, "var x")
			want := strings.Count(before, "\n") + 1
			pos := fset.Position(file.Decls[len(file.Decls)-1].Pos())
			if pos.Filename != "/m/p.go" || pos.Line != want {
				t.Errorf("var x is at %s:%d, want /m/p.go:%d\n%s", pos.Filename, pos.Line, want, got)
			}
			header, _, _ := strings.Cut(string(got), "\npackage ")
			if constraints := strings.Count(header, "//go:build") + strings.Count(header, "// +build "); constraints != 1 {
				t.Errorf("%d constraint lines, want only the new one\n%s", constraints, got)
			}
		})
	}
}
