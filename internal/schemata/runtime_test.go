package schemata

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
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
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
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
// package clause and their declarations follow the last line, so a header,
// a build constraint and every line after them stay where they were.
func TestWithRuntimeKeepsEveryLine(t *testing.T) {
	t.Parallel()
	src := "// Copyright header.\n\n//go:build linux || !linux\n\n// Package p does little.\npackage p // a comment after the name\n\nimport \"os\"\n\nvar _ = os.Args\n"
	got, err := WithRuntime([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	wantStart := "// Copyright header.\n\n//go:build linux || !linux\n\n// Package p does little.\npackage p; import (_gomagiCmp \"cmp\"; _gomagiOS \"os\"; _gomagiMetrics \"runtime/metrics\"; _gomagiStrconv \"strconv\"; _gomagiRuntime \"runtime\"; _gomagiAtomic \"sync/atomic\") // a comment after the name\n\nimport \"os\"\n\nvar _ = os.Args\n"
	if !strings.HasPrefix(string(got), wantStart) {
		t.Errorf("WithRuntime starts with\n%s\nwant\n%s", got[:min(len(got), len(wantStart))], wantStart)
	}
	if err := checkWithRuntime(t, src); err != nil {
		t.Errorf("the file with the helpers does not type-check: %v", err)
	}
}
