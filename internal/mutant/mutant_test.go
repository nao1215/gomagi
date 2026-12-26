package mutant

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"pgregory.net/rapid"
)

func find(t *testing.T, src string) []Site {
	t.Helper()
	return findFiles(t, [][2]string{{"p.go", src}})
}

// findFiles type-checks the files, each a name and a source, as one package
// and returns the sites Find reports for them in the order given, with the
// optional kinds asked for.
func findFiles(t *testing.T, sources [][2]string, optional ...Kind) []Site {
	t.Helper()
	return findWanted(t, sources, Wanted{Optional: optional})
}

// findWanted is findFiles with every choice of Find.
func findWanted(t *testing.T, sources [][2]string, want Wanted) []Site {
	t.Helper()
	fset := token.NewFileSet()
	var files []*ast.File
	for _, src := range sources {
		file, err := parser.ParseFile(fset, src[0], src[1], parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, file)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	pkg, err := conf.Check("p", fset, files, info)
	if err != nil {
		t.Fatal(err)
	}
	return Find(fset, files, info, pkg, want)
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
		{"a constant shift in a float context is rebuilt", "package p\nvar m = map[string]float64{\"KiB\": 1 << 10}", []Kind{InvertBitwise}, true, false, ""},
		{"a bitwise or of a type parameter", "package p\nfunc f[T ~uint8 | ~uint16](a, b T) T { return a | b }", []Kind{InvertBitwise}, false, false, ""},
		{"a constant of a dot-imported package names its type as the file does", "package p\nimport . \"time\"\nfunc f() Duration { return 2 * Second }", []Kind{ArithmeticBase}, false, false, "Duration"},
		{"a constant of a renamed import names its type", "package p\nimport tm \"time\"\nfunc f() tm.Duration { return 2 * tm.Second }", []Kind{ArithmeticBase}, false, false, "tm.Duration"},
		{"a bitwise and of integers", "package p\nfunc f(x, y int) int { return x & y }", []Kind{InvertBitwise}, false, false, ""},
		{"a constant float sum is rebuilt, since a helper would round each operand", "package p\nfunc f() float64 { return 0.1 + 0.2 }", []Kind{ArithmeticBase}, true, false, ""},
		{"a constant integer quotient in a float context is rebuilt", "package p\nfunc f() float64 { return 1 / 3 }", []Kind{ArithmeticBase}, true, false, ""},
		{"a constant float comparison is rebuilt", "package p\nfunc f() bool { return 0.30000000000000001 > 0.3 }", []Kind{ConditionalsBoundary, ConditionalsNegation}, true, false, ""},
		{"a shifted untyped constant names the result type", "package p\nfunc f(n uint) uint64 { return 1 << n }", []Kind{InvertBitwise}, false, false, "uint64"},
		{"a shifted untyped constant names a type parameter", "package p\nfunc f[T ~int](n uint) T { return 1 << n }", []Kind{InvertBitwise}, false, false, "T"},
		{"a shifted untyped constant whose result type is hidden is rebuilt", "package p\nfunc f(n uint) uint64 {\n\tvar r uint64\n\tuint64 := 1\n\t_ = uint64\n\tr = 1 << n\n\treturn r\n}", []Kind{InvertBitwise}, true, false, ""},
		{"a constant and a variable need no type argument", "package p\nfunc f(x int) int { return 1 & x }", []Kind{InvertBitwise}, false, false, ""},
		{"a parenthesized array length is a constant context", "package p\nvar a [(2 + 1)]int", []Kind{ArithmeticBase}, true, true, ""},
		{"a typed string constant comparison names its type", "package p\nfunc f() bool {\n\tconst s string = \"a\"\n\treturn s < \"b\"\n}", []Kind{ConditionalsBoundary, ConditionalsNegation}, false, false, "string"},
		{"a float constant in an integer context is rebuilt, since a helper would truncate it", "package p\nfunc f() int { return 1.5 * 2 }", []Kind{ArithmeticBase}, true, false, ""},
		{"a call in the right operand of && is no recover", "package p\nfunc g() bool { return true }\nfunc f(a bool) bool { return a && g() }", []Kind{InvertLogical}, false, false, ""},
		{"a blank import after the named one does not rename the package", "package p\nimport \"time\"\nimport _ \"time\"\nfunc f() time.Duration { return 2 * time.Second }", []Kind{ArithmeticBase}, false, false, "time.Duration"},
		{"a blank import before the named one does not hide it", "package p\nimport _ \"time\"\nimport \"time\"\nfunc f() time.Duration { return 2 * time.Second }", []Kind{ArithmeticBase}, false, false, "time.Duration"},
		{"a variable hides the package of a constant's type", "package p\nimport \"time\"\nconst d = time.Second\nfunc f() time.Duration {\n\ttime := 0\n\t_ = time\n\treturn 2 * d\n}", []Kind{ArithmeticBase}, true, false, ""},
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
		"package p\n//line virtual.go:100\nfunc f(n int) int { return n * 2 }",
		"package p\nfunc f() int { return 1.0 << 2 }",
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
		{"a doc comment ignores a function after one without it", "package p\nfunc g(a int) int { return -a }\n//gomagi:ignore\nfunc f(a, b int) int {\n\treturn a + b\n}", []int{2}},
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
		{"a labeled break of an inner loop leaves the outer loop endless", "for {\n\tW:\n\t\tfor wait() {\n\t\t\tbreak W\n\t\t}\n\t\tif wait() {\n\t\t\tcontinue\n\t\t}\n\t\treturn 1\n\t}", 0},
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

func TestFindMovesASiteWhoseTypeNameIsHidden(t *testing.T) {
	t.Parallel()
	// The constant a - b takes the type of the other operand, which the
	// helper call spells out.
	cases := []struct {
		name     string
		body     string
		fallback bool
	}{
		{"a type named as declared", "for _, v := range xs {\n\t\tn += int(v + (a - b))\n\t}", false},
		{"a variable hides the type", "for _, index := range xs {\n\t\tn += int(index + (a - b))\n\t}", true},
		{"a variable hides a predeclared type", "var y uint8 = 4\n\tuint8 := 0\n\t_ = uint8\n\tn += int(y * (a - b))", true},
		{"an alias named as declared", "var y alias = 1\n\tn += int(y + (a - b))", false},
		{"a generic type with composite arguments", "var y num[map[string][]*index]\n\tn += int(y + (a - b))", false},
		{"a variable hides a type argument", "var y num[map[string][]*index]\n\tindex := 0\n\t_ = index\n\tn += int(y + (a - b))", true},
		{"a variable hides a generic type whose argument is visible", "var y num[int]\n\tnum := 0\n\t_ = num\n\tn += int(y + (a - b))", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package p\ntype index int\ntype alias = index\ntype num[T any] int\nconst a, b = 3, 1\nfunc f(xs []index) (n int) {\n\t" + c.body + "\n\treturn n\n}"
			var got []bool
			for _, s := range find(t, src) {
				if s.Shape == ShapeArithmetic && s.Op == token.SUB {
					got = append(got, s.Fallback)
				}
			}
			if len(got) != 1 || got[0] != c.fallback {
				t.Errorf("the constant site falls back %v, want one that falls back %v\n%s", got, c.fallback, src)
			}
		})
	}
}

// TestFindNamesTheTypeOfANestedConstant: go/types records the type a
// constant expression takes from its context only on its outermost node, so
// b<<32 in case a | b<<32 stays untyped there. rivo/uniseg's state tables
// compiled 358 such mutants one at a time.
func TestFindNamesTheTypeOfANestedConstant(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		// want maps each operator of the generated sites to its type
		// argument, or to "fallback" for one compiled on its own.
		want map[token.Token]string
	}{
		{
			"a shift inside a typed case value takes the type of the switch",
			"package p\nconst a, b = 1, 2\nfunc f(x uint64) bool {\n\tswitch x {\n\tcase a | b<<32:\n\t\treturn true\n\t}\n\treturn false\n}",
			map[token.Token]string{token.OR: "uint64", token.SHL: "uint64"},
		},
		{
			"parentheses and a unary minus pass the type through",
			"package p\nfunc f() int16 { return 3 * -(1 << 4) }",
			map[token.Token]string{token.MUL: "int16", token.SUB: "int16", token.SHL: "int16"},
		},
		{
			"a value the type cannot hold midway keeps the whole expression constant",
			"package p\nfunc f() uint32 { return (1<<31 + 1<<31) >> 1 }",
			map[token.Token]string{token.SHR: "fallback", token.ADD: "fallback", token.SHL: "fallback"},
		},
		{
			"an int must fit in 32 bits, as it does on 32-bit platforms",
			"package p\nfunc f() int { return 1<<40 | 1 }",
			map[token.Token]string{token.OR: "int", token.SHL: "fallback"},
		},
		{
			"a unary plus passes the type through",
			"package p\nfunc f() int16 { return +(1 << 4) }",
			map[token.Token]string{token.SHL: "int16"},
		},
		{
			"a bitwise complement passes the type through",
			"package p\nfunc f() int16 { return ^(1 << 4) }",
			map[token.Token]string{token.SHL: "int16"},
		},
		{
			"a shift count takes no type from the shift",
			"package p\nfunc f() int16 { return 1 << (2 + 1) }",
			map[token.Token]string{token.SHL: "int16", token.ADD: "fallback"},
		},
		{
			"only the operands of the site must fit its type, not theirs on the left",
			"package p\nfunc f() uint8 { return (300 - 100) + 1 }",
			map[token.Token]string{token.ADD: "uint8", token.SUB: "fallback"},
		},
		{
			"only the operands of the site must fit its type, not theirs on the right",
			"package p\nfunc f() uint8 { return 1 + (300 - 100) }",
			map[token.Token]string{token.ADD: "uint8", token.SUB: "fallback"},
		},
		{
			"only the operand of a negation must fit its type, and 200 does not fit an int8",
			"package p\nfunc f() int8 { return -(200 / 2) }",
			map[token.Token]string{token.SUB: "int8", token.QUO: "fallback"},
		},
		{
			"a float context stays constant",
			"package p\nfunc f() float64 { return 1<<10 | 1<<11 }",
			map[token.Token]string{token.OR: "fallback", token.SHL: "fallback"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := map[token.Token]string{}
			for _, s := range find(t, c.src) {
				v := s.TypeArg
				if s.Fallback {
					v = "fallback"
				}
				if prev, seen := got[s.Op]; seen && prev != v {
					t.Errorf("two %s sites differ: %q and %q", s.Op, prev, v)
				}
				got[s.Op] = v
			}
			if !maps.Equal(got, c.want) {
				t.Errorf("got %v, want %v\n%s", got, c.want, c.src)
			}
		})
	}
}

// TestFindLeavesARecoverInTheRightOperandAlone: the right operand of && and
// || moves into a function literal, where recover no longer stops a panic
// because the deferred function does not call it directly.
func TestFindLeavesARecoverInTheRightOperandAlone(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(ok bool) {\n\tdefer func() {\n\t\tif ok && recover() != nil {\n\t\t}\n\t\tif recover() != nil || ok {\n\t\t}\n\t}()\n}\n"
	var got []string
	for _, s := range find(t, src) {
		if s.Shape == ShapeLogical {
			got = append(got, fmt.Sprintf("%d %s", s.Line, s.Op))
		}
	}
	if want := []string{"7 ||"}; !slices.Equal(got, want) {
		t.Errorf("logical sites %v, want %v", got, want)
	}
}

// TestFindOrdersFiles: sites come in the order of the file names, whatever
// the order of the files, and a generated file anywhere in the list is
// skipped without skipping the files after it.
func TestFindOrdersFiles(t *testing.T) {
	t.Parallel()
	sites := findFiles(t, [][2]string{
		{"c.go", "package p\nfunc h(a int) int { return -a }"},
		{"b.go", "// Code generated by hand. DO NOT EDIT.\n\npackage p\nfunc g(a, b int) int { return a + b }"},
		{"a.go", "package p\nfunc f(a, b int) bool { return a < b }"},
	})
	var got []string
	for _, s := range sites {
		for _, m := range s.Mutants {
			got = append(got, fmt.Sprintf("%s %s #%d", s.File, s.Op, m.ID))
		}
	}
	if want := []string{"a.go < #1", "a.go < #2", "c.go - #3"}; !slices.Equal(got, want) {
		t.Errorf("sites %v, want %v", got, want)
	}
}

func TestFindMutantOperators(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{"break becomes continue", "package p\nfunc f(c bool) {\n\tfor c {\n\t\tbreak\n\t}\n}", []string{"break -> continue"}},
		{"continue becomes break", "package p\nfunc f(c bool) {\n\tfor c {\n\t\tcontinue\n\t}\n}", []string{"continue -> break"}},
		{"++ becomes --", "package p\nfunc f(x int) int { x++; return x }", []string{"++ -> --"}},
		{"-- becomes ++", "package p\nfunc f(x int) int { x--; return x }", []string{"-- -> ++"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var got []string
			for _, s := range find(t, c.src) {
				for _, m := range s.Mutants {
					got = append(got, fmt.Sprintf("%s -> %s", m.From, m.To))
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("mutants %v, want %v", got, c.want)
			}
		})
	}
}

func TestFindFlagsAssignments(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		src       string
		concat    bool
		checkEach bool
	}{
		{"a string += is a concatenation", "package p\nfunc f(x, y string) string { x += y; return x }", true, false},
		{"an integer += is not", "package p\nfunc f(x, y int) int { x += y; return x }", false, false},
		{"<<= is type-checked mutant by mutant", "package p\nfunc f(x int, n uint) int { x <<= n; return x }", false, true},
		{">>= is type-checked mutant by mutant", "package p\nfunc f(x int, n uint) int { x >>= n; return x }", false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sites := find(t, c.src)
			if len(sites) != 1 {
				t.Fatalf("got %d sites, want 1", len(sites))
			}
			if s := sites[0]; s.Concat != c.concat || s.CheckEach != c.checkEach {
				t.Errorf("concat=%v checkEach=%v, want %v %v", s.Concat, s.CheckEach, c.concat, c.checkEach)
			}
		})
	}
}

// TestFindKeepsAContinueInAFunctionWithoutResults: an endless loop ends
// only a function with results, so a function without them, even one that
// spells its empty results as (), keeps the continue site.
func TestFindKeepsAContinueInAFunctionWithoutResults(t *testing.T) {
	t.Parallel()
	loop := "for {\n\t\tif c {\n\t\t\tcontinue\n\t\t}\n\t\treturn\n\t}"
	for _, src := range []string{
		"package p\nfunc f(c bool) {\n\t" + loop + "\n}",
		"package p\nfunc f(c bool) () {\n\t" + loop + "\n}",
		"package p\nfunc f(c bool) {\n\tg := func() {\n\t" + loop + "\n\t}\n\tg()\n}",
		"package p\nfunc f(c bool) {\n\tg := func() () {\n\t" + loop + "\n\t}\n\tg()\n}",
	} {
		n := 0
		for _, s := range find(t, src) {
			if s.Op == token.CONTINUE {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%d continue sites, want 1\n%s", n, src)
		}
	}
}

func TestFindMarksPackageInitializers(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		init bool
	}{
		{"a package variable's initializer", "package p\nvar y = 2\nvar x = y + 1", true},
		{"a function literal in a package variable", "package p\nvar g = func(y int) int { return y + 1 }", false},
		{"a function body", "package p\nfunc f(y int) int { return y + 1 }", false},
		{"a constant declaration", "package p\nconst n = 4 * 25", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sites := find(t, c.src)
			if len(sites) != 1 {
				t.Fatalf("got %d sites, want 1", len(sites))
			}
			if sites[0].Init != c.init {
				t.Errorf("init=%v, want %v", sites[0].Init, c.init)
			}
		})
	}
}

func TestCount(t *testing.T) {
	t.Parallel()
	sites := find(t, "package p\nfunc f(a, b int) bool { return a+b < a }")
	if got := Count(sites); got != 3 {
		t.Errorf("Count = %d, want 3", got)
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

// TestAnchorOfSelectCase: the send or receive of a case lies in no
// coverage block, and neither does a statement that is the case itself, so
// a site there anchors at the select, which runs whenever the case is
// tried. A site in the body of the case anchors at its own statement.
func TestAnchorOfSelectCase(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(a, b chan int, v int) int {\n\tfor {\n\t\tselect {\n\t\tcase x := <-a:\n\t\t\treturn x + 1\n\t\tcase b <- v + 2:\n\t\t}\n\t}\n}\n"
	want := map[int]int{6: 5, 7: 7, 8: 5}
	seen := map[int]bool{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveSelectCases) {
		line, ok := want[s.Line]
		if !ok {
			continue
		}
		seen[s.Line] = true
		if s.AnchorLine != line {
			t.Errorf("%s on line %d anchors at line %d, want %d", s.Text, s.Line, s.AnchorLine, line)
		}
	}
	for line := range want {
		if !seen[line] {
			t.Errorf("no site on line %d", line)
		}
	}
}

func TestLoopBody(t *testing.T) {
	t.Parallel()
	// Line 4 holds the condition and the post statement of a for loop, line
	// 5 a site in its body, line 7 a site outside any loop header.
	// The sum on line 4 sits inside the condition rather than being it.
	src := "package p\n\nfunc f(v int) int {\n\tfor i := 0; i < v*2; i++ {\n\t\tv = v + 1\n\t}\n\treturn v - 1\n}\n"
	want := map[string][4]int{"4 <": {4, 27, 6, 2}, "4 *": {4, 27, 6, 2}, "4 ++": {4, 27, 6, 2}, "5 +": {}, "7 -": {}}
	got := map[string][4]int{}
	for _, s := range find(t, src) {
		got[fmt.Sprintf("%d %s", s.Line, s.Op)] = s.Body
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("site %s: body at %v, want %v (all: %v)", k, got[k], w, got)
		}
	}
}

// TestApply finds the sites of real source and applies one mutant of each,
// checking the text and that the mutated operator keeps its operands: a
// bare token swap turned the inner && of a && b && c into a || b && c,
// which Go reads as a || (b && c).
func TestApply(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, expr string
		op         token.Token
		nth        int
		to         token.Token
		want       string
	}{
		{"the inner && of a chain", "a && b && c", token.LAND, 0, token.LOR, "((a )||( b)) && c"},
		{"the outer || of a chain", "a || b || c", token.LOR, 1, token.LAND, "((a || b )&&( c))"},
		{"a product under a sum", "x + y*z > 0", token.MUL, 0, token.QUO, "x + ((y)/(z)) > 0"},
		{"a comparison", "x < y && c", token.LSS, 0, token.LEQ, "((x )<=( y)) && c"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package p\n\nfunc f(a, b, c bool, x, y, z int) bool {\n\treturn " + c.expr + "\n}\n"
			var site *Site
			n := 0
			sites := find(t, src)
			for i := range sites {
				if sites[i].Op == c.op {
					if n == c.nth {
						site = &sites[i]
					}
					n++
				}
			}
			if site == nil {
				t.Fatalf("no site %d of %s in %s", c.nth, c.op, c.expr)
			}
			got := string(Apply([]byte(src), site, Mutant{From: c.op, To: c.to}))
			if want := strings.Replace(src, c.expr, c.want, 1); got != want {
				t.Errorf("Apply = %q, want %q", got, want)
			}
		})
	}
}

func TestApplyKeepsAConstantDeclarationValid(t *testing.T) {
	t.Parallel()
	src := "package p\n\nconst n = 4 * 25\n"
	sites := find(t, src)
	if len(sites) != 1 {
		t.Fatalf("got %d sites, want 1", len(sites))
	}
	got := Apply([]byte(src), &sites[0], Mutant{From: token.MUL, To: token.QUO})
	if want := "package p\n\nconst n = ((4 )/( 25))\n"; string(got) != want {
		t.Errorf("Apply = %q, want %q", got, want)
	}
}

// TestApplyToAShortSource: a mutant of a source shorter than the
// parentheses Apply adds is still written in full.
func TestApplyToAShortSource(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		site Site
		to   token.Token
		want string
	}{
		{"a comparison", "a<b", Site{Shape: ShapeOrdered, Op: token.LSS, Start: 0, End: 3, OpOffset: 1}, token.LEQ, "((a)<=(b))"},
		{"an increment", "x++", Site{Shape: ShapeIncDec, Op: token.INC, Start: 0, End: 3, OpOffset: 1}, token.DEC, "x--"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := string(Apply([]byte(c.src), &c.site, Mutant{From: c.site.Op, To: c.to})); got != c.want {
				t.Errorf("Apply = %q, want %q", got, c.want)
			}
		})
	}
}

func TestBinary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		shape Shape
		want  bool
	}{
		{0, false},
		{ShapeOrdered, true},
		{ShapeEquality, true},
		{ShapeArithmetic, true},
		{ShapeIncDec, false},
		{ShapeNegation, false},
		{ShapeLogical, true},
		{ShapeBranch, false},
		{ShapeAssign, false},
		{ShapeBitwise, true},
	}
	for _, c := range cases {
		if got := binary(c.shape); got != c.want {
			t.Errorf("binary(%d) = %v, want %v", c.shape, got, c.want)
		}
	}
}

// node is a generated expression: a leaf variable or a binary operation.
type node struct {
	op   token.Token
	leaf string
	x, y *node
}

var (
	intLeaves  = []string{"i", "j", "k"}
	boolLeaves = []string{"p", "q", "r"}
	intBinOps  = []token.Token{token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.AND, token.OR, token.XOR, token.SHL, token.SHR}
	boolBinOps = []token.Token{token.LAND, token.LOR}
	cmpBinOps  = []token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ}
)

func intNode(depth int) *rapid.Generator[*node] {
	return rapid.Custom(func(t *rapid.T) *node {
		if depth == 0 || rapid.IntRange(0, 2).Draw(t, "leaf") == 0 {
			return &node{leaf: rapid.SampledFrom(intLeaves).Draw(t, "v")}
		}
		return &node{op: rapid.SampledFrom(intBinOps).Draw(t, "op"), x: intNode(depth-1).Draw(t, "x"), y: intNode(depth-1).Draw(t, "y")}
	})
}

func boolNode(depth int) *rapid.Generator[*node] {
	return rapid.Custom(func(t *rapid.T) *node {
		switch {
		case depth == 0 || rapid.IntRange(0, 3).Draw(t, "kind") == 0:
			return &node{leaf: rapid.SampledFrom(boolLeaves).Draw(t, "v")}
		case rapid.Bool().Draw(t, "compare"):
			return &node{op: rapid.SampledFrom(cmpBinOps).Draw(t, "op"), x: intNode(2).Draw(t, "x"), y: intNode(2).Draw(t, "y")}
		}
		return &node{op: rapid.SampledFrom(boolBinOps).Draw(t, "op"), x: boolNode(depth-1).Draw(t, "x"), y: boolNode(depth-1).Draw(t, "y")}
	})
}

// minimal writes n with only the parentheses Go's precedence needs, as a
// person writes it; binary operators group to the left.
func (n *node) minimal(b *strings.Builder, parent int, right bool) {
	if n.leaf != "" {
		b.WriteString(n.leaf)
		return
	}
	prec := n.op.Precedence()
	paren := prec < parent || (prec == parent && right)
	if paren {
		b.WriteString("(")
	}
	n.x.minimal(b, prec, false)
	b.WriteString(" " + n.op.String() + " ")
	n.y.minimal(b, prec, true)
	if paren {
		b.WriteString(")")
	}
}

// grouping prints an expression fully parenthesized, so two expressions
// that print alike group alike.
func grouping(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.ParenExpr:
		return grouping(e.X)
	case *ast.BinaryExpr:
		return "(" + grouping(e.X) + " " + e.Op.String() + " " + grouping(e.Y) + ")"
	case *ast.Ident:
		return e.Name
	}
	return fmt.Sprintf("%T", e)
}

// returned is the expression the first statement of the first function of
// file returns.
func returned(t *rapid.T, file *ast.File) ast.Expr {
	fn, ok := file.Decls[0].(*ast.FuncDecl)
	if !ok {
		t.Fatal("the first declaration is not a function")
	}
	ret, ok := fn.Body.List[0].(*ast.ReturnStmt)
	if !ok {
		t.Fatal("the first statement is not a return")
	}
	return ret.Results[0]
}

// TestApplyKeepsTheGroupingOfEveryMutant parses each mutant Apply writes
// and checks that it groups as the original with one operator replaced.
func TestApplyKeepsTheGroupingOfEveryMutant(t *testing.T) {
	t.Parallel()
	rapid.Check(t, func(t *rapid.T) {
		root := rapid.OneOf(intNode(3), boolNode(3)).Draw(t, "expr")
		var b strings.Builder
		root.minimal(&b, 0, false)
		src := "package p\n\nfunc f(i, j, k int, p, q, r bool) any {\n\treturn " + b.String() + "\n}\n"
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "p.go", src, 0)
		if err != nil {
			t.Fatal(err)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		pkg, err := (&types.Config{Error: func(error) {}}).Check("p", fset, []*ast.File{file}, info)
		if err != nil {
			t.Skip("the expression does not type-check")
		}
		ret := returned(t, file)
		for _, s := range Find(fset, []*ast.File{file}, info, pkg, Wanted{}) {
			for _, m := range s.Mutants {
				if !binary(s.Shape) {
					continue
				}
				// The expected grouping: the original tree with the operator
				// at s replaced, printed before the tree is restored.
				var target *ast.BinaryExpr
				ast.Inspect(ret, func(n ast.Node) bool {
					if be, ok := n.(*ast.BinaryExpr); ok && fset.Position(be.OpPos).Offset == s.OpOffset {
						target = be
					}
					return true
				})
				if target == nil {
					t.Fatalf("no expression at the site's operator\n%s", src)
				}
				op := target.Op
				target.Op = m.To
				want := grouping(ret)
				target.Op = op
				mutated, err := parser.ParseFile(token.NewFileSet(), "p.go", Apply([]byte(src), &s, m), 0)
				if err != nil {
					t.Fatalf("the mutant %s -> %s does not parse: %v\n%s", s.Op, m.To, err, Apply([]byte(src), &s, m))
				}
				got := grouping(returned(t, mutated))
				if got != want {
					t.Fatalf("the mutant %s -> %s groups as %s, want %s\n%s", s.Op, m.To, got, want, Apply([]byte(src), &s, m))
				}
			}
		}
	})
}

// statementMutants returns the mutants of the Optional kinds Find makes in
// src, as kind, place and change.
func statementMutants(t *testing.T, src string) []string {
	t.Helper()
	return optionalMutants(t, src, RemoveCalls, ZeroReturns)
}

// checkApplied checks that Apply makes of src, for each mutant of kinds
// that Find makes in turn, the sources want lists.
func checkApplied(t *testing.T, src string, want []string, kinds ...Kind) {
	t.Helper()
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, kinds...) {
		for _, m := range s.Mutants {
			if slices.Contains(kinds, m.Kind) {
				got = append(got, string(Apply([]byte(src), &s, m)))
			}
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("Apply:\n got %q\nwant %q", got, want)
	}
}

// optionalMutants lists the mutants of kinds, all Optional, that Find makes
// of src when asked for them.
func optionalMutants(t *testing.T, src string, kinds ...Kind) []string {
	t.Helper()
	var got []string
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, kinds...) {
		for _, m := range s.Mutants {
			if slices.Contains(kinds, m.Kind) {
				from, to := s.Change(m)
				got = append(got, fmt.Sprintf("%s %d:%d %s -> %s", m.Kind, s.Line, s.Column, from, to))
			}
		}
	}
	return got
}

func TestFindStatementMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "a call statement is removed",
			src:  "package p\n\nimport \"io\"\n\nfunc f(c io.Closer) {\n\tc.Close()\n}\n",
			want: []string{"REMOVE_CALLS 6:2 c.Close() -> removed"},
		},
		{
			name: "a call with arguments shows them as dots",
			src:  "package p\n\nimport \"fmt\"\n\nfunc f(x int) {\n\tfmt.Println(x)\n}\n",
			want: []string{"REMOVE_CALLS 6:2 fmt.Println(...) -> removed"},
		},
		{
			name: "panic stays, as the function may need it to end",
			src:  "package p\n\nfunc f() {\n\tpanic(1)\n}\n",
		},
		{
			name: "the post statement of a for and the init of an if stay: no block fits there",
			src:  "package p\n\nfunc f(next func() bool) {\n\tfor ok := true; ok; next() {\n\t\tok = false\n\t}\n\tif next(); true {\n\t}\n}\n",
		},
		{
			name: "a call in a case clause and after a label is removed",
			src:  "package p\n\nfunc f(g func(), n int) {\n\tswitch n {\n\tcase 1:\n\t\tg()\n\t}\nL:\n\tg()\n\tgoto L\n}\n",
			want: []string{"REMOVE_CALLS 6:3 g() -> removed", "REMOVE_CALLS 9:2 g() -> removed"},
		},
		{
			name: "a return gives the zero value of each result",
			src:  "package p\n\nfunc f(x int, s string) (int, string, bool, error) {\n\treturn x, s, true, nil\n}\n",
			want: []string{`ZERO_RETURNS 4:2 return x, s, true, nil -> return 0, "", false, nil`},
		},
		{
			name: "a return of the zero values already makes no mutant",
			src:  "package p\n\ntype pt struct{ x int }\n\nfunc f() (int, string, bool, error, pt, [2]int, float64) {\n\treturn 0, \"\", false, nil, pt{}, [2]int{}, 0.0\n}\n",
		},
		{
			name: "a struct, a named type and a type parameter",
			src:  "package p\n\ntype pt struct{ x int }\n\ntype id int\n\nfunc f() (pt, id) {\n\treturn pt{x: 1}, 2\n}\n\nfunc g[T any](x T) T {\n\treturn x\n}\n",
			want: []string{"ZERO_RETURNS 8:2 return pt{…}, 2 -> return pt{}, 0", "ZERO_RETURNS 12:2 return x -> return *new(T)"},
		},
		{
			name: "a bare return of named results returns zero values",
			src:  "package p\n\nfunc f() (n int) {\n\tn = 3\n\treturn\n}\n",
			want: []string{"ZERO_RETURNS 5:2 return -> return 0"},
		},
		{
			name: "a function literal has its own results",
			src:  "package p\n\nfunc f() func() bool {\n\treturn func() bool {\n\t\treturn true\n\t}\n}\n",
			want: []string{"ZERO_RETURNS 4:2 return (func() bool literal) -> return nil", "ZERO_RETURNS 5:3 return true -> return false"},
		},
		{
			name: "a function without results has nothing to return",
			src:  "package p\n\nfunc f(n int) {\n\tif n > 0 {\n\t\treturn\n\t}\n}\n",
		},
		{
			name: "a result type a local name hides leaves the return alone",
			src:  "package p\n\ntype index int\n\nfunc f() index {\n\tindex := 1\n\t_ = index\n\treturn 2\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := statementMutants(t, c.src); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestFindBlockMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "the body of an if is emptied",
			src:  "package p\n\nfunc f(err error) error {\n\tif err != nil {\n\t\treturn err\n\t}\n\treturn nil\n}\n",
			want: []string{"REMOVE_BLOCKS 5:3 if err != nil { … } -> if err != nil {}"},
		},
		{
			name: "an else and the clauses of a switch are emptied when the function does not need them to end",
			src:  "package p\n\nfunc f(n int, g func()) {\n\tif n > 0 {\n\t\tn--\n\t} else {\n\t\tn++\n\t}\n\tswitch n {\n\tcase 1, 2:\n\t\tn = 3\n\tdefault:\n\t\tn = 4\n\t}\n\t_ = n\n}\n",
			want: []string{"REMOVE_BLOCKS 5:3 if n > 0 { … } -> if n > 0 {}", "REMOVE_BLOCKS 7:3 else { … } -> else {}", "REMOVE_BLOCKS 11:3 case 1, 2: … -> case 1, 2:", "REMOVE_BLOCKS 13:3 default: … -> default:"},
		},
		{
			name: "a block that ends the function stays, as without it the function would not end",
			src:  "package p\n\nfunc f(n int) int {\n\tif n > 0 {\n\t\treturn 1\n\t} else {\n\t\treturn 2\n\t}\n}\n\nfunc g(n int) int {\n\tswitch n {\n\tcase 1:\n\t\treturn 1\n\tdefault:\n\t\tpanic(n)\n\t}\n}\n",
		},
		{
			name: "an empty block and a clause that falls through stay",
			src:  "package p\n\nfunc f(n int) {\n\tif n > 0 {\n\t}\n\tswitch n {\n\tcase 1:\n\t\tn++\n\t\tfallthrough\n\tcase 2:\n\t}\n\t_ = n\n}\n",
		},
		{
			name: "the bodies of loops and the clauses of a select are emptied",
			src:  "package p\n\nfunc f(ch chan int, xs []int, n int) {\n\tfor n > 0 {\n\t\tn--\n\t}\n\tfor i := 0; i < n; i++ {\n\t\tn -= i\n\t}\n\tfor {\n\t\tn++\n\t\tbreak\n\t}\n\tfor i, x := range xs {\n\t\tn += i * x\n\t}\n\tfor range xs {\n\t\tn++\n\t}\n\tselect {\n\tcase v := <-ch:\n\t\tn = v\n\tcase ch <- n:\n\t\tn = 0\n\tdefault:\n\t\tn = 1\n\t}\n\t_ = n\n}\n",
			want: []string{
				"REMOVE_BLOCKS 5:3 for n > 0 { … } -> for n > 0 {}",
				"REMOVE_BLOCKS 8:3 for i := 0; i < n; i++ { … } -> for i := 0; i < n; i++ {}",
				"REMOVE_BLOCKS 11:3 for { … } -> for {}",
				"REMOVE_BLOCKS 15:3 for i, x := range xs { … } -> for i, x := range xs {}",
				"REMOVE_BLOCKS 18:3 for range xs { … } -> for range xs {}",
				"REMOVE_BLOCKS 22:3 case v := <-ch: … -> case v := <-ch:",
				"REMOVE_BLOCKS 24:3 case ch <- n: … -> case ch <- n:",
				"REMOVE_BLOCKS 26:3 default: … -> default:",
			},
		},
		{
			name: "a loop that ends the function is emptied, as it ends it whatever its body holds",
			src:  "package p\n\nfunc f(ch chan int) int {\n\tfor {\n\t\tif v := <-ch; v > 0 {\n\t\t\treturn v\n\t\t}\n\t}\n}\n",
			want: []string{"REMOVE_BLOCKS 5:3 for { … } -> for {}", "REMOVE_BLOCKS 6:4 if v > 0 { … } -> if v > 0 {}"},
		},
		{
			name: "a select that ends the function keeps its clauses",
			src:  "package p\n\nfunc f(a, b chan int) int {\n\tselect {\n\tcase v := <-a:\n\t\treturn v\n\tcase <-b:\n\t\tpanic(0)\n\tdefault:\n\t\treturn 0\n\t}\n}\n",
		},
		{
			name: "an empty clause of a select stays, and one before a statement that ends the function goes",
			src:  "package p\n\nfunc f(a chan int) int {\n\tselect {\n\tcase v := <-a:\n\t\treturn v\n\tcase a <- 1:\n\t}\n\treturn 0\n}\n",
			want: []string{"REMOVE_BLOCKS 6:3 case v := <-a: … -> case v := <-a:"},
		},
		{
			name: "an empty loop body stays",
			src:  "package p\n\nfunc f(xs []int) {\n\tfor range xs {\n\t}\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, RemoveBlocks); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestFindLeavesABlockOfOneCallToRemoveCalls: the two kinds would make the
// same mutant.
func TestFindLeavesABlockOfOneCallToRemoveCalls(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int, g func()) {\n\tif n > 0 {\n\t\tg()\n\t}\n}\n"
	want := []string{"REMOVE_CALLS 5:3 g() -> removed"}
	if got := optionalMutants(t, src, RemoveBlocks, RemoveCalls); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	want = []string{"REMOVE_BLOCKS 5:3 if n > 0 { … } -> if n > 0 {}"}
	if got := optionalMutants(t, src, RemoveBlocks); !slices.Equal(got, want) {
		t.Errorf("without REMOVE_CALLS got %q, want %q", got, want)
	}
}

// TestFindMakesOptionalKindsOnlyWhenAsked: without them a run numbers its
// mutants as before they existed.
func TestFindMakesOptionalKindsOnlyWhenAsked(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(g func(), x int) int {\n\tg()\n\treturn x + 1\n}\n"
	sites := find(t, src)
	if len(sites) != 1 || sites[0].Mutants[0].Kind != ArithmeticBase || sites[0].Mutants[0].ID != 1 {
		t.Errorf("without the optional kinds: %+v", sites)
	}
	with := findFiles(t, [][2]string{{"p.go", src}}, RemoveCalls)
	if len(with) != 2 || with[0].Mutants[0].Kind != RemoveCalls {
		t.Errorf("with REMOVE_CALLS: %+v", with)
	}
}

func TestApplyStatementMutants(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(g func(int), x int) int {\n\tg(x +\n\t\t1)\n\treturn x\n}\n"
	sites := findFiles(t, [][2]string{{"p.go", src}}, Optional...)
	want := map[Kind]string{
		RemoveCalls: "package p\n\nfunc f(g func(int), x int) int {\n\tif (0 != 0) { g(x +\n\t\t1) }\n\treturn x\n}\n",
		ZeroReturns: "package p\n\nfunc f(g func(int), x int) int {\n\tg(x +\n\t\t1)\n\tif (0 == 0) { return [1]int{}[0] }; return x\n}\n",
	}
	for i := range sites {
		m := sites[i].Mutants[0]
		w, ok := want[m.Kind]
		if !ok {
			continue
		}
		if got := string(Apply([]byte(src), &sites[i], m)); got != w {
			t.Errorf("Apply %s = %q, want %q", m.Kind, got, w)
		}
		delete(want, m.Kind)
	}
	if len(want) > 0 {
		t.Errorf("no site for %v", want)
	}
}

// TestApplyNamesNoPredeclaredConstant: where a parameter is called true
// or false, the code Apply adds must not read it: a removed block would
// run when the parameter false holds true, and a forced condition would
// keep its value.
func TestApplyNamesNoPredeclaredConstant(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(true, false bool, g func()) bool {\n\tif true {\n\t\tg()\n\t}\n\treturn false\n}\n"
	count := func(code string) int {
		return strings.Count(code, "true") + strings.Count(code, "false")
	}
	kinds := map[Kind]bool{}
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, Optional...) {
		for _, m := range s.Mutants {
			got := string(Apply([]byte(src), &s, m))
			if count(got) > count(src) {
				t.Errorf("Apply %s = %q, which names true or false", m.Kind, got)
			}
			kinds[m.Kind] = true
		}
	}
	for _, k := range []Kind{RemoveCalls, ZeroReturns, ForceConditions, TrueReturns} {
		if !kinds[k] {
			t.Errorf("no %s mutant", k)
		}
	}
}

func TestApplyBlockMutant(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) int {\n\tif n > 0 {\n\t\tn--\n\t\tn *= 2\n\t}\n\treturn n\n}\n"
	want := "package p\n\nfunc f(n int) int {\n\tif n > 0 {\n\t\tif (0 != 0) { n--\n\t\tn *= 2 }\n\t}\n\treturn n\n}\n"
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveBlocks) {
		if m := s.Mutants[0]; m.Kind == RemoveBlocks {
			if got := string(Apply([]byte(src), &s, m)); got != want {
				t.Errorf("Apply = %q, want %q", got, want)
			}
			return
		}
	}
	t.Error("no REMOVE_BLOCKS site")
}

func TestFindAssignmentMutants(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "an assignment, an operator assignment and an increment are removed",
			src:  "package p\n\nfunc f(n int, p *int, m map[string]int) int {\n\tn = 3\n\tn += 2\n\tn++\n\t*p = n\n\tm[\"a\"] = n\n\tn, *p = *p, n\n\treturn n\n}\n",
			want: []string{
				"REMOVE_ASSIGNMENTS 4:2 n = 3 -> removed",
				"REMOVE_ASSIGNMENTS 5:2 n += 2 -> removed",
				"REMOVE_ASSIGNMENTS 6:2 n++ -> removed",
				"REMOVE_ASSIGNMENTS 7:2 *p = n -> removed",
				"REMOVE_ASSIGNMENTS 8:2 m[\"a\"] = n -> removed",
				"REMOVE_ASSIGNMENTS 9:2 n, *p = *p, n -> removed",
			},
		},
		{
			name: "a declaration, an assignment to blanks only and a statement outside a list stay",
			src:  "package p\n\nfunc f(xs []int, g func() int) {\n\tn := 1\n\t_ = n\n\t_, _ = g(), n\n\tfor i := 0; i < len(xs); i++ {\n\t}\n\tif n = g(); n > 0 {\n\t}\n\tselect {\n\tcase n = <-make(chan int):\n\t}\n}\n",
		},
		{
			name: "a labeled assignment is removed behind its label",
			src:  "package p\n\nfunc f(n int) int {\nL:\n\tn--\n\tif n > 0 {\n\t\tgoto L\n\t}\n\treturn n\n}\n",
			want: []string{"REMOVE_ASSIGNMENTS 5:2 n-- -> removed"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, RemoveAssignments); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestFindLeavesABlockOfOneAssignmentToRemoveAssignments: the two kinds
// would make the same mutant.
func TestFindLeavesABlockOfOneAssignmentToRemoveAssignments(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) int {\n\tif n > 0 {\n\t\tn = 0\n\t}\n\treturn n\n}\n"
	want := []string{"REMOVE_ASSIGNMENTS 5:3 n = 0 -> removed"}
	if got := optionalMutants(t, src, RemoveBlocks, RemoveAssignments); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestFindKeepsBlocksWhoseRemovalChangesTheProgram: a block gomagi wraps
// must behave as before with no mutant active and must still compile.
func TestFindKeepsBlocksWhoseRemovalChangesTheProgram(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want []string
	}{
		{
			name: "a clause whose body redeclares a variable of its header stays, as a block around it would declare a new one",
			src:  "package p\n\nfunc f(ch chan int, x any) (out [2]int) {\n\tselect {\n\tcase v := <-ch:\n\t\tv, p := 2, &v\n\t\tout = [2]int{v, *p}\n\t}\n\tswitch v := x.(type) {\n\tcase int:\n\t\tv, w := 2, v\n\t\tout = [2]int{v, w}\n\tcase string:\n\t\tw := len(v)\n\t\tout[0] = w\n\t}\n\treturn\n}\n",
			want: []string{"REMOVE_BLOCKS 14:3 case string: … -> case string:"},
		},
		{
			name: "a trailing empty statement does not hide the statement that ends the function",
			src:  "package p\n\nfunc f(ch chan int) int {\n\tselect {\n\tcase <-ch:\n\t\treturn 1\n\t\t;\n\t}\n\t;\n}\n",
		},
		{
			name: "a loop body of only a break or a continue stays, as INVERT_LOOPCTRL changes it already or emptying it changes nothing",
			src:  "package p\n\nfunc f(n int) int {\n\tfor ; n < 3; n++ {\n\t\tbreak\n\t}\n\tfor ; n < 6; n++ {\n\t\tcontinue\n\t}\n\treturn n\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := optionalMutants(t, c.src, RemoveBlocks); !slices.Equal(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// TestFindShowsAnAssignmentAsWritten: the report shows the source of the
// statement, spaces inside a literal included.
func TestFindShowsAnAssignmentAsWritten(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f() (s string) {\n\ts = \"a  b\"\n\ts += `c\n  d`\n\treturn\n}\n"
	want := []string{"REMOVE_ASSIGNMENTS 4:2 s = \"a  b\" -> removed", "REMOVE_ASSIGNMENTS 5:2 s += `c d` -> removed"}
	if got := optionalMutants(t, src, RemoveAssignments); !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestFindDoesNotCountALoopBodyForAFunctionLiteralInTheCondition: a
// function literal in the condition of a loop runs when it is called, not
// once per iteration.
func TestFindDoesNotCountALoopBodyForAFunctionLiteralInTheCondition(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(step func(func()) bool) (n int) {\n\tfor step(func() { n = 1 }) {\n\t\tbreak\n\t}\n\treturn\n}\n"
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveAssignments) {
		if s.Mutants[0].Kind == RemoveAssignments && s.Body != [4]int{} {
			t.Errorf("the assignment in the function literal takes the loop body %v", s.Body)
		}
	}
}

// TestFindMakesEveryOptionalKindOnlyInCriticalFiles: a file
// Wanted.Critical accepts gets the CriticalKinds even when Optional leaves
// them out, and every site there is marked Critical; another file of the
// package gets only what Optional asks for.
func TestFindMakesEveryOptionalKindOnlyInCriticalFiles(t *testing.T) {
	t.Parallel()
	const body = "package p\n\nimport \"errors\"\n\nvar n%[1]s int\n\nfunc log%[1]s() {}\n\nfunc %[1]s(ok bool) error {\n\tlog%[1]s()\n\tn%[1]s++\n\tif !ok {\n\t\treturn errors.New(\"no\")\n\t}\n\treturn nil\n}\n"
	cases := []struct {
		name     string
		optional []Kind
		want     map[string][]string
	}{
		{
			"only the critical file gets the optional kinds",
			nil,
			map[string][]string{
				"guard.go": {"INCREMENT_DECREMENT critical", "REMOVE_ASSIGNMENTS critical", "REMOVE_BLOCKS critical", "REMOVE_CALLS critical", "ZERO_RETURNS critical"},
				"other.go": {"INCREMENT_DECREMENT"},
			},
		},
		{
			"an optional kind asked for everywhere is made once in the critical file",
			[]Kind{ZeroReturns},
			map[string][]string{
				"guard.go": {"INCREMENT_DECREMENT critical", "REMOVE_ASSIGNMENTS critical", "REMOVE_BLOCKS critical", "REMOVE_CALLS critical", "ZERO_RETURNS critical"},
				"other.go": {"INCREMENT_DECREMENT", "ZERO_RETURNS"},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sites := findWanted(t, [][2]string{{"guard.go", fmt.Sprintf(body, "Guard")}, {"other.go", fmt.Sprintf(body, "Other")}}, Wanted{
				Optional:      c.optional,
				Critical:      func(file string) bool { return filepath.Base(file) == "guard.go" },
				CriticalKinds: StatementKinds,
			})
			got := map[string][]string{}
			for _, s := range sites {
				for _, m := range s.Mutants {
					label := string(m.Kind)
					if s.Critical {
						label += " critical"
					}
					if !slices.Contains(got[filepath.Base(s.File)], label) {
						got[filepath.Base(s.File)] = append(got[filepath.Base(s.File)], label)
					}
				}
			}
			for f := range got {
				slices.Sort(got[f])
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %v, want %v", got, c.want)
			}
		})
	}
}

// TestFindNumbersAsBeforeWhenTheCriticalKindsAreLeftOut: with every
// optional kind left out, as --exclude-mutators with all four does, a
// critical file gets the same mutants with the same IDs as without
// --critical.
func TestFindNumbersAsBeforeWhenTheCriticalKindsAreLeftOut(t *testing.T) {
	t.Parallel()
	const src = "package p\n\nimport \"errors\"\n\nfunc Check(n int) error {\n\tif n > 0 {\n\t\treturn errors.New(\"no\")\n\t}\n\treturn nil\n}\n\nfunc Next(n int) int { return n + 1 }\n"
	ids := func(want Wanted) []string {
		var out []string
		for _, s := range findWanted(t, [][2]string{{"guard.go", src}}, want) {
			for _, m := range s.Mutants {
				out = append(out, fmt.Sprintf("%d %s %d:%d", m.ID, m.Kind, s.Line, s.Column))
			}
		}
		return out
	}
	without := ids(Wanted{})
	with := ids(Wanted{Critical: func(string) bool { return true }})
	if !slices.Equal(with, without) {
		t.Errorf("with --critical and no optional kind:\n%v\nwithout --critical:\n%v", with, without)
	}
}

// TestFindMakesRemainderOnlyForIntegerTypeParameters: % and the bitwise
// operators apply to a type parameter only when its constraint holds
// integer types only, as samber/lo's math functions show, whose ~int |
// ~float64 made the rewritten files fail to compile.
func TestFindMakesRemainderOnlyForIntegerTypeParameters(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		constraint string
		remainder  bool
	}{
		{name: "integers in a union", constraint: "~int | ~uint8", remainder: true},
		{name: "an interface of integers", constraint: "interface{ ~int | ~int64 }", remainder: true},
		{name: "integers in a named constraint", constraint: "Ints", remainder: true},
		{name: "integers and floats", constraint: "~int | ~float64", remainder: false},
		{name: "a named constraint with floats", constraint: "Numbers", remainder: false},
		{name: "integers intersected with numbers", constraint: "interface{ Numbers; Ints }", remainder: true},
		{name: "any", constraint: "any", remainder: false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package p\n\ntype Ints interface{ ~int | ~int32 }\n\ntype Numbers interface{ ~int | ~float64 }\n\nfunc f[T " + c.constraint + "](a, b T) T {\n\treturn a * b\n}\n"
			if c.constraint == "any" {
				src = "package p\n\nfunc f[T any](a T) T {\n\treturn a\n}\n"
			}
			got := slices.ContainsFunc(optionalMutants(t, src, ReplaceArithmetic), func(m string) bool { return strings.HasSuffix(m, "-> %") })
			if got != c.remainder {
				t.Errorf("a %% mutant: %v, want %v", got, c.remainder)
			}
		})
	}
}

// TestFindSendsReorderedReadsToSeparateBuilds: compiled as written, an
// expression runs its calls before it reads its variables, and a helper
// call around an operand would read first. A site whose operand reads
// what a later call of the expression may write is not switched.
func TestFindSendsReorderedReadsToSeparateBuilds(t *testing.T) {
	t.Parallel()
	const head = "package p\n\nimport \"strings\"\n\ntype T struct{ n int; xs []int }\n\nfunc (t *T) next() int { t.n++; return t.n }\n\nfunc pure(n int) int { return n }\n\nvar g = strings.Count(\"\", \"\")\n\n"
	cases := []struct {
		name string
		body string
		want map[string]bool
	}{
		{"a field read before a method call", "func f(t *T) int { return t.n*2 + t.next() }", map[string]bool{"*": true, "+": true}},
		{"a field read after the call", "func f(t *T) int { return t.next() + t.n*2 }", map[string]bool{"*": false, "+": false}},
		{"a parameter no call can write", "func f(t *T, a int) int { return a*2 + t.next() }", map[string]bool{"*": false, "+": false}},
		{"a local a function literal writes", "func f(a int) int { h := func() int { a++; return a }; return a*2 + h() }", map[string]bool{"*": true, "+": true}},
		{"a local whose address is taken", "func f(a int) int { p := &a; return a*2 + pure(*p) }", map[string]bool{"*": true, "+": true}},
		{"a package variable", "func f(t *T) bool { return g < t.next() }", map[string]bool{"<": true}},
		{"an element of a slice", "func f(t *T) int { return t.xs[0] - t.next() }", map[string]bool{"-": true}},
		{"a call of the standard library with strings", "func f(t *T, s string) bool { return t.n < strings.Count(s, \"a\") }", map[string]bool{"<": false}},
		{"a conversion and a builtin", "func f(t *T) bool { return t.n < int(int8(len(t.xs))) }", map[string]bool{"<": false}},
		{"the call in the other operand of &&", "func f(t *T) bool { return t.n*2 > 4 && t.next() > 0 }", map[string]bool{"*": false, ">": false}},
		{"a call in a later argument", "func f(t *T) int { return pure(t.n + 1) + pure(t.next()) }", map[string]bool{"+": false}},
		{"a later result of the return", "func f(t *T) (int, int) { return t.n + 1, t.next() }", map[string]bool{"+": true}},
		{"a call in the next statement", "func f(t *T) int { a := t.n + 1; return a - t.next() }", map[string]bool{"+": false, "-": false}},
		{"a negated field before a call", "func f(t *T) int { return pure(-t.n) * t.next() }", map[string]bool{"-": false, "*": false}},
		{"a local of the function literal that holds the site", "func f(t *T) func() int { return func() int { a := 1; return a*2 + t.next() } }", map[string]bool{"*": false, "+": false}},
		{"a function of the package with plain arguments", "func bump(n int) int { g += n; return g }\n\nfunc f() int { return g*2 + bump(1) }", map[string]bool{"*": true}},
		{"a dereference under a sign", "func f(t *T, p *int) int { return -*p*2 + t.next() }", map[string]bool{"*": true}},
		{"a field through a pointer that no method is called on", "func f(t, u *T) int { return u.n*2 + t.next() }", map[string]bool{"*": true}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			seen := map[string]bool{}
			for _, s := range find(t, head+c.body+"\n") {
				op := s.Op.String()
				want, ok := c.want[op]
				if !ok || s.Line <= strings.Count(head, "\n") {
					continue
				}
				seen[op] = true
				if s.Fallback != want {
					t.Errorf("%s: the site of %s has Fallback=%v, want %v", c.body, op, s.Fallback, want)
				}
			}
			for op := range c.want {
				if !seen[op] {
					t.Errorf("%s: no site of %s", c.body, op)
				}
			}
		})
	}
}

// TestFindChecksAnAssignmentThatIsTheOnlyUse: total += n is the only use
// of total when the function never reads it, and total = n then leaves it
// unused, which the compiler rejects. The mutants of such a site are type
// checked one by one; a variable read elsewhere needs no check.
func TestFindChecksAnAssignmentThatIsTheOnlyUse(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(xs []int) int {\n\tsum, last := 0, 0\n\tfor _, x := range xs {\n\t\tsum += x\n\t\tlast += 1\n\t}\n\tlast = 3\n\treturn sum\n}\n"
	want := map[int]bool{6: false, 7: true}
	for _, s := range find(t, src) {
		if check, ok := want[s.Line]; ok && s.Shape == ShapeAssign {
			if s.CheckEach != check {
				t.Errorf("the assignment on line %d has CheckEach=%v, want %v", s.Line, s.CheckEach, check)
			}
			delete(want, s.Line)
		}
	}
	if len(want) > 0 {
		t.Errorf("no assignment site on lines %v", want)
	}
}

// TestFindLeavesArithmeticOfATypeParameterThatAllowsStrings: + joins the
// strings a constraint such as ~int | ~string allows, and no other
// operator applies to them, so the + has no mutant that compiles. A
// constraint of numbers keeps its mutants.
func TestFindLeavesArithmeticOfATypeParameterThatAllowsStrings(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src string
		want      int
	}{
		{"integers and strings", "package p\n\nfunc f[T ~int | ~string](a, b T) T { return a + b }\n", 0},
		{"an embedded constraint with strings", "package p\n\ntype ordered interface{ ~int | ~float64 | ~string }\n\nfunc f[T ordered](a, b T) T {\n\ta += b\n\treturn a + b\n}\n", 0},
		{"numbers only", "package p\n\nfunc f[T ~int | ~float64](a, b T) T { return a + b }\n", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			n := 0
			for _, s := range find(t, c.src) {
				for _, m := range s.Mutants {
					if m.Kind == ArithmeticBase || m.Kind == InvertAssignments {
						n++
					}
					if m.Kind == RemoveSelfAssignments && !s.Fallback {
						t.Errorf("x = y of a type parameter that allows strings is switched, which no helper takes")
					}
				}
			}
			if n != c.want {
				t.Errorf("%d arithmetic mutants, want %d", n, c.want)
			}
		})
	}
}

// TestFindSendsAnUnevaluatedOperandToASeparateBuild: len of an array is a
// constant when the array holds no call, and the program then never
// computes the array. A helper call in it would make the program compute
// it, and dereference the nil p; in an array length it would not compile.
func TestFindSendsAnUnevaluatedOperandToASeparateBuild(t *testing.T) {
	t.Parallel()
	src := `package p

import "unsafe"

var x int

func f(p *int) int { return len([1]int{*p + 1}) }

func g(_ [len([1]int{x + 1})]byte) {}

func h(a, b int32) uintptr { return unsafe.Sizeof(a + b) }

func k(s []int, p *int) int { return len(s[*p+1:]) }
`
	wantFallback(t, src, token.ADD, map[int]bool{7: true, 9: true, 11: true, 13: false})
}

// wantFallback checks, for the sites of op in src, one per line of want,
// whether each goes to a build of its own.
func wantFallback(t *testing.T, src string, op token.Token, want map[int]bool) {
	t.Helper()
	for _, s := range find(t, src) {
		if s.Op != op {
			continue
		}
		if s.Fallback != want[s.Line] {
			t.Errorf("the %s on line %d has Fallback=%v, want %v", op, s.Line, s.Fallback, want[s.Line])
		}
		delete(want, s.Line)
	}
	if len(want) > 0 {
		t.Errorf("no %s site on lines %v", op, want)
	}
}

// TestFindCountsTheStatementAGotoComesBackTo: a goto to a label loops
// without a for statement, so the statement after the label counts among
// the loops of the function. The label of a for statement does not: its
// body counts already.
func TestFindCountsTheStatementAGotoComesBackTo(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int) int {\nL:\n\tn--\n\tif n > 0 {\n\t\tgoto L\n\t}\nM:\n\tfor n < 3 {\n\t\tn++\n\t\tcontinue M\n\t}\n\treturn n\n}\n"
	sites := find(t, src)
	if len(sites) == 0 {
		t.Fatal("no sites")
	}
	want := [][4]int{{5, 2, 5, 5}, {10, 12, 13, 2}}
	for _, s := range sites {
		if !slices.Equal(s.Loops, want) {
			t.Errorf("%d:%d: Loops = %v, want %v", s.Line, s.Column, s.Loops, want)
		}
	}
	// A label before the closing brace has no statement, and a coverage
	// profile no block for it: nothing would say how often it ran.
	for _, s := range find(t, "package p\n\nfunc f(n int) {\n\tif n < 0 {\n\t\tgoto done\n\t}\n\tn++\ndone:\n}\n") {
		if len(s.Loops) != 0 {
			t.Errorf("%d:%d: Loops = %v, want none for a label without a statement", s.Line, s.Column, s.Loops)
		}
	}
}

// TestFindKeepsAFileWithACommentThatOnlyLooksLikeALineDirective: //line
// moves positions only at the start of a line.
func TestFindKeepsAFileWithACommentThatOnlyLooksLikeALineDirective(t *testing.T) {
	t.Parallel()
	if sites := find(t, "package p\n\nfunc f(n int) int {\n\t//line virtual.go:100\n\treturn n * 2\n}\n"); len(sites) == 0 {
		t.Error("an indented //line comment kept every mutant of its file away")
	}
	if sites := find(t, "package p\n\nfunc f(n int) int {\n\t/*line virtual.go:100*/ return n * 2\n}\n"); len(sites) != 0 {
		t.Error("a /*line directive inside a line did not skip its file")
	}
	// The compiler takes a //line comment for a directive only when it
	// ends in a line number.
	if sites := find(t, "package p\n\n//line numbers start at one\nfunc f(n int) int {\n\treturn n * 2\n}\n"); len(sites) == 0 {
		t.Error("a comment that starts with //line and names no line kept every mutant of its file away")
	}
	if sites := find(t, "package p\n\n//line virtual.go:100:2\nfunc f(n int) int {\n\treturn n * 2\n}\n"); len(sites) != 0 {
		t.Error("a //line directive with a column did not skip its file")
	}
}

// TestFindRebuildsWhatARangeOverAnArrayNeverRuns: a range with at most one
// variable over an array does not evaluate the array, so *p + 1 in it
// never runs. A helper there is a call, which makes the program evaluate
// it; the site is built alone.
func TestFindRebuildsWhatARangeOverAnArrayNeverRuns(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(p *int) int {\n\tn := 0\n\tfor range [1]int{*p + 1} {\n\t\tn = n + 2\n\t}\n\treturn n\n}\n"
	wantFallback(t, src, token.ADD, map[int]bool{5: true, 6: false})
}

// TestFindRebuildsTheConstantSizeOfAMake: make with a constant size can
// keep its array off the heap, and a helper in the size makes it one the
// compiler does not know. A test that counts allocations would then fail
// with any mutant of the function active.
func TestFindRebuildsTheConstantSizeOfAMake(t *testing.T) {
	t.Parallel()
	src := "package p\n\nconst block int = 4096\n\nfunc f(n int) ([]byte, []byte, int) {\n\ta := make([]byte, block*2)\n\tb := make([]byte, n*2)\n\tc := block * 2\n\td := make([]byte, int(block*2))\n\treturn append(a, d...), b, c\n}\n"
	wantFallback(t, src, token.MUL, map[int]bool{6: true, 7: false, 8: false, 9: true})
}

// TestFindRebuildsConstantArithmeticOfATypeParameter: 3 * 2 that becomes a
// T is worked out exactly before it is one, so 3 / 2 is 1 where T is a
// float. A helper would divide two values of T and give 1.5.
func TestFindRebuildsConstantArithmeticOfATypeParameter(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f[T ~float32 | ~float64](x T) (T, T) {\n\tvar a T = 3 * 2\n\tb := x * 2\n\treturn a, b\n}\n"
	wantFallback(t, src, token.MUL, map[int]bool{4: true, 5: false})
	for _, s := range find(t, src) {
		if s.Line == 4 && !s.CheckEach {
			t.Errorf("the %s on line 4 is not checked alone, so a mutant that does not compile is not found", s.Op)
		}
	}
}

// TestFindRebuildsTheRemovalOfASelectDefault: a select without its default
// waits, and two goroutines that wait in it can meet on a channel. A
// switched binary could only try the select again and again, where they
// never meet.
func TestFindRebuildsTheRemovalOfASelectDefault(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(out, in chan int) {\n\tselect {\n\tcase out <- 1:\n\tcase <-in:\n\tdefault:\n\t\treturn\n\t}\n}\n"
	sites := 0
	for _, s := range findFiles(t, [][2]string{{"p.go", src}}, RemoveSelectCases) {
		if s.Shape == ShapeDefault {
			sites++
			if !s.Fallback {
				t.Error("the removal of a select's default is switched, not built alone")
			}
		}
	}
	if sites != 1 {
		t.Errorf("found %d removals of a default, want 1", sites)
	}
}

// TestFindLeavesWhatItsRewriteWouldBreak: three places where the code
// gomagi writes for a site does not compile, or runs at another time than
// the code it replaces.
func TestFindLeavesWhatItsRewriteWouldBreak(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, src string
		kind      Kind
		line, to  int
	}{
		{"a type argument of an alias that a variable hides", `package p

type item int
type List[T any] = []T

func first(xs List[item]) List[item] {
	for _, item := range xs {
		if item != 0 {
			return xs
		}
	}
	return nil
}
`, ZeroReturns, 9, 9},
		{"a recover that a defer statement calls", `package p

func f() {
	defer recover()
	panic(1)
}
`, IgnoreRecovers, 4, 4},
		{"a case that ends in a labeled fallthrough", `package p

func f(x int) {
	switch x {
	case 0:
		goto next
	next:
		fallthrough
	case 1:
		println(x)
	}
}
`, RemoveBlocks, 5, 8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			for _, s := range findFiles(t, [][2]string{{"p.go", c.src}}, ZeroReturns, IgnoreRecovers, RemoveBlocks) {
				for _, m := range s.Mutants {
					if m.Kind == c.kind && s.Line >= c.line && s.Line <= c.to {
						t.Errorf("found %s at line %d: %s -> %s", m.Kind, s.Line, s.Text, s.Replacement)
					}
				}
			}
		})
	}
}
