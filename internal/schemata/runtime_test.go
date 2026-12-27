package schemata

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/mutant"
)

func TestRuntimeCompilesBesideTheNamesItImports(t *testing.T) {
	t.Parallel()
	// A package may declare at file scope the names of the packages the
	// runtime imports, as golang/snappy's tests declare cmp.
	const src = `package p

func cmp(a, b []byte) error { return nil }

var os, metrics, strconv, runtime, atomic int
`
	if err := checkWithRuntime(t, src); err != nil {
		t.Errorf("the runtime does not type-check beside the package: %v", err)
	}
}

// TestHelpersDoWhatTheMutantsSay ties the three places that describe an
// operator: the mutants the finder makes, the helper the rewriting calls,
// and what that helper computes when a mutant is active.
func TestHelpersDoWhatTheMutantsSay(t *testing.T) {
	t.Parallel()
	does := map[string][2]string{}
	for _, h := range binaryHelpers {
		does[h.name] = [2]string{h.original, h.mutant}
	}
	for _, h := range shiftHelpers {
		does[h.name] = [2]string{h.original, h.mutant}
	}
	for _, h := range assignHelpers {
		does[h.name] = [2]string{h.original, h.mutant}
	}
	src := `package p

func f(a, b int, u uint, x bool) int {
	_ = a+b + a-b + a*b + a/b + a%b + a&b + a|b + a^b + a&^b + a<<u + a>>u
	_ = a < b || a <= b && a > b || a >= b
	_ = x && x || x
	a += b; a -= b; a *= b; a /= b; a &= b; a |= b; a ^= b; a &^= b; a <<= u; a >>= u
	return a
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	ordered := map[string]orderedHelper{}
	for _, h := range orderedHelpers {
		ordered[h.name] = h
	}
	checked := 0
	for _, s := range mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{}) {
		name := helperNames[s.Op]
		for _, m := range s.Mutants {
			if m.Kind == mutant.RemoveSelfAssignments {
				continue
			}
			var original, mutated string
			if h, ok := ordered[name]; ok {
				original, mutated = h.original, h.negation
				if m.Kind == mutant.ConditionalsBoundary {
					mutated = h.boundary
				}
			} else if d, ok := does[name]; ok {
				original, mutated = d[0], d[1]
			} else {
				continue
			}
			checked++
			if original != m.From.String() || mutated != m.To.String() {
				t.Errorf("%s at %d:%d: helper %s computes %s -> %s, the mutant says %s -> %s",
					m.Kind, s.Line, s.Column, name, original, mutated, m.From, m.To)
			}
		}
	}
	if checked < 30 {
		t.Errorf("checked only %d mutants", checked)
	}
}

// TestWithRuntimeKeepsEveryLine: the helpers' imports join the line of the
// package clause, the switch joins the line where the imports end, and the
// other declarations follow the last line, so a header, a build constraint
// and every line after them stay where they were.
func TestWithRuntimeKeepsEveryLine(t *testing.T) {
	t.Parallel()
	src := "// Copyright header.\n\n//go:build linux || !linux\n\n// Package p does little.\npackage p // a comment after the name\n\nimport \"os\"\n\nvar _ = os.Args\n"
	got, err := WithRuntime([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	wantStart := "// Copyright header.\n\n//go:build linux || !linux\n\n// Package p does little.\npackage p; import (_gomagiCmp \"cmp\"; _gomagiContext \"context\"; _gomagiOS \"os\"; _gomagiMetrics \"runtime/metrics\"; _gomagiStrconv \"strconv\"; _gomagiRuntime \"runtime\"; _gomagiAtomic \"sync/atomic\") // a comment after the name\n\nimport \"os\"; var (_gomagiPassed = _gomagiPass(); _gomagiActive = int(_gomagiEnv(\"GOMAGI_ACTIVE\")); _gomagiLimit = _gomagiNoLimit(_gomagiEnv(\"GOMAGI_HIT_LIMIT\")); _gomagiMemory = _gomagiEnv(\"GOMAGI_MEMORY_LIMIT\"); _gomagiLoopLimit = _gomagiNoLimit(_gomagiEnv(\"GOMAGI_LOOP_LIMIT\")); _gomagiHits _gomagiAtomic.Int64; _gomagiLoops _gomagiAtomic.Int64)\n\nvar _ = os.Args\n"
	if !strings.HasPrefix(string(got), wantStart) {
		t.Errorf("WithRuntime starts with\n%s\nwant\n%s", got[:min(len(got), len(wantStart))], wantStart)
	}
	if err := checkWithRuntime(t, src); err != nil {
		t.Errorf("the file with the helpers does not type-check: %v", err)
	}
}

// TestWithRuntimePutsTheSwitchAfterTheImports: the switch is declared on the
// line where the file's imports end, or on the line of the package clause
// in a file with none, before the file's first variable.
func TestWithRuntimePutsTheSwitchAfterTheImports(t *testing.T) {
	t.Parallel()
	const switchDecl = `var (_gomagiPassed = _gomagiPass(); _gomagiActive = int(_gomagiEnv("GOMAGI_ACTIVE")); _gomagiLimit = _gomagiNoLimit(_gomagiEnv("GOMAGI_HIT_LIMIT")); _gomagiMemory = _gomagiEnv("GOMAGI_MEMORY_LIMIT"); _gomagiLoopLimit = _gomagiNoLimit(_gomagiEnv("GOMAGI_LOOP_LIMIT")); _gomagiHits _gomagiAtomic.Int64; _gomagiLoops _gomagiAtomic.Int64)`
	const ours = `; import (_gomagiCmp "cmp"; _gomagiContext "context"; _gomagiOS "os"; _gomagiMetrics "runtime/metrics"; _gomagiStrconv "strconv"; _gomagiRuntime "runtime"; _gomagiAtomic "sync/atomic")`
	cases := []struct {
		name, src, wantStart string
	}{
		{
			name:      "no imports",
			src:       "package p\n\nvar n = 1\n",
			wantStart: "package p" + ours + "; " + switchDecl + "\n\nvar n = 1\n",
		},
		{
			name:      "an import group with a comment after it",
			src:       "package p\n\nimport (\n\t\"os\"\n\t\"strings\"\n) // used below\n\nvar n = len(os.Args) + strings.Count(\"\", \"\")\n",
			wantStart: "package p" + ours + "\n\nimport (\n\t\"os\"\n\t\"strings\"\n); " + switchDecl + " // used below\n\nvar n = len(os.Args) + strings.Count(\"\", \"\")\n",
		},
		{
			name:      "two import declarations",
			src:       "package p\n\nimport \"os\"\nimport \"strings\"\n\nvar n = len(os.Args) + strings.Count(\"\", \"\")\n",
			wantStart: "package p" + ours + "\n\nimport \"os\"\nimport \"strings\"; " + switchDecl + "\n\nvar n = len(os.Args) + strings.Count(\"\", \"\")\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, err := WithRuntime([]byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.HasPrefix(string(got), c.wantStart) {
				t.Errorf("WithRuntime starts with\n%s\nwant\n%s", got[:min(len(got), len(c.wantStart))], c.wantStart)
			}
			if err := checkWithRuntime(t, c.src); err != nil {
				t.Errorf("the file with the helpers does not type-check: %v", err)
			}
		})
	}
}

// TestHost: the helpers go into the first file the go command compiles
// when every build of the package holds it, so a test that builds the
// package for another system, with other tags or with another Go still
// finds them; otherwise into the first rewritten file, as Host's "" says.
func TestHost(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		sources map[string]string
		want    string
	}{
		{
			name:    "the first file by name",
			sources: map[string]string{"/p/b.go": "package p\n", "/p/a.go": "package p\n"},
			want:    "/p/a.go",
		},
		{
			name:    "a first file named for a system",
			sources: map[string]string{"/p/a_linux.go": "package p\n", "/p/z.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a first file named for an architecture",
			sources: map[string]string{"/p/a_amd64.go": "package p\n", "/p/z.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a first file with a go:build line",
			sources: map[string]string{"/p/a.go": "//go:build linux\n\npackage p\n", "/p/b.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a first file with a negated constraint",
			sources: map[string]string{"/p/a.go": "//go:build !windows\n\npackage p\n", "/p/b.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a first file with a Go version constraint",
			sources: map[string]string{"/p/a.go": "//go:build go1.26\n\npackage p\n", "/p/b.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a first file with a +build line",
			sources: map[string]string{"/p/a.go": "// +build custom\n\npackage p\n", "/p/b.go": "package p\n"},
			want:    "",
		},
		{
			name:    "a constraint in a comment after the package clause does not count",
			sources: map[string]string{"/p/a.go": "package p\n\n//go:build linux\nvar x = 1\n"},
			want:    "/p/a.go",
		},
		{
			name:    "a file that imports C compiles after the others",
			sources: map[string]string{"/p/a.go": "package p\n\nimport \"C\"\n", "/p/b.go": "package p\n"},
			want:    "/p/b.go",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sources := map[string][]byte{}
			for path, src := range c.sources {
				sources[filepath.FromSlash(path)] = []byte(src)
			}
			want := c.want
			if want != "" {
				want = filepath.FromSlash(want)
			}
			if got := Host(sources); got != want {
				t.Errorf("Host = %q, want %q", got, want)
			}
		})
	}
}
