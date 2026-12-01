package schemata

import (
	"context"
	"flag"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"pgregory.net/rapid"

	"github.com/nao1215/gomagi/internal/mutant"
)

// Each check of the differential property compiles one program, so the
// default number of checks is small; the nightly job raises it with
// -rapid.checks.
func TestMain(m *testing.M) {
	flag.Parse()
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == "rapid.checks" })
	if !set {
		if err := flag.Set("rapid.checks", "8"); err != nil {
			panic(err)
		}
	}
	os.Exit(m.Run())
}

// exe is the suffix of an executable on this platform.
var exe = map[bool]string{true: ".exe", false: ""}[runtime.GOOS == "windows"]

// expr is a generated Go expression over the int64 variables a0 to a3.
type expr struct {
	op    token.Token // token.ILLEGAL for a variable
	unary bool
	leaf  int
	x, y  *expr
	// at is the byte offset of the operator in the printed program.
	at int
}

var (
	intOps  = []token.Token{token.ADD, token.SUB, token.MUL, token.QUO, token.REM, token.AND, token.OR, token.XOR, token.AND_NOT}
	cmpOps  = []token.Token{token.LSS, token.LEQ, token.GTR, token.GEQ, token.EQL, token.NEQ}
	boolOps = []token.Token{token.LAND, token.LOR}
)

func intExpr(depth int) *rapid.Generator[*expr] {
	return rapid.Custom(func(t *rapid.T) *expr {
		if depth == 0 || rapid.IntRange(0, 3).Draw(t, "kind") == 0 {
			return &expr{leaf: rapid.IntRange(0, 3).Draw(t, "var")}
		}
		if rapid.IntRange(0, 5).Draw(t, "unary") == 0 {
			return &expr{op: token.SUB, unary: true, x: intExpr(depth-1).Draw(t, "x")}
		}
		return &expr{op: rapid.SampledFrom(intOps).Draw(t, "op"), x: intExpr(depth-1).Draw(t, "x"), y: intExpr(depth-1).Draw(t, "y")}
	})
}

func boolExpr(depth int) *rapid.Generator[*expr] {
	return rapid.Custom(func(t *rapid.T) *expr {
		if depth == 0 || rapid.Bool().Draw(t, "compare") {
			return &expr{op: rapid.SampledFrom(cmpOps).Draw(t, "op"), x: intExpr(2).Draw(t, "x"), y: intExpr(2).Draw(t, "y")}
		}
		return &expr{op: rapid.SampledFrom(boolOps).Draw(t, "op"), x: boolExpr(depth-1).Draw(t, "x"), y: boolExpr(depth-1).Draw(t, "y")}
	})
}

// print writes e fully parenthesized and records the offset of each operator.
func (e *expr) print(b *strings.Builder) {
	switch {
	case e.op == token.ILLEGAL:
		fmt.Fprintf(b, "a%d", e.leaf)
	case e.unary:
		b.WriteString("(")
		e.at = b.Len()
		b.WriteString("-")
		e.x.print(b)
		b.WriteString(")")
	default:
		b.WriteString("(")
		e.x.print(b)
		b.WriteString(" ")
		e.at = b.Len()
		b.WriteString(e.op.String())
		b.WriteString(" ")
		e.y.print(b)
		b.WriteString(")")
	}
}

// value is what the program prints for one expression: an int64, a bool,
// or "panic" for a division by zero.
type value string

// eval computes e as Go does, with the operator at offset `at` replaced by
// `to` when at is not -1. It is the independent oracle the rewritten program
// is compared with.
func (e *expr) eval(vars [4]int64, at int, to token.Token) (v value) {
	defer func() {
		if recover() != nil {
			v = "panic"
		}
	}()
	if e.op == token.ILLEGAL {
		return value(strconv.FormatInt(vars[e.leaf], 10))
	}
	return value(e.calc(vars, at, to))
}

func (e *expr) calc(vars [4]int64, at int, to token.Token) string {
	n := func(x *expr) int64 {
		if x.op == token.ILLEGAL {
			return vars[x.leaf]
		}
		i, err := strconv.ParseInt(x.calc(vars, at, to), 10, 64)
		if err != nil {
			panic(err)
		}
		return i
	}
	op := e.op
	if e.at == at {
		op = to
	}
	if e.unary {
		if op == token.ADD {
			return strconv.FormatInt(+n(e.x), 10)
		}
		return strconv.FormatInt(-n(e.x), 10)
	}
	switch {
	case op == token.LAND:
		return strconv.FormatBool(e.x.calc(vars, at, to) == "true" && e.y.calc(vars, at, to) == "true")
	case op == token.LOR:
		return strconv.FormatBool(e.x.calc(vars, at, to) == "true" || e.y.calc(vars, at, to) == "true")
	case arithmetic[op] != nil:
		return strconv.FormatInt(arithmetic[op](n(e.x), n(e.y)), 10)
	case comparison[op] != nil:
		return strconv.FormatBool(comparison[op](n(e.x), n(e.y)))
	}
	panic("unknown operator " + op.String())
}

// arithmetic and comparison are Go's own operators on int64, so they wrap
// and panic exactly as the program does.
var (
	arithmetic = map[token.Token]func(x, y int64) int64{
		token.ADD: func(x, y int64) int64 { return x + y }, token.SUB: func(x, y int64) int64 { return x - y },
		token.MUL: func(x, y int64) int64 { return x * y }, token.QUO: func(x, y int64) int64 { return x / y },
		token.REM: func(x, y int64) int64 { return x % y }, token.AND: func(x, y int64) int64 { return x & y },
		token.OR: func(x, y int64) int64 { return x | y }, token.XOR: func(x, y int64) int64 { return x ^ y },
		token.AND_NOT: func(x, y int64) int64 { return x &^ y },
	}
	comparison = map[token.Token]func(x, y int64) bool{
		token.LSS: func(x, y int64) bool { return x < y }, token.LEQ: func(x, y int64) bool { return x <= y },
		token.GTR: func(x, y int64) bool { return x > y }, token.GEQ: func(x, y int64) bool { return x >= y },
		token.EQL: func(x, y int64) bool { return x == y }, token.NEQ: func(x, y int64) bool { return x != y },
	}
)

func (e *expr) walk(fn func(*expr)) {
	if e == nil || e.op == token.ILLEGAL {
		return
	}
	fn(e)
	e.x.walk(fn)
	e.y.walk(fn)
}

// TestSwitchedMutantsMatchAnIndependentEvaluator compiles one program that
// holds every mutant of generated expressions and checks, for no mutant and
// for each mutant, that the printed values equal what an evaluator written
// here computes for the original or mutated expression.
func TestSwitchedMutantsMatchAnIndependentEvaluator(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program per check")
	}
	rapid.Check(t, func(t *rapid.T) {
		var vars [4]int64
		for i := range vars {
			vars[i] = rapid.OneOf(rapid.Int64Range(-3, 3), rapid.Int64(), rapid.SampledFrom([]int64{-1 << 63, 1<<63 - 1})).Draw(t, "a"+strconv.Itoa(i))
		}
		exprs := rapid.SliceOfN(rapid.OneOf(intExpr(3), boolExpr(2)), 1, 12).Draw(t, "exprs")
		src, byOffset := program(vars, exprs)
		sites := findSites(t, src, byOffset)
		if len(sites) != len(byOffset) {
			t.Fatalf("%d generated operators, %d sites\n%s", len(byOffset), len(sites), src)
		}
		bin := build(t, src, sites)
		check := func(id int, at int, to token.Token) {
			got := strings.Split(strings.TrimSpace(runWith(t, bin, id)), "\n")
			for i, e := range exprs {
				if want := e.eval(vars, at, to); i >= len(got) || value(got[i]) != want {
					t.Fatalf("mutant %d: expression %d printed %q, the evaluator gives %q\n%s", id, i, got, want, src)
				}
			}
		}
		check(0, -1, token.ILLEGAL)
		for _, s := range sites {
			for _, m := range s.Mutants {
				check(m.ID, s.OpOffset, m.To)
			}
		}
	})
}

// TestOneMutantSwitchesOnAtATime: a list of IDs, which an earlier version
// read to run several mutants at once, activates none.
func TestOneMutantSwitchesOnAtATime(t *testing.T) {
	t.Parallel()
	const src = "package main\n\nvar a, b int64 = 5, 3\n\nfunc main() {\n\tprintln(a+b, a-b)\n}\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg)
	if len(sites) != 2 {
		t.Fatalf("found %d sites, want 2", len(sites))
	}
	bin := build(t, src, sites)
	plus, minus := strconv.Itoa(sites[0].Mutants[0].ID), strconv.Itoa(sites[1].Mutants[0].ID)
	cases := []struct {
		active string
		want   string
	}{
		{"", "8 2"},
		{plus, "2 2"},
		{minus, "8 8"},
		{plus + "," + minus, "8 2"},
		{"x", "8 2"},
		{"-" + plus, "8 2"},
	}
	for _, c := range cases {
		if got := strings.TrimSpace(runActive(t, bin, c.active)); got != c.want {
			t.Errorf("with %q active, printed %q, want %q", c.active, got, c.want)
		}
	}
}

// program prints a main package whose expression functions recover a panic
// and print "panic" instead.
func program(vars [4]int64, exprs []*expr) (string, map[int]*expr) {
	var b strings.Builder
	b.WriteString("package main\n\nvar (\n")
	for i, v := range vars {
		fmt.Fprintf(&b, "\ta%d int64 = %d\n", i, v)
	}
	b.WriteString(")\n")
	byOffset := map[int]*expr{}
	for i, e := range exprs {
		fmt.Fprintf(&b, "\nfunc e%d() (v any) {\n\tdefer func() {\n\t\tif recover() != nil {\n\t\t\tv = \"panic\"\n\t\t}\n\t}()\n\treturn ", i)
		e.print(&b)
		b.WriteString("\n}\n")
		e.walk(func(n *expr) { byOffset[n.at] = n })
	}
	b.WriteString("\nfunc main() {\n")
	for i := range exprs {
		fmt.Fprintf(&b, "\tprintln(show(e%d()))\n", i)
	}
	b.WriteString("}\n\nfunc show(v any) string {\n\tswitch v := v.(type) {\n\tcase int64:\n\t\treturn itoa(v)\n\tcase bool:\n\t\tif v {\n\t\t\treturn \"true\"\n\t\t}\n\t\treturn \"false\"\n\t}\n\treturn v.(string)\n}\n")
	b.WriteString("\nfunc itoa(v int64) string {\n\tif v == 0 {\n\t\treturn \"0\"\n\t}\n\tu, neg := uint64(v), v < 0\n\tif neg {\n\t\tu = -u\n\t}\n\tvar d []byte\n\tfor ; u > 0; u /= 10 {\n\t\td = append([]byte{byte('0' + u%10)}, d...)\n\t}\n\tif neg {\n\t\td = append([]byte{'-'}, d...)\n\t}\n\treturn string(d)\n}\n")
	return b.String(), byOffset
}

// findSites returns the sites of the generated operators only, which
// leaves out the variable initializers, the recover check and the helpers.
func findSites(t *rapid.T, src string, generated map[int]*expr) []mutant.Site {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	var sites []mutant.Site
	for _, s := range mutant.Find(fset, []*ast.File{file}, info, pkg) {
		if _, ok := generated[s.OpOffset]; ok {
			sites = append(sites, s)
		}
	}
	return sites
}

// tb is what build needs from a test, plain or property-based.
type tb interface {
	Cleanup(func())
	Error(args ...any)
	Fatal(args ...any)
	Fatalf(format string, args ...any)
}

func build(t tb, src string, sites []mutant.Site) string {
	dir, err := os.MkdirTemp("", "gomagi-schemata-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	rewritten, ok := Rewrite(map[string][]byte{"/p/main.go": []byte(src)}, sites)["/p/main.go"]
	if !ok {
		// No site: Rewrite returns only the files it changed.
		rewritten = []byte(src)
	}
	rewritten, err = WithRuntime(rewritten)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"go.mod": []byte("module example.com/p\n\ngo 1.26\n"), "main.go": rewritten}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "p"+exe)
	cmd := exec.CommandContext(context.Background(), "go", "build", "-buildvcs=false", "-o", bin, ".") // #nosec G204 -- bin is inside this test's temporary directory.
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("the rewritten program does not build: %v\n%s\n%s", err, out, rewritten)
	}
	return bin
}

func runWith(t tb, bin string, id int) string {
	return runActive(t, bin, strconv.Itoa(id))
}

// runActive runs bin with the mutants of the comma-separated active list.
func runActive(t tb, bin, active string) string {
	cmd := exec.CommandContext(context.Background(), bin)
	cmd.Env = append(os.Environ(), EnvActive+"="+active)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mutants %s: %v\n%s", active, err, out)
	}
	return string(out)
}
