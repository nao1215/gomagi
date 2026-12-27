package schemata

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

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

// TestUnrecordedMutantsChangeNothing: a mutant the recorder does not note
// in a run prints, when active, what the program prints with no mutant,
// which is what lets gomagi skip its whole-suite run. The recorder itself
// prints what the original prints.
func TestUnrecordedMutantsChangeNothing(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles two programs per check")
	}
	rapid.Check(t, func(t *rapid.T) {
		var vars [4]int64
		for i := range vars {
			vars[i] = rapid.OneOf(rapid.Int64Range(-2, 2), rapid.Int64(), rapid.SampledFrom([]int64{-1 << 63, 1<<63 - 1})).Draw(t, "a"+strconv.Itoa(i))
		}
		exprs := rapid.SliceOfN(rapid.OneOf(intExpr(3), boolExpr(2)), 1, 12).Draw(t, "exprs")
		src, byOffset := program(vars, exprs)
		sites := findSites(t, src, byOffset)
		bin := build(t, src, sites)
		recorder := buildWith(t, src, sites, func(b []byte) ([]byte, error) { return WithRecorder(b, maxID(sites)) })
		original := runWith(t, bin, 0)
		noted, out := record(t, recorder)
		if out != original {
			t.Fatalf("the recorder printed\n%s\nthe original\n%s\n%s", out, original, src)
		}
		for _, s := range sites {
			for _, m := range s.Mutants {
				if got := runWith(t, bin, m.ID); !noted[m.ID] && got != original {
					t.Fatalf("mutant %d (%s at offset %d) was not noted but printed\n%s\nin place of\n%s\n%s", m.ID, m.To, s.OpOffset, got, original, src)
				}
			}
		}
	})
}

// maxID returns the highest mutant ID of sites.
func maxID(sites []mutant.Site) int {
	n := 0
	for _, s := range sites {
		for _, m := range s.Mutants {
			n = max(n, m.ID)
		}
	}
	return n
}

// record runs a recorder and returns the mutants it noted and what it
// printed.
func record(t tb, bin string) (map[int]bool, string) {
	file := bin + ".record"
	cmd := exec.CommandContext(context.Background(), bin)
	cmd.Env = append(os.Environ(), EnvRecord+"="+file)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("the recorder: %v\n%s", err, out)
	}
	b, err := os.ReadFile(file) // #nosec G304 -- the file is beside the test's own binary.
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	noted := map[int]bool{}
	for line := range strings.Lines(string(b)) {
		id, err := strconv.Atoi(strings.TrimSpace(line))
		if err != nil {
			t.Fatalf("the record holds %q", line)
		}
		noted[id] = true
	}
	return noted, string(out)
}

// TestRecorderNotesWhatAMutantWouldChange shows, for each kind of
// operator, which of its mutants the recorder notes for given values.
func TestRecorderNotesWhatAMutantWouldChange(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	cases := []struct {
		name string
		expr string
		want string // the mutants noted, by the operator they put in its place
	}{
		{"a comparison between different values changes only by its negation", "a < b", ">="},
		{"a comparison between equal values changes by both mutants", "a < a", "<= >="},
		{"a product by one equals the quotient by one", "a * one", ""},
		{"a product by zero would divide by zero", "a * zero", "/"},
		{"a sum with zero equals the difference", "a + zero", ""},
		{"a sum with another value does not", "a + b", "-"},
		{"a shift by zero is no shift either way", "a << zero", ""},
		{"a shift by a float constant shifts by its integer value", "a << 2.0", ">>"},
		{"a shift in place by a float constant removes to its integer value", "func() int { c := one; c <<= 2.0; return c }()", "= >>="},
		{"a negation of zero is zero", "-zero", ""},
		{"a negation of another value is not", "-a", "+"},
		{"a negation of -0.0 differs in its sign bit", "-negZero", "+"},
		{"an equality always flips", "a == b", "!="},
		{"a && evaluates its right side when the mutant does not", "t && f", "||"},
		{"a bitwise and of equal values equals their or", "a & a", ""},
		{"a remainder by zero panics where the product does not", "func() (r int) { defer func() { recover() }(); return a % zero }()", "*"},
		{"an addition of zero in place equals its subtraction, not its removal", "func() int { c := a; c += zero; return c }()", "="},
		{"a division in place by zero panics where the product does not", "func() (c int) { defer func() { recover() }(); c = a; c /= zero; return c }()", "*= ="},
		{"a product in place by zero equals its removal, though its division would panic", "func() int { c := a; c *= zero; return c }()", "/="},
		{"an increment always differs from a decrement", "func() int { c := a; c++; return c }()", "--"},
		{"a shift in place by zero changes nothing but its removal", "func() int { c := a; c <<= zero; return c }()", "="},
		{"a shift in place by a negative count panics where its removal does not", "func() (c int) { defer func() { recover() }(); c = a; c <<= zero - one; return c }()", "+ ="},
		{"appending the empty string in place equals its removal only for an empty string", `func() string { s := "x"; s += ""; return s }()`, "="},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package main\n\nvar (\n\ta, b, one, zero = 3, 5, 1, 0\n\tnegZero = -0.0 * float64(one)\n\tt, f = a > 0, a < 0\n)\n\nfunc main() {\n\tprintln(" + c.expr + ")\n}\n"
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "/p/main.go", src, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
			pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}
			var sites []mutant.Site
			main := strings.Index(src, "println(")
			for _, s := range mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{}) {
				if s.Start > main {
					sites = append(sites, s)
				}
			}
			bin := buildWith(t, src, sites, func(b []byte) ([]byte, error) { return WithRecorder(b, maxID(sites)) })
			noted, _ := record(t, bin)
			var got []string
			for _, s := range sites {
				for _, m := range s.Mutants {
					if noted[m.ID] {
						got = append(got, m.To.String())
					}
				}
			}
			slices.Sort(got)
			if strings.Join(got, " ") != c.want {
				t.Errorf("%s noted %q, want %q", c.expr, strings.Join(got, " "), c.want)
			}
		})
	}
}

// TestRecorderNotesWhatRunsBeforeItsStateStarts: a package variable whose
// value comes through an interface method reaches a helper before the
// recorder's own variables, as Go orders the initialization of a package
// by the references it sees and a call through an interface names no
// method. The recorder still notes the mutant there.
func TestRecorderNotesWhatRunsBeforeItsStateStarts(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	const src = "package main\n\ntype I interface{ Value(int) int }\n\ntype T struct{}\n\nfunc (T) Value(n int) int { return n + n }\n\nvar initial = I(T{}).Value(2)\n\nfunc main() {\n\tprintln(initial)\n}\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	bin := buildWith(t, src, sites, func(b []byte) ([]byte, error) { return WithRecorder(b, maxID(sites)) })
	noted, out := record(t, bin)
	for _, s := range sites {
		for _, m := range s.Mutants {
			if m.To == token.SUB && !noted[m.ID] {
				t.Errorf("the recorder did not note + turned to -; it printed %q", out)
			}
		}
	}
}

// TestRecorderKeepsItsRecordWhenATestChangesTheEnvironment: a program that
// clears the environment before an operator runs, as a TestMain may, still
// has its notes go to the record gomagi named.
func TestRecorderKeepsItsRecordWhenATestChangesTheEnvironment(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	const src = "package main\n\nimport \"os\"\n\nvar a, b = 1, 2\n\nfunc main() {\n\tos.Clearenv()\n\tprintln(a + b)\n}\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.Default()}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	bin := buildWith(t, src, sites, func(b []byte) ([]byte, error) { return WithRecorder(b, maxID(sites)) })
	noted, out := record(t, bin)
	if len(noted) == 0 {
		t.Errorf("the recorder noted nothing; it printed %q", out)
	}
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
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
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
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	var sites []mutant.Site
	for _, s := range mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{}) {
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
	return buildWith(t, src, sites, WithRuntime)
}

// buildWith builds src rewritten for sites with the helpers splice adds.
func buildWith(t tb, src string, sites []mutant.Site, splice func([]byte) ([]byte, error)) string {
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
	rewritten, err = splice(rewritten)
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

// TestNestedConstantsKeepTheirValues: a constant inside a larger constant
// expression becomes a helper call in the type the expression takes from its
// context. With no mutant active the program prints what the original
// prints, and each mutant prints what the program compiled with only that
// mutant prints, where that compiles.
func TestNestedConstantsKeepTheirValues(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program per mutant")
	}
	src := `package main

const a, b = 1, 2

func main() {
	var x uint64 = 1<<32 | 1
	switch x {
	case a | b<<31:
		println("case")
	default:
		println("default")
	}
	var y int16 = 3 * -(1 << 4)
	println(y)
	var z uint32 = (1<<31 + 1<<31) >> 1
	println(z)
	var w uint8 = 0xf0 &^ (1<<4 | 1<<5)
	println(w)
	v := y << 2.0
	v >>= 'a' - 96.0
	println(v, v>>(1<<63), int16(3<<(1+0i)))
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	switched := 0
	for _, s := range sites {
		if !s.Fallback {
			switched++
		}
	}
	// The shifts and ors inside the case value and y, and the outer
	// operators, and the shifts of v and 3, whose counts are no plain
	// integers; z's inner sum would wrap in uint32, so it stays constant.
	if switched < 12 {
		t.Fatalf("%d of %d sites switched, want at least 12", switched, len(sites))
	}
	bin := build(t, src, sites)
	if got, want := runWith(t, bin, 0), runWith(t, build(t, src, nil), 0); got != want {
		t.Fatalf("with no mutant active the rewritten program printed\n%s\nthe original\n%s", got, want)
	}
	for i := range sites {
		s := &sites[i]
		if s.Fallback {
			continue
		}
		for _, m := range s.Mutants {
			one, ok := buildPlain(t, string(mutant.Apply([]byte(src), s, m)))
			if !ok {
				continue
			}
			if got, want := runWith(t, bin, m.ID), runWith(t, one, 0); got != want {
				t.Errorf("mutant %d (%s at %d) printed\n%s\ncompiled alone\n%s", m.ID, m.To, s.OpOffset, got, want)
			}
		}
	}
}

// buildPlain compiles src as it is and reports false when it does not
// compile.
func buildPlain(t *testing.T, src string) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	for name, b := range map[string]string{"go.mod": "module example.com/p\n\ngo 1.26\n", "main.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "p"+exe)
	cmd := exec.CommandContext(context.Background(), "go", "build", "-buildvcs=false", "-o", bin, ".") // #nosec G204 -- bin is inside this test's temporary directory.
	cmd.Dir = dir
	return bin, cmd.Run() == nil
}

// TestEveryHelperInlines: an operator becomes a helper call, and the
// compiler inlines a function only below a cost budget. A helper over the
// budget is a function call per operator, which made the suite of
// buger/jsonparser, whose byte scans run billions of comparisons, take 157
// seconds in place of 7 with no mutant active.
func TestEveryHelperInlines(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	src := `package main

func main() {
	a, b, u, x, s := 7, 3, uint(2), len("x") > 0, "s"
	f := 1.5
	_ = a+b + a-b + a*b + a/b + a%b + a&b + a|b + a^b + a&^b + a<<u + a>>u + -a
	_ = f*f - f/f
	_ = a < b || a <= b && a > b || a >= b || a == b || a != b
	_ = x && x || x
	a += b; a -= b; a *= b; a /= b; a %= b; a &= b; a |= b; a ^= b; a &^= b; a <<= u; a >>= u
	s += "!"
	a++
	b--
	for i := 0; i < 3; i++ {
		if i > 1 {
			break
		}
	}
	println(a, b, s, x)
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	rewritten, err := WithRuntime(Rewrite(map[string][]byte{"/p/main.go": []byte(src)}, mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{}))["/p/main.go"])
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, b := range map[string][]byte{"go.mod": []byte("module example.com/p\n\ngo 1.26\n"), "main.go": rewritten} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(context.Background(), "go", "build", "-buildvcs=false", "-gcflags=-m=2", "-o", filepath.Join(dir, "p"+exe), ".") // #nosec G204 -- the output is inside this test's temporary directory.
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	used := 0
	for line := range strings.Lines(string(out)) {
		// The functions that start the guards and stop the process run once
		// per process, not per operator.
		if strings.Contains(line, "cannot inline _gomagi") && !slices.ContainsFunc([]string{"_gomagiEnv:", "_gomagiNoLimit:", "_gomagiStop:", "_gomagiHeld:", "_gomagiEndless.Error:", "_gomagiNoteStart:", "_gomagiPass:", "_gomagiPassedEnv:", "_gomagiArm:", "_gomagiAfterGC:"}, func(f string) bool { return strings.Contains(line, f) }) {
			t.Errorf("%s", strings.TrimSpace(line))
		}
		if strings.Contains(line, "can inline _gomagi") {
			used++
		}
	}
	if used == 0 {
		t.Fatalf("the compiler reported no helper:\n%s", out)
	}
}

// TestGuardsLeaveTheProcessAsItWas: the guards that stop an endless or a
// memory-hungry mutant must not change how the process otherwise ends. A
// timer that checked them every few milliseconds kept Go from reporting a
// deadlock, so a mutant of nao1215/imaging that blocks on a full channel
// waited for the clock instead of failing at once.
func TestGuardsLeaveTheProcessAsItWas(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	cases := []struct {
		name string
		body string
		env  []string
		exit int
		out  string
	}{
		{
			name: "a deadlock is reported by Go",
			body: "\tn := 0\n\tfor i := 0; i < 3; i++ {\n\t\tn += i\n\t}\n\tc := make(chan int)\n\tc <- n\n",
			exit: 2, out: "all goroutines are asleep",
		},
		{
			name: "an endless loop stops at the run count",
			body: "\tn := 0\n\tfor i := 0; i < 3; i++ {\n\t\tn += i\n\t}\n\tprintln(n)\n",
			env:  []string{EnvActive + "=inc"},
			exit: ExitEndless, out: "stopping it as an endless loop",
		},
		{
			name: "an endless loop stops at the run count though a deferred recover repanics",
			body: "\tdefer func() {\n\t\tif r := recover(); r != nil {\n\t\t\tpanic(r)\n\t\t}\n\t}()\n\tn := 0\n\tfor i := 0; i < 3; i++ {\n\t\tn += i\n\t}\n\tprintln(n)\n",
			env:  []string{EnvActive + "=inc"},
			exit: ExitEndless, out: "stopping it as an endless loop",
		},
		{
			name: "a growing heap stops at the memory limit",
			body: "\tvar keep [][]byte\n\tfor i := 0; i < 1<<20; i++ {\n\t\tkeep = append(keep, make([]byte, 1<<20))\n\t\t_ = i * 2\n\t}\n\tprintln(len(keep))\n",
			env:  []string{EnvActive + "=99", EnvHitLimit + "=0", EnvMemoryLimit + "=" + strconv.Itoa(256<<20)},
			exit: ExitMemory, out: "bytes; stopping it",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			src := "package main\n\nfunc main() {\n" + c.body + "}\n"
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
			pkg, err := (&types.Config{}).Check("main", fset, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}
			sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
			env := slices.Clone(c.env)
			for i, kv := range env {
				if kv != EnvActive+"=inc" {
					continue
				}
				// i++ turned into i-- never reaches 3.
				for _, s := range sites {
					if s.Op == token.INC {
						env[i] = EnvActive + "=" + strconv.Itoa(s.Mutants[0].ID)
					}
				}
			}
			bin := build(t, src, sites)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, bin) // #nosec G204 -- bin is inside this test's temporary directory.
			cmd.Env = append(os.Environ(), append([]string{EnvActive + "=1", EnvHitLimit + "=1000", EnvMemoryLimit + "=" + strconv.Itoa(1<<30)}, env...)...)
			out, err := cmd.CombinedOutput()
			if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
				t.Fatal(err)
			}
			if ctx.Err() != nil {
				t.Fatalf("the program did not end within 20 s:\n%s", out)
			}
			if got := cmd.ProcessState.ExitCode(); got != c.exit || !strings.Contains(string(out), c.out) {
				t.Errorf("exit %d with\n%s\nwant exit %d with %q", got, out, c.exit, c.out)
			}
		})
	}
}

// TestMutantRunsDuringPackageInitialization: a package variable whose
// initializer calls a mutated function through an interface sees the
// mutant. Go orders the initialization by the references it can see, and a
// call through an interface shows none, so the variable was initialized in
// declaration order, before the switch the helpers read, and saw no mutant.
func TestMutantRunsDuringPackageInitialization(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	src := `package main

import "os"

type adder interface{ add(a, b int) int }

type plain struct{}

func (plain) add(a, b int) int { return a + b }

var (
	via adder = plain{}
	sum       = via.add(2, 3)
)

func main() {
	if sum != 5 {
		os.Exit(3)
	}
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.ForCompiler(fset, "source", nil)}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	id := 0
	for _, s := range sites {
		if s.Op == token.ADD {
			id = s.Mutants[0].ID
		}
	}
	if id == 0 {
		t.Fatal("no mutant of a + b")
	}
	bin := build(t, src, sites)
	cmd := exec.CommandContext(context.Background(), bin) // #nosec G204 -- bin is inside this test's temporary directory.
	cmd.Env = append(os.Environ(), EnvActive+"="+strconv.Itoa(id))
	err = cmd.Run()
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited {
		t.Fatal(err)
	}
	if got := cmd.ProcessState.ExitCode(); got != 3 {
		t.Errorf("exit %d with mutant %d of a + b active, want 3: the initializer of sum did not see the mutant", got, id)
	}
}

// TestHelpersKeepTheOrderOfInitialization: with no mutant active, the
// package's variables initialize in the order the original gives them. Go
// initializes a variable once the variables it reaches are, and the helpers
// reach the package variables of gomagi: declared after B, they made A wait
// for B.
func TestHelpersKeepTheOrderOfInitialization(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles programs")
	}
	src := `package main

import "os"

var order []int

var A = first(1)

var B = mark(2)

func mark(x int) int {
	order = append(order, x)
	return x
}

func first(x int) int {
	mark(x)
	return x + 1
}

func main() {
	if len(order) != 2 || order[0] != 1 || order[1] != 2 {
		println("order", order[0], order[1])
		os.Exit(3)
	}
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.ForCompiler(fset, "source", nil)}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	ids := 0
	for _, s := range sites {
		for _, m := range s.Mutants {
			ids = max(ids, m.ID)
		}
	}
	record := filepath.Join(t.TempDir(), "record")
	for name, splice := range map[string]func([]byte) ([]byte, error){
		"runtime":  WithRuntime,
		"recorder": func(src []byte) ([]byte, error) { return WithRecorder(src, ids) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			bin := buildWith(t, src, sites, splice)
			cmd := exec.CommandContext(context.Background(), bin) // #nosec G204 -- bin is inside this test's temporary directory.
			cmd.Env = append(os.Environ(), EnvRecord+"="+record+"-"+name)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("%v: A and B initialized out of order with the %s:\n%s", err, name, out)
			}
		})
	}
}

// TestSwitchedCopyKeepsPositions: a stack trace names the line the original
// source has, whether the original body or the switched copy ran, and so
// does every function after the copy.
func TestSwitchedCopyKeepsPositions(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("compiles a program")
	}
	src := `package main

import "os"

func f(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s += i
	}
	if len(os.Args) > 1 {
		panic("in f")
	}
	return s
}

func g() {
	panic("in g")
}

func main() {
	if f(3) == 3 {
		g()
	}
}
`
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/main.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.ForCompiler(fset, "source", nil)}).Check("main", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	bin := build(t, src, sites)
	inc := 0
	for _, s := range sites {
		if s.Op == token.ADD_ASSIGN {
			inc = s.Mutants[len(s.Mutants)-1].ID // the removal: s = i, so f(3) is 2
		}
	}
	cases := []struct {
		name   string
		active int
		args   []string
		want   string
	}{
		{"g after the copy, no mutant", 0, nil, "main.go:17"},
		{"f's original body", 0, []string{"x"}, "main.go:11"},
		{"f's switched copy", inc, []string{"x"}, "main.go:11"},
	}
	for _, c := range cases {
		cmd := exec.CommandContext(context.Background(), bin, c.args...) // #nosec G204 -- bin is inside this test's temporary directory.
		cmd.Env = append(os.Environ(), EnvActive+"="+strconv.Itoa(c.active))
		out, err := cmd.CombinedOutput()
		if _, exited := errors.AsType[*exec.ExitError](err); !exited {
			t.Fatalf("%s: %v\n%s", c.name, err, out)
		}
		if !strings.Contains(string(out), c.want+"\n") && !strings.Contains(string(out), c.want+" ") {
			t.Errorf("%s: the trace does not name %s:\n%s", c.name, c.want, out)
		}
	}
}

// TestServedRunsSwitchTheMutantPerRequest builds a test binary with the
// serving TestMain and sends it requests on descriptor 3: each run takes
// the active mutant and the environment of its request, counts the hits of
// that mutant alone, and a failing run does not stop the next.
func TestServedRunsSwitchTheMutantPerRequest(t *testing.T) {
	t.Parallel()
	t.Run("with the serving TestMain", func(t *testing.T) {
		t.Parallel()
		checkServed(t, "", false)
	})
	// The package's own TestMain serves once ServeMain rewrote it, and
	// what it does after m.Run() runs once the requests end.
	t.Run("with a TestMain of the package's own", func(t *testing.T) {
		t.Parallel()
		checkServed(t, "package p\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tcode := m.Run()\n\tfmt.Println(\"teardown\")\n\tos.Exit(code)\n}\n", true)
	})
	// A function that takes m, as goleak.VerifyTestMain does, serves
	// through the value it gets instead, and the process ends with the
	// requests, before what the function does after m.Run().
	t.Run("with a TestMain that hands m on", func(t *testing.T) {
		t.Parallel()
		checkServed(t, "package p\n\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"testing\"\n)\n\ntype runner interface{ Run() int }\n\nfunc verify(m runner) {\n\tcode := m.Run()\n\tfmt.Println(\"teardown\")\n\tos.Exit(code)\n}\n\nfunc TestMain(m *testing.M) {\n\tverify(m)\n}\n", false)
	})
}

// checkServed builds a test binary with the serving test file, and main as
// the package's TestMain unless it is empty, and checks the runs it serves
// and whether the TestMain went on after m.Run() once they ended.
func checkServed(t *testing.T, main string, teardown bool) {
	t.Helper()
	if testing.Short() {
		t.Skip("compiles a test binary")
	}
	if runtime.GOOS == "windows" {
		t.Skip("a process started on Windows cannot inherit descriptor 3")
	}
	const src = "package p\n\nfunc Double(x int) int {\n\treturn x + x\n}\n"
	const test = "package p\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestDouble(t *testing.T) {\n\tif Double(2) != 4 {\n\t\tt.Fatal(\"Double(2) != 4\")\n\t}\n}\n\nfunc TestEnv(t *testing.T) {\n\tif os.Getenv(\"X\") != \"1\" {\n\t\tt.Fatal(\"X is not 1\")\n\t}\n}\n"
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
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	if len(sites) != 1 {
		t.Fatalf("found %d sites, want 1", len(sites))
	}
	rewritten, err := WithRuntime(Rewrite(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"])
	if err != nil {
		t.Fatal(err)
	}
	serve, err := ServeFile([]byte(src), main != "")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{"go.mod": []byte("module example.com/p\n\ngo 1.26\n"), "p.go": rewritten, "p_test.go": []byte(test), "serve_test.go": serve}
	if main != "" {
		served, ok, err := ServeMain([]byte(main))
		if err != nil || !ok {
			t.Fatalf("ServeMain = %v, %v", ok, err)
		}
		files["main_test.go"] = served
	}
	dir := t.TempDir()
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "p.test")
	build := exec.CommandContext(context.Background(), "go", "test", "-c", "-o", bin, ".") // #nosec G204 -- bin is inside this test's temporary directory.
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the served test binary does not build: %v\n%s", err, out)
	}
	reqR, reqW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(context.Background(), bin, "-test.count=1") // #nosec G204 -- bin is inside this test's temporary directory.
	cmd.Env = append(os.Environ(), EnvServe+"=tok")
	cmd.ExtraFiles = []*os.File{reqR}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := reqR.Close(); err != nil {
		t.Fatal(err)
	}
	lines := bufio.NewScanner(out)
	id := strconv.Itoa(sites[0].Mutants[0].ID)
	cases := []struct {
		req  string
		want string // the exit code and the hits the run ends with
	}{
		{`{"Test":"TestDouble"}`, "0 0"},
		{`{"Test":"TestDouble","Set":["` + EnvActive + `=` + id + `"]}`, "1 1"},
		{`{"Test":"TestDouble","Set":["` + EnvActive + `=0"]}`, "0 0"},
		{`{"Test":"TestEnv"}`, "1 0"},
		{`{"Test":"TestEnv","Set":["X=1"]}`, "0 0"},
		{`{"Test":"TestEnv","Unset":["X"]}`, "1 0"},
	}
	for _, c := range cases {
		if _, err := reqW.WriteString(c.req + "\n"); err != nil {
			t.Fatal(err)
		}
		got := ""
		for lines.Scan() {
			if rest, ok := strings.CutPrefix(lines.Text(), "tok "); ok {
				got = rest
				break
			}
		}
		if got != c.want {
			t.Errorf("%s ended with %q, want %q", c.req, got, c.want)
		}
	}
	if err := reqW.Close(); err != nil {
		t.Fatal(err)
	}
	var rest []string
	for lines.Scan() {
		rest = append(rest, lines.Text())
	}
	if slices.Contains(rest, "teardown") != teardown {
		t.Errorf("after the requests the binary printed %q, want the teardown: %v", rest, teardown)
	}
	if err := cmd.Wait(); err != nil {
		t.Errorf("the binary did not end when the requests ended: %v", err)
	}
}
