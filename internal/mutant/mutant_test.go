package mutant

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

func find(t *testing.T, src string) []Site {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("p", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	return Find(fset, []*ast.File{file}, info, pkg)
}

func TestFind(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		src      string
		kinds    []Kind
		fallback bool
		constant bool
		typeArg  string
	}{
		{"an ordered comparison has a boundary and a negation mutant", "package p\nfunc f(a, b int) bool { return a < b }", []Kind{ConditionalsBoundary, ConditionalsNegation}, false, false, ""},
		{"equality has only a negation mutant", "package p\nfunc f(a, b int) bool { return a == b }", []Kind{ConditionalsNegation}, false, false, ""},
		{"binary minus is one arithmetic mutant", "package p\nfunc f(a, b int) int { return a - b }", []Kind{ArithmeticBase}, false, false, ""},
		{"unary minus inverts", "package p\nfunc f(a int) int { return -a }", []Kind{InvertNegatives}, false, false, ""},
		{"a typed constant names its type", "package p\nimport \"time\"\nfunc f() time.Duration { return 2 * time.Second }", []Kind{ArithmeticBase}, false, false, "time.Duration"},
		{"a constant declaration is rebuilt and reached by every test", "package p\nconst n = 4 * 25", []Kind{ArithmeticBase}, true, true, ""},
		{"an array length is a constant context", "package p\nvar a [2 + 1]int", []Kind{ArithmeticBase}, true, true, ""},
		{"a map element cannot be incremented through its address", "package p\nfunc f(m map[string]int) { m[\"k\"]++ }", []Kind{IncrementDecrement}, true, false, ""},
		{"a slice element can", "package p\nfunc f(s []int) { s[0]++ }", []Kind{IncrementDecrement}, false, false, ""},
		{"&& swaps with ||", "package p\nfunc f(a, b bool) bool { return a && b }", []Kind{InvertLogical}, false, false, ""},
		{"break in a loop becomes continue", "package p\nfunc f() {\n\tfor {\n\t\tbreak\n\t}\n}", []Kind{InvertLoopCtrl}, false, false, ""},
		{"+= inverts and is removed", "package p\nfunc f(x, y int) int { x += y; return x }", []Kind{InvertAssignments, RemoveSelfAssignments}, false, false, ""},
		{"string += is only removed", "package p\nfunc f(x, y string) string { x += y; return x }", []Kind{RemoveSelfAssignments}, false, false, ""},
		{"%= is only removed", "package p\nfunc f(x, y int) int { x %= y; return x }", []Kind{RemoveSelfAssignments}, false, false, ""},
		{"&= inverts as a bitwise assignment", "package p\nfunc f(x, y uint) uint { x &= y; return x }", []Kind{InvertBitwiseAssignments, RemoveSelfAssignments}, false, false, ""},
		{"a map element assignment is rebuilt", "package p\nfunc f(m map[string]int) { m[\"k\"] -= 2 }", []Kind{InvertAssignments, RemoveSelfAssignments}, true, false, ""},
		{"arithmetic on a type parameter", "package p\nfunc f[T ~int](a, b T) T { return a * b }", []Kind{ArithmeticBase}, false, false, ""},
		{"a bitwise or of a type parameter", "package p\nfunc f[T ~uint8 | ~uint16](a, b T) T { return a | b }", []Kind{InvertBitwise}, false, false, ""},
		{"a constant of a dot-imported package names its type as the file does", "package p\nimport . \"time\"\nfunc f() Duration { return 2 * Second }", []Kind{ArithmeticBase}, false, false, "Duration"},
		{"a constant of a renamed import names its type", "package p\nimport tm \"time\"\nfunc f() tm.Duration { return 2 * tm.Second }", []Kind{ArithmeticBase}, false, false, "tm.Duration"},
		{"a bitwise and of integers", "package p\nfunc f(x, y int) int { return x & y }", []Kind{InvertBitwise}, false, false, ""},
		{"a shifted untyped constant names the result type", "package p\nfunc f(n uint) uint64 { return 1 << n }", []Kind{InvertBitwise}, false, false, "uint64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sites := find(t, c.src)
			if len(sites) != 1 {
				t.Fatalf("got %d sites, want 1", len(sites))
			}
			s := sites[0]
			if len(s.Mutants) != len(c.kinds) {
				t.Fatalf("got %d mutants, want %d", len(s.Mutants), len(c.kinds))
			}
			for i, k := range c.kinds {
				if s.Mutants[i].Kind != k || s.Mutants[i].ID != i+1 {
					t.Errorf("mutant %d = %s #%d, want %s #%d", i, s.Mutants[i].Kind, s.Mutants[i].ID, k, i+1)
				}
			}
			if s.Fallback != c.fallback || s.Constant != c.constant || s.TypeArg != c.typeArg {
				t.Errorf("fallback=%v constant=%v typeArg=%q, want %v %v %q", s.Fallback, s.Constant, s.TypeArg, c.fallback, c.constant, c.typeArg)
			}
		})
	}
}

func TestFindSkips(t *testing.T) {
	t.Parallel()
	for _, src := range []string{
		"package p\nfunc f(a, b string) string { return a + b }",
		"// Code generated by hand. DO NOT EDIT.\n\npackage p\nfunc f(a, b int) int { return a + b }",
		"package p\nfunc f() { switch { default: break } }",
		"package p\nfunc f() {\nL:\n\tfor {\n\t\tbreak L\n\t}\n}",
		"package p\nfunc f[T int | float64](v T) T { return v }",
		"package p\nfunc f(wait func() bool) int {\n\tfor {\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t\treturn 1\n\t}\n}",
		"package p\ntype Number interface{ int | uint | ~int8 }",
	} {
		if sites := find(t, src); len(sites) != 0 {
			t.Errorf("found %d sites in %q, want none", len(sites), src)
		}
	}
}

func TestFindIgnoresMarkedCode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		src   string
		lines []int
	}{
		{"a trailing comment ignores its line", "package p\nfunc f(a, b int) int {\n\tx := a + b //gomagi:ignore logging only\n\treturn x - a\n}", []int{4}},
		{"a doc comment ignores the function", "package p\n//gomagi:ignore generated tables\nfunc f(a, b int) int {\n\treturn a + b\n}\nfunc g(a int) int { return -a }", []int{6}},
		{"the comment on the line above does not ignore the next line", "package p\nfunc f(a, b int) int {\n\t//gomagi:ignore\n\treturn a + b\n}", []int{4}},
		{"a comment in the body ignores only its line", "package p\nfunc f(a, b int) int {\n\tif a > b { //gomagi:ignore\n\t\treturn a\n\t}\n\treturn a * b\n}", []int{6}},
		{"a longer word is not the directive", "package p\nfunc f(a, b int) int { return a + b } //gomagi:ignored", []int{2}},
		{"a spaced comment is not the directive", "package p\nfunc f(a, b int) int { return a + b } // gomagi:ignore", []int{2}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var lines []int
			for _, s := range find(t, c.src) {
				lines = append(lines, s.Line)
			}
			if !slices.Equal(lines, c.lines) {
				t.Errorf("sites on lines %v, want %v", lines, c.lines)
			}
		})
	}
}

func TestFindKeepsAContinueOnlyWhereABreakCompiles(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		body  string
		sites int
	}{
		{"a loop with a break of its own can take another", "for {\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t\tbreak\n\t}\n\treturn 1", 2},
		// Only the switch's break becomes a continue; the loop's continue stays.
		{"a break of a nested switch leaves the loop endless", "for {\n\t\tswitch {\n\t\tcase wait():\n\t\t\tbreak\n\t\t}\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t\treturn 1\n\t}", 1},
		{"a labeled break may leave the loop", "L:\n\tfor {\n\t\tfor wait() {\n\t\t\tbreak L\n\t\t}\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t\treturn 1\n\t}\n\treturn 0", 1},
		{"a range loop is never endless", "for range 3 {\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t}\n\treturn 1", 1},
		{"an endless loop in a function literal with results", "g := func() int {\n\t\tfor {\n\t\t\tif wait() {\n\t\t\t\tcontinue\n\t\t\t}\n\t\t\treturn 1\n\t\t}\n\t}\n\treturn g()", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package p\nfunc wait() bool { return true }\nfunc f() int {\n\t" + c.body + "\n}"
			n := 0
			for _, s := range find(t, src) {
				if s.Shape == ShapeBranch {
					n++
				}
			}
			if n != c.sites {
				t.Errorf("%d branch sites, want %d\n%s", n, c.sites, src)
			}
		})
	}
}

func TestAnchor(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(v int) int {\n\tswitch {\n\tcase v < 0:\n\t\treturn 1\n\t}\n\tfor i := 0; i < v; i++ {\n\t}\n\treturn 0\n}\n"
	want := map[int]int{5: 4, 8: 8}
	for _, s := range find(t, src) {
		if line, ok := want[s.Line]; ok && s.AnchorLine != line {
			t.Errorf("site on line %d anchors at line %d, want %d", s.Line, s.AnchorLine, line)
		}
	}
}

func TestLoopBody(t *testing.T) {
	t.Parallel()
	// Line 4 holds the condition and the post statement of a for loop, line
	// 5 a site in its body, line 7 a site outside any loop header.
	src := "package p\n\nfunc f(v int) int {\n\tfor i := 0; i < v; i++ {\n\t\tv = v + 1\n\t}\n\treturn v - 1\n}\n"
	want := map[string][2]int{"4 <": {4, 26}, "4 ++": {4, 26}, "5 +": {0, 0}, "7 -": {0, 0}}
	got := map[string][2]int{}
	for _, s := range find(t, src) {
		got[fmt.Sprintf("%d %s", s.Line, s.Op)] = [2]int{s.BodyLine, s.BodyColumn}
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("site %s: body at %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
}

func TestApply(t *testing.T) {
	t.Parallel()
	src := []byte("package p\n\nconst n = 4 * 25\n")
	site := Site{Op: token.MUL, OpOffset: strings.Index(string(src), "*")}
	got := Apply(src, &site, Mutant{From: token.MUL, To: token.QUO})
	if want := "package p\n\nconst n = 4 / 25\n"; string(got) != want {
		t.Errorf("Apply = %q, want %q", got, want)
	}
}
