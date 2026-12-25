package schemata

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/mutant"
)

// rewrite type-checks src as package p, finds its sites, with the optional
// kinds asked for, and rewrites it.
func rewrite(t *testing.T, src string, optional ...mutant.Kind) string {
	t.Helper()
	out := inPlace(map[string][]byte{"/p/p.go": []byte(src)}, sitesOf(t, src, optional...))
	return string(out["/p/p.go"])
}

// sitesOf returns the sites Find makes of src, the file /p/p.go of package
// p, with the optional kinds.
func sitesOf(t *testing.T, src string, optional ...mutant.Kind) []mutant.Site {
	t.Helper()
	return newSourceChecker().sites(t, src, optional...)
}

// checkWithRuntime adds the helpers to the rewritten source got of package
// p and type-checks it as the package's only file.
func checkWithRuntime(t testing.TB, got string) error {
	t.Helper()
	return newSourceChecker().withRuntime(got)
}

// sourceChecker type-checks files of package p with one importer, which
// keeps the standard packages it read from source for the next check: a
// test that checks many rewrites, under the race detector, otherwise reads
// them again for each.
type sourceChecker struct {
	fset *token.FileSet
	imp  types.Importer
}

func newSourceChecker() *sourceChecker {
	fset := token.NewFileSet()
	return &sourceChecker{fset: fset, imp: importer.ForCompiler(fset, "source", nil)}
}

// sites returns the sites Find makes of src, as sitesOf does.
func (c *sourceChecker) sites(t *testing.T, src string, optional ...mutant.Kind) []mutant.Site {
	t.Helper()
	file, err := parser.ParseFile(c.fset, "/p/p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: c.imp}).Check("p", c.fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	return mutant.Find(c.fset, []*ast.File{file}, info, pkg, mutant.Wanted{Optional: optional})
}

// withRuntime type-checks got with the helpers, as checkWithRuntime does.
func (c *sourceChecker) withRuntime(got string) error {
	withHelpers, err := WithRuntime([]byte(got))
	if err != nil {
		return err
	}
	file, err := parser.ParseFile(c.fset, "/p/p.go", withHelpers, 0)
	if err != nil {
		return err
	}
	_, err = (&types.Config{Importer: c.imp}).Check("p", c.fset, []*ast.File{file}, nil)
	return err
}

func TestRewrite(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "an ordered comparison becomes a helper call holding both mutant IDs",
			src:  "package p\n\nfunc f(a, b int) bool { return a < b }\n",
			want: "package p\n\nfunc f(a, b int) bool { return _gomagiLss(1, 2, a , b) }\n",
		},
		{
			name: "equality is flipped without naming a type",
			src:  "package p\n\nfunc f(err error) bool { return err == nil }\n",
			want: "package p\n\nfunc f(err error) bool { return ((err == nil) != _gomagiOn(1)) }\n",
		},
		{
			name: "nested sites nest their calls and keep each operand once",
			src:  "package p\n\nfunc f(a, b, c int) bool { return a+b < c }\n",
			want: "package p\n\nfunc f(a, b, c int) bool { return _gomagiLss(2, 3, _gomagiAdd(1, a,b) , c) }\n",
		},
		{
			name: "increment takes the address so it stays a simple statement",
			src:  "package p\n\nfunc f(n int) int {\n\tfor i := 0; i < 3; i++ {\n\t\tn++\n\t}\n\treturn n\n}\n",
			want: "package p\n\nfunc f(n int) int {\n\tfor i := 0; _gomagiLss(1, 2, i , 3); _gomagiInc(3, &(i)) {\n\t\t_gomagiInc(4, &(n))\n\t}\n\treturn n\n}\n",
		},
		{
			name: "a unary minus opens its call where the operator was",
			src:  "package p\n\nfunc f(a, b int) int { return -a + b }\n",
			want: "package p\n\nfunc f(a, b int) int { return _gomagiAdd(2, _gomagiNeg(1, a) , b) }\n",
		},
		{
			name: "a constant outside a declaration names its final type",
			src:  "package p\n\nfunc f() int64 { return -1 }\n",
			want: "package p\n\nfunc f() int64 { return _gomagiNeg[int64](1, 1) }\n",
		},
		{
			name: "&& keeps short-circuit evaluation by passing its right side as a function",
			src:  "package p\n\nfunc f(a, b bool) bool { return a && b }\n",
			want: "package p\n\nfunc f(a, b bool) bool { return _gomagiLand(1, a , func() _gomagiBool { return ( b) }) }\n",
		},
		{
			name: "a right side on the next line stays the value of the return",
			src:  "package p\n\nfunc f(a, b bool) bool {\n\treturn a &&\n\t\t!b\n}\n",
			want: "package p\n\nfunc f(a, b bool) bool {\n\treturn _gomagiLand(1, a , func() _gomagiBool { return (\n\t\t!b) })\n}\n",
		},
		{
			name: "break switches to continue inside an if statement",
			src:  "package p\n\nfunc f() {\n\tfor {\n\t\tbreak\n\t}\n}\n",
			want: "package p\n\nfunc f() {\n\tfor {\n\t\tif _gomagiOn(1) { continue } else { break }\n\t}\n}\n",
		},
		{
			name: "an assignment with an operator passes the inverted and the removal mutant",
			src:  "package p\n\nfunc f(x, y int) int {\n\tx += y\n\treturn x\n}\n",
			want: "package p\n\nfunc f(x, y int) int {\n\t_gomagiAddAssign(1, 2, &(x ), y)\n\treturn x\n}\n",
		},
		{
			name: "string += has only the removal mutant",
			src:  "package p\n\nfunc f(x, y string) string {\n\tx += y\n\treturn x\n}\n",
			want: "package p\n\nfunc f(x, y string) string {\n\t_gomagiStrAddAssign(1, &(x ), y)\n\treturn x\n}\n",
		},
		{
			name: "a call after return without a space stays apart from the keyword",
			src:  "package p\n\nfunc f(a, b int) bool { return+a<b }\n",
			want: "package p\n\nfunc f(a, b int) bool { return _gomagiLss(1, 2, +a,b) }\n",
		},
		{
			name: "%= has only the removal mutant",
			src:  "package p\n\nfunc f(x, y int) int {\n\tx %= y\n\treturn x\n}\n",
			want: "package p\n\nfunc f(x, y int) int {\n\t_gomagiRemAssign(1, &(x ), y)\n\treturn x\n}\n",
		},
		{
			name: "a shifted constant names the result type",
			src:  "package p\n\nfunc f(n uint) uint64 { return 1 << n }\n",
			want: "package p\n\nfunc f(n uint) uint64 { return _gomagiShl[uint64](1, 1 , n) }\n",
		},
		{
			name: "a float constant as a shift count is passed as a uint",
			src:  "package p\n\nfunc f(x int) int { return x << 2. }\n",
			want: "package p\n\nfunc f(x int) int { return _gomagiShl(1, x , _gomagiUint( 2.)) }\n",
		},
		{
			name: "a float constant as the count of a shift in place is passed as a uint",
			src:  "package p\n\nfunc f(x int) int {\n\tx >>= 2.\n\treturn x\n}\n",
			want: "package p\n\nfunc f(x int) int {\n\t_gomagiShrAssign(1, 2, &(x ), _gomagiUint( 2.))\n\treturn x\n}\n",
		},
		{
			name: "an integer constant as a shift count is passed as it is",
			src:  "package p\n\nfunc f(x int) int { return x << 2 }\n",
			want: "package p\n\nfunc f(x int) int { return _gomagiShl(1, x , 2) }\n",
		},
		{
			name: "a constant declaration is left for one-at-a-time builds",
			src:  "package p\n\nconst n = 4 * 25\n",
			want: "",
		},
		{
			name: "string concatenation is not a mutant",
			src:  "package p\n\nfunc f(a, b string) string { return a + b }\n",
			want: "",
		},
		{
			name: "lines keep their numbers across a multi-line expression",
			src:  "package p\n\nfunc f(a, b int) bool {\n\treturn a <\n\t\tb\n}\n",
			want: "package p\n\nfunc f(a, b int) bool {\n\treturn _gomagiLss(1, 2, a ,\n\t\tb)\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := rewrite(t, c.src); got != c.want {
				t.Errorf("Rewrite:\n got %q\nwant %q", got, c.want)
			}
		})
	}
}

func TestRewriteLeavesASiteWhoseMutantsDoNotCompile(t *testing.T) {
	t.Parallel()
	src := "package p\n\nvar low int64 = -9223372036854775808\n\nfunc f(a, b int) int { return a + b }\n"
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
	// load marks the mutant of the negated minimum as not viable: +9223372036854775808
	// overflows int64, and so would the switched call.
	sites[0].Mutants[0].NotViable = true
	got := string(inPlace(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"])
	want := "package p\n\nvar low int64 = -9223372036854775808\n\nfunc f(a, b int) int { return _gomagiAdd(2, a , b) }\n"
	if got != want {
		t.Errorf("Rewrite:\n%s\nwant:\n%s", got, want)
	}
}

func TestRewriteCompiles(t *testing.T) {
	t.Parallel()
	src := `package p

import "time"

type celsius float64

type flags uint8

func f(a, b int, c celsius, d time.Duration, xs []int, m map[string]int, s string, fl flags, n uint) (bool, celsius, time.Duration) {
	xs[0]++
	m["k"] += 1
	x := a%b*2 - -a
	x += b
	x <<= n
	x %= 7
	s += "!"
	fl |= 1 << 2
	fl &^= flags(a) & 3
	var wide uint64 = 1 << n
	for i := range xs {
		if i > 2 {
			break
		}
		if xs[i] == 0 {
			continue
		}
	}
	if a > b && b > 0 &&
		!(a == 2*b) {
		return false, c, d
	}
	return x <= b && c > 1.5 || a != b && s != "" && wide > 0, -c * 2, d * (3 * time.Second) / 2
}

// g ends in a loop that only return leaves: a break in it would make the
// function need a return after the loop.
func g(xs []int) int {
	for {
		if len(xs) == 0 {
			continue
		}
		return xs[0]
	}
}
`
	got := rewrite(t, src)
	if err := checkWithRuntime(t, got); err != nil {
		t.Fatalf("rewritten source does not type-check: %v\n%s", err, got)
	}
	if strings.Count(got, "\n") != strings.Count(src, "\n") {
		t.Errorf("rewriting changed the number of lines:\n%s", got)
	}
}

// TestRewriteKeepsHelperSlotsForPartOfASite: --shard keeps only some of a
// site's mutants. The ordered helper used to receive one ID in place of two,
// and a numeric += left with its removal mutant used to call the string
// helper, so the package compiled one mutant at a time.
func TestRewriteKeepsHelperSlotsForPartOfASite(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		keep mutant.Kind
		want string
	}{
		{
			name: "only the negation of an ordered comparison",
			src:  "package p\n\nfunc f(a, b int) bool { return a < b }\n",
			keep: mutant.ConditionalsNegation,
			want: "package p\n\nfunc f(a, b int) bool { return _gomagiLss(0, 2, a , b) }\n",
		},
		{
			name: "only the boundary of an ordered comparison",
			src:  "package p\n\nfunc f(a, b int) bool { return a < b }\n",
			keep: mutant.ConditionalsBoundary,
			want: "package p\n\nfunc f(a, b int) bool { return _gomagiLss(1, 0, a , b) }\n",
		},
		{
			name: "only the removal of a numeric +=",
			src:  "package p\n\nfunc f(x, y int) int {\n\tx += y\n\treturn x\n}\n",
			keep: mutant.RemoveSelfAssignments,
			want: "package p\n\nfunc f(x, y int) int {\n\t_gomagiAddAssign(0, 2, &(x ), y)\n\treturn x\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "/p/p.go", c.src, 0)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
			pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}
			sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{})
			for i := range sites {
				var kept []mutant.Mutant
				for _, m := range sites[i].Mutants {
					if m.Kind == c.keep {
						kept = append(kept, m)
					}
				}
				sites[i].Mutants = kept
			}
			got := string(inPlace(map[string][]byte{"/p/p.go": []byte(c.src)}, sites)["/p/p.go"])
			if got != c.want {
				t.Fatalf("Rewrite:\n got %q\nwant %q", got, c.want)
			}
			if err := checkWithRuntime(t, got); err != nil {
				t.Errorf("rewritten source does not type-check: %v", err)
			}
		})
	}
}

// FuzzRewrite: whatever source type-checks, its rewritten form keeps every
// line where it was and type-checks beside the runtime, and so does the form
// with switched copies of the function bodies.
func FuzzRewrite(f *testing.F) {
	seeds := []string{
		"package p\n\nfunc f(a, b int) bool { return a < b }\n",
		"package p\n\nfunc f(a, b, c int) bool { return a+b < c && c != 0 }\n",
		"package p\n\nfunc f(n int) int {\n\tfor i := 0; i < 3; i++ {\n\t\tn++\n\t}\n\treturn n\n}\n",
		"package p\n\nfunc f(x, y string) string {\n\tx += y\n\treturn x\n}\n",
		"package p\n\nconst n = 4 * 25\n\nvar m = -n\n",
		"package p\n\nfunc f(n uint) uint64 { return 1 << n }\n",
		"package p\n\nfunc f(a, b bool) bool {\n\treturn a &&\n\t\t!b\n}\n",
		"package p\n\nfunc f(x, y int) int {\n\tx %= y\n\tx <<= 2\n\treturn x\n}\n",
		"package p\n\nfunc g(xs []int) int {\n\tfor {\n\t\tif len(xs) == 0 {\n\t\t\tcontinue\n\t\t}\n\t\treturn xs[0]\n\t}\n}\n",
		"package p\n\nfunc f(n int, ch chan int) int {\n\tfor n > 0 {\n\t\tn -= 2\n\t}\n\tselect {\n\tcase v := <-ch:\n\t\tn = v\n\tdefault:\n\t\tn++\n\t}\n\treturn n\n}\n",
		"package p\n\nfunc f(n int, m map[int]int) int {\n\tn += 3\n\tm[n]++\n\tn, m[0] = m[1], n\n\treturn n\n}\n",
		"package p\n\nfunc f(xs []int) (n int) {\nL:\n\tfor _, x := range xs {\n\t\tif x < 0 {\n\t\t\tbreak L\n\t\t}\n\t\tn += x\n\t}\n\treturn\n}\n",
	}
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, src string) {
		fset := token.NewFileSet()
		file, err := parser.ParseFile(fset, "/p/p.go", src, parser.ParseComments)
		if err != nil || file.Name.Name != "p" || len(file.Imports) > 0 {
			return
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{file}, info)
		if err != nil {
			return
		}
		// The optional kinds wrap whole statements around the sites of the
		// others, so they run on top of them.
		for _, optional := range [][]mutant.Kind{nil, mutant.Optional} {
			checkFuzzRewrite(t, src, mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{Optional: optional}))
		}
	})
}

// checkFuzzRewrite fails t when the rewritten forms of src with sites move
// a line or do not type-check.
func checkFuzzRewrite(t *testing.T, src string, sites []mutant.Site) {
	t.Helper()
	got, ok := inPlace(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"]
	if !ok {
		return
	}
	if strings.Count(string(got), "\n") != strings.Count(src, "\n") {
		t.Fatalf("rewriting changed the number of lines:\n%s", got)
	}
	// The engine compiles a site that does not type-check on its own
	// instead; only a site the finder did not mark is a bug.
	if err := checkWithRuntime(t, string(got)); err != nil {
		t.Fatalf("the rewritten source does not type-check: %v\n%s", err, got)
	}
	split := Rewrite(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"]
	if err := checkWithRuntime(t, string(split)); err != nil {
		t.Fatalf("the source with switched copies does not type-check: %v\n%s", err, split)
	}
}

// TestRewriteKeepsTheOriginalBodyBesideTheSwitchedOne: a function with
// switched sites keeps its body as written, which runs unless one of the
// function's mutants is active, and gains the switched copy, whose lines a
// //line directive maps back to the original ones. With the helpers in
// every function, zeebo/xxh3's suite ran four times as long as without
// gomagi, with no mutant active.
func TestRewriteKeepsTheOriginalBodyBesideTheSwitchedOne(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "a one-line function",
			src:  "package p\n\nfunc f(a, b int) bool { return a < b }\n",
			want: "package p\n\nfunc f(a, b int) bool {if !_gomagiIn(1, 2) { return a < b } else {\n//line /p/p.go:3:24\n return _gomagiLss(1, 2, a , b) }}\n",
		},
		{
			name: "labels of the copy are renamed, since a function has one label namespace",
			src:  "package p\n\nfunc f(n int) int {\nL:\n\tfor n > 0 {\n\t\tn--\n\t\tcontinue L\n\t}\n\treturn n\n}\n",
			want: "package p\n\nfunc f(n int) int {if !_gomagiIn(1, 3) {\nL:\n\tfor n > 0 {\n\t\tn--\n\t\tcontinue L\n\t}\n\treturn n\n} else {\n//line /p/p.go:3:20\n\nL_gomagi:\n\tfor _gomagiGtr(1, 2, n , 0) {_gomagiTick();\n\t\t_gomagiDec(3, &(n))\n\t\tcontinue L_gomagi\n\t}\n\treturn n\n}}\n",
		},
		{
			name: "the statement a goto comes back to counts, as a loop does",
			src:  "package p\n\nfunc f(n int) int {\nL:\n\tn--\n\tif n > 0 {\n\t\tgoto L\n\t}\n\treturn n\n}\n",
			want: "package p\n\nfunc f(n int) int {if !_gomagiIn(1, 3) {\nL:\n\tn--\n\tif n > 0 {\n\t\tgoto L\n\t}\n\treturn n\n} else {\n//line /p/p.go:3:20\n\nL_gomagi:\n\t_gomagiTick();_gomagiDec(1, &(n))\n\tif _gomagiGtr(2, 3, n , 0) {\n\t\tgoto L_gomagi\n\t}\n\treturn n\n}}\n",
		},
		{
			name: "a function with a compiler directive keeps the helpers in place",
			src:  "package p\n\n//go:noinline\nfunc f(a, b int) int { return a + b }\n",
			want: "package p\n\n//go:noinline\nfunc f(a, b int) int { return _gomagiAdd(1, a , b) }\n",
		},
		{
			// Inside a block, := would declare a new err instead of assigning
			// the result, which the deferred function then would not see, as
			// in nao1215/imaging's Open.
			name: "a body whose := redeclares a result keeps the helpers in place",
			src:  "package p\n\nfunc f(a int) (n int, err error) {\n\tx, err := a+1, error(nil)\n\treturn x, err\n}\n",
			want: "package p\n\nfunc f(a int) (n int, err error) {\n\tx, err := _gomagiAdd(1, a,1), error(nil)\n\treturn x, err\n}\n",
		},
		{
			name: "a function after one with a compiler directive is still split",
			src:  "package p\n\n//go:noinline\nfunc f(a, b int) int { return a + b }\n\nfunc g(a, b int) int { return a - b }\n",
			want: "package p\n\n//go:noinline\nfunc f(a, b int) int { return _gomagiAdd(1, a , b) }\n\nfunc g(a, b int) int {if !_gomagiIn(2, 2) { return a - b } else {\n//line /p/p.go:6:23\n return _gomagiSub(2, a , b) }}\n",
		},
		{
			name: "a := that declares only new names lets the body be split",
			src:  "package p\n\nfunc f(a int) int {\n\tx := a + 1\n\treturn x\n}\n",
			want: "package p\n\nfunc f(a int) int {if !_gomagiIn(1, 1) {\n\tx := a + 1\n\treturn x\n} else {\n//line /p/p.go:3:20\n\n\tx := _gomagiAdd(1, a , 1)\n\treturn x\n}}\n",
		},
		{
			name: "a := that redeclares a result after another statement keeps the helpers in place",
			src:  "package p\n\nfunc f(a int) (n int, err error) {\n\tn = a\n\tx, err := a+1, error(nil)\n\treturn x, err\n}\n",
			want: "package p\n\nfunc f(a int) (n int, err error) {\n\tn = a\n\tx, err := _gomagiAdd(1, a,1), error(nil)\n\treturn x, err\n}\n",
		},
		{
			name: "a site right after the opening brace starts the switched copy",
			src:  "package p\n\nfunc f(a int) int {a++; return a}\n",
			want: "package p\n\nfunc f(a int) int {if !_gomagiIn(1, 1) {a++; return a} else {\n//line /p/p.go:3:20\n_gomagiInc(1, &(a)); return a}}\n",
		},
		{
			name: "a package variable keeps the helpers in place",
			src:  "package p\n\nvar x = len(\"ab\") + 1\n",
			want: "package p\n\nvar x = _gomagiAdd[int](1, len(\"ab\") , 1)\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			fset := token.NewFileSet()
			file, err := parser.ParseFile(fset, "/p/p.go", c.src, parser.ParseComments)
			if err != nil {
				t.Fatal(err)
			}
			info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
			pkg, err := (&types.Config{}).Check("p", fset, []*ast.File{file}, info)
			if err != nil {
				t.Fatal(err)
			}
			got := string(Rewrite(map[string][]byte{"/p/p.go": []byte(c.src)}, mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{}))["/p/p.go"])
			if got != c.want {
				t.Fatalf("Rewrite:\n got %q\nwant %q", got, c.want)
			}
			if err := checkWithRuntime(t, got); err != nil {
				t.Errorf("rewritten source does not type-check: %v\n%s", err, got)
			}
		})
	}
}

// inPlace returns the rewritten content of every file that has a
// switchable site, each site's helper in place of its operator: the
// switched copy of a body, without the original beside it.
func inPlace(sources map[string][]byte, sites []mutant.Site) map[string][]byte {
	byFile := map[string][]edit{}
	for i := range sites {
		if s := &sites[i]; switched(s) {
			byFile[s.File] = append(byFile[s.File], edits(s)...)
		}
	}
	out := make(map[string][]byte, len(byFile))
	for file, es := range byFile {
		out[file] = apply(sources[file], es)
	}
	return out
}

func TestIdentByte(t *testing.T) {
	t.Parallel()
	for c, want := range map[byte]bool{
		'_': true, '0': true, '9': true, 'a': true, 'z': true, 'A': true, 'Z': true, 0x80: true, 0xff: true,
		'/': false, ':': false, '`': false, '{': false, '@': false, '[': false, 0x7f: false, ' ': false, '(': false,
	} {
		if got := identByte(c); got != want {
			t.Errorf("identByte(%q) = %t, want %t", c, got, want)
		}
	}
}

func TestServeMainRewritesOnlyATestMainThatRunsM(t *testing.T) {
	t.Parallel()
	const head = "package p\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\n"
	cases := []struct {
		name string
		src  string
		want string // the rewritten TestMain body, or "" when it cannot serve
	}{
		{"os.Exit(m.Run())", head + "func TestMain(m *testing.M) {\n\tos.Exit(m.Run())\n}\n", "os.Exit(_gomagiServeRun(m))"},
		{"setup and teardown", head + "func TestMain(t *testing.M) {\n\tsetup()\n\tcode := t.Run()\n\tteardown()\n\tos.Exit(code)\n}\n", "code := _gomagiServeRun(t)"},
		{"m handed on", head + "func TestMain(m *testing.M) {\n\tsetClock()\n\tgoleak.VerifyTestMain(m, goleak.IgnoreCurrent())\n}\n", "goleak.VerifyTestMain(_gomagiServing(m), goleak.IgnoreCurrent())"},
		{"m kept in a variable", head + "func TestMain(m *testing.M) {\n\tx := m\n\tos.Exit(x.Run())\n}\n", ""},
		{"m.Run kept as a value", head + "func TestMain(m *testing.M) {\n\trun := m.Run\n\tos.Exit(run())\n}\n", ""},
		{"no m.Run", head + "func TestMain(m *testing.M) {\n\tos.Exit(0)\n}\n", ""},
		// The process then ends with a code the tests did not decide, which
		// a serving run, taking the result of m.Run(), would not see.
		{"the result dropped before os.Exit", head + "func TestMain(m *testing.M) {\n\tm.Run()\n\tos.Exit(0)\n}\n", ""},
		{"the result given to the blank before os.Exit", head + "func TestMain(m *testing.M) {\n\t_ = m.Run()\n\tteardown()\n\tos.Exit(status)\n}\n", ""},
		{"the result dropped and no os.Exit", head + "func TestMain(m *testing.M) {\n\tsetup()\n\tm.Run()\n\tteardown()\n}\n", "_gomagiServeRun(m)"},
		{"os.Exit before the run", head + "func TestMain(m *testing.M) {\n\tif skip() {\n\t\tos.Exit(0)\n\t}\n\tm.Run()\n}\n", "_gomagiServeRun(m)"},
		{"no TestMain", head + "func TestA(t *testing.T) {}\n", ""},
		{"the external test package", "package p_test\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestMain(m *testing.M) {\n\tos.Exit(m.Run())\n}\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, ok, err := ServeMain([]byte(c.src))
			if err != nil {
				t.Fatal(err)
			}
			if ok != (c.want != "") || ok && !strings.Contains(string(got), c.want) {
				t.Errorf("ServeMain = %v:\n%s\nwant %q", ok, got, c.want)
			}
		})
	}
}

func TestRewriteStatementSites(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		want string
	}{
		{
			name: "a removed call goes in a block that runs unless its mutant is active",
			src:  "package p\n\nfunc f(g func(int), x int) {\n\tg(x)\n}\n",
			want: "package p\n\nfunc f(g func(int), x int) {\n\tif !_gomagiOn(1) { g(x) }\n}\n",
		},
		{
			name: "an operator inside a removed call keeps its own switch",
			src:  "package p\n\nfunc f(g func(int), x int) {\n\tg(x +\n\t\t1)\n}\n",
			want: "package p\n\nfunc f(g func(int), x int) {\n\tif !_gomagiOn(1) { g(_gomagiAdd(2, x ,\n\t\t1)) }\n}\n",
		},
		{
			name: "a return of zero values goes before the return",
			src:  "package p\n\nfunc f(x int) (int, error) {\n\treturn x, nil\n}\n",
			want: "package p\n\nfunc f(x int) (int, error) {\n\tif _gomagiOn(1) { return [1]int{}[0], [1]error{}[0] }; return x, nil\n}\n",
		},
		{
			name: "a labeled return keeps its label on the statement that now comes first",
			src:  "package p\n\nfunc f(x int) int {\n\tgoto L\nL:\n\treturn x\n}\n",
			want: "package p\n\nfunc f(x int) int {\n\tgoto L\nL:\n\tif _gomagiOn(1) { return [1]int{}[0] }; return x\n}\n",
		},
		{
			name: "the statements of a removed if body go in a block that runs unless its mutant is active, with their own switches",
			src:  "package p\n\nfunc f(n int, g func(int)) {\n\tif n > 0 {\n\t\tn++\n\t\tg(n)\n\t}\n}\n",
			want: "package p\n\nfunc f(n int, g func(int)) {\n\tif _gomagiGtr(1, 2, n , 0) {\n\t\tif !_gomagiOn(3) { if !_gomagiOn(4) { _gomagiInc(5, &(n)) }\n\t\tif !_gomagiOn(6) { g(n) } }\n\t}\n}\n",
		},
		{
			name: "a removed case clause keeps a label and the goto to it together",
			src:  "package p\n\nfunc f(n int) int {\n\tswitch n {\n\tcase 1:\n\t\tn--\n\tL:\n\t\tif n > 9 {\n\t\t\tgoto L\n\t\t}\n\t}\n\treturn n\n}\n",
			want: "package p\n\nfunc f(n int) int {\n\tswitch n {\n\tcase 1:\n\t\tif !_gomagiOn(1) { if !_gomagiOn(2) { _gomagiDec(3, &(n)) }\n\tL:\n\t\tif _gomagiGtr(4, 5, n , 9) {\n\t\t\tif !_gomagiOn(6) { goto L }\n\t\t} }\n\t}\n\tif _gomagiOn(7) { return [1]int{}[0] }; return n\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := rewrite(t, c.src, mutant.StatementKinds...)
			if got != c.want {
				t.Errorf("Rewrite:\n got %q\nwant %q", got, c.want)
			}
			if err := checkWithRuntime(t, got); err != nil {
				t.Errorf("rewritten source does not type-check: %v\n%s", err, got)
			}
		})
	}
}

// TestRewriteStatementSitesCompile rewrites, with every optional kind and
// in the switched copy of each function, calls and returns in the places
// a statement can stand: a block, a case of a switch and of a select, after
// a label, in a function literal, with a type parameter and with named
// results.
func TestRewriteStatementSitesCompile(t *testing.T) {
	t.Parallel()
	src := `package p

import (
	"errors"
	"fmt"
)

type pt struct{ x, y int }

func f(ch chan int, n int, xs []int) (pt, error) {
	fmt.Println(n)
	for i := range xs {
		switch {
		case xs[i] > n:
			fmt.Println(i)
			return pt{x: i}, nil
		}
	}
	select {
	case v := <-ch:
		fmt.Println(v)
	default:
	}
	g := func() (int, bool) {
		return n, true
	}
	if v, ok := g(); ok {
		return pt{y: v}, nil
	}
	return pt{}, errors.New("none")
}

func h[T any](xs []T) (first T, ok bool) {
	for _, x := range xs {
		first, ok = x, true
		return
	}
	return
}
`
	sources := map[string][]byte{"/p/p.go": []byte(src)}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/p.go", src, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
	pkg, err := (&types.Config{Importer: importer.ForCompiler(fset, "source", nil)}).Check("p", fset, []*ast.File{file}, info)
	if err != nil {
		t.Fatal(err)
	}
	sites := mutant.Find(fset, []*ast.File{file}, info, pkg, mutant.Wanted{Optional: mutant.Optional})
	kinds := map[mutant.Kind]int{}
	for _, s := range sites {
		for _, m := range s.Mutants {
			kinds[m.Kind]++
		}
	}
	// The call in the init of the if has no block to go in.
	if kinds[mutant.RemoveCalls] != 3 || kinds[mutant.ZeroReturns] != 6 {
		t.Errorf("mutants by kind: %v, want 3 REMOVE_CALLS and 6 ZERO_RETURNS", kinds)
	}
	got := string(Rewrite(sources, sites)["/p/p.go"])
	if err := checkWithRuntime(t, got); err != nil {
		t.Fatalf("rewritten source does not type-check: %v\n%s", err, got)
	}
	if !strings.Contains(got, "//line /p/p.go") {
		t.Errorf("the functions were not copied:\n%s", got)
	}
}

// TestRewriteBlockSitesCompile: a block the function needs to end stays,
// in an else chain, a switch and behind a label, and the rest go without
// leaving a function that does not end.
func TestRewriteBlockSitesCompile(t *testing.T) {
	t.Parallel()
	src := `package p

func chain(n int) int {
	if n > 0 {
		return 1
	} else if n < 0 {
		return -1
	} else {
		return 0
	}
}

func cases(n int) int {
	switch n {
	case 1:
		return 1
	default:
		panic(n)
	}
}

func labeled(n int) int {
L:
	if n > 0 {
		n--
		goto L
	} else {
		return n
	}
}

func early(n int) int {
	if n > 2 {
		n--
	} else {
		return n
	}
	switch {
	case n > 1:
		return n
	}
	return 0
}
`
	got := rewrite(t, src, mutant.RemoveBlocks)
	if n := strings.Count(got, "if !_gomagiOn("); n != 3 {
		t.Errorf("%d blocks removed, want the 3 of early:\n%s", n, got)
	}
	if err := checkWithRuntime(t, got); err != nil {
		t.Fatalf("rewritten source does not type-check: %v\n%s", err, got)
	}
}

// TestRewriteRemovedBodyOfOneStatement: the block of a removed body that
// holds one statement, itself rewritten as a helper call over the whole
// statement, closes after the call it holds.
func TestRewriteRemovedBodyOfOneStatement(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int, s string) (int, string) {\n\tif n > 0 {\n\t\tn += 2\n\t}\n\tfor range n {\n\t\ts += \"a\"\n\t}\n\treturn n, s\n}\n"
	want := "package p\n\nfunc f(n int, s string) (int, string) {\n\tif _gomagiGtr(1, 2, n , 0) {\n\t\tif !_gomagiOn(3) { _gomagiAddAssign(4, 5, &(n ), 2) }\n\t}\n\tfor range n {\n\t\tif !_gomagiOn(6) { _gomagiStrAddAssign(7, &(s ), \"a\") }\n\t}\n\treturn n, s\n}\n"
	got := rewrite(t, src, mutant.RemoveBlocks)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if err := checkWithRuntime(t, got); err != nil {
		t.Fatalf("rewritten source does not type-check: %v\n%s", err, got)
	}
}

// TestRewriteLoopAndSelectBlocksCompile: emptied loop bodies and select
// clauses keep labels, gotos, breaks and continues with their targets, and
// every optional kind on top of them still type-checks.
func TestRewriteLoopAndSelectBlocksCompile(t *testing.T) {
	t.Parallel()
	src := `package p

import "iter"

func labeled(xs [][]int) (n int) {
outer:
	for _, row := range xs {
		for _, x := range row {
			if x < 0 {
				continue outer
			}
			if x == 0 {
				break outer
			}
			n += x
		}
	}
	return
}

func jumps(n int) int {
	for i := 0; i < n; i++ {
	again:
		n--
		if n > 100 {
			goto again
		}
	}
	return n
}

func forever(ch chan int) int {
	for {
		v := <-ch
		if v > 0 {
			return v
		}
	}
}

func spin(ch chan int) int {
	for {
		select {
		case v, ok := <-ch:
			if !ok {
				return 0
			}
			if v > 9 {
				break
			}
			return v
		default:
			ch = nil
		}
	}
}

func seq(yield func(int) bool) {
	for i := range 3 {
		if !yield(i) {
			return
		}
	}
}

func pull(s iter.Seq[int]) (sum int) {
	for v := range s {
		sum += v
	}
	return sum
}

func nested(n int) int {
	for n > 0 {
		for n > 10 {
			n /= 2
		}
	}
	if n < 0 {
		for range n {
			n++
		}
	}
	return n
}

func closures(fs []func()) {
	for _, f := range fs {
		defer f()
		go f()
		f()
	}
}
`
	got := rewrite(t, src, mutant.Optional...)
	if n := strings.Count(got, "if !_gomagiOn("); n < 15 {
		t.Errorf("%d statements and blocks removed, want at least 15:\n%s", n, got)
	}
	checkEveryRewrite(t, src, mutant.RemoveBlocks)
}

// checkEveryRewrite fails t when src, rewritten with every optional kind or
// with each of kinds alone, in place or in switched copies, does not
// type-check.
func checkEveryRewrite(t *testing.T, src string, kinds ...mutant.Kind) {
	t.Helper()
	c := newSourceChecker()
	sets := [][]mutant.Kind{mutant.Optional}
	for _, kind := range kinds {
		sets = append(sets, []mutant.Kind{kind})
	}
	for _, set := range sets {
		sites := c.sites(t, src, set...)
		for name, got := range map[string][]byte{
			"in place":        inPlace(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"],
			"switched copies": Rewrite(map[string][]byte{"/p/p.go": []byte(src)}, sites)["/p/p.go"],
		} {
			if err := c.withRuntime(string(got)); err != nil {
				t.Errorf("%v %s: rewritten source does not type-check: %v\n%s", set, name, err, got)
			}
		}
	}
}

// TestRewriteRemovedAssignment: a removed assignment goes in a block that
// runs unless its mutant is active, around the helper of its operator.
func TestRewriteRemovedAssignment(t *testing.T) {
	t.Parallel()
	src := "package p\n\nfunc f(n int, s string) (int, string) {\n\tn += 2\n\tn++\n\ts = s + \"a\"\n\treturn n, s\n}\n"
	want := "package p\n\nfunc f(n int, s string) (int, string) {\n\tif !_gomagiOn(1) { _gomagiAddAssign(2, 3, &(n ), 2) }\n\tif !_gomagiOn(4) { _gomagiInc(5, &(n)) }\n\tif !_gomagiOn(6) { s = s + \"a\" }\n\treturn n, s\n}\n"
	got := rewrite(t, src, mutant.RemoveAssignments)
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if err := checkWithRuntime(t, got); err != nil {
		t.Fatalf("rewritten source does not type-check: %v\n%s", err, got)
	}
}

// TestRewriteAssignmentSitesCompile: removed assignments of every form,
// beside the operators they hold, sites built one at a time and labels,
// type-check with every optional kind, in place and in switched copies.
func TestRewriteAssignmentSitesCompile(t *testing.T) {
	t.Parallel()
	src := `package p

type point struct{ x, y int }

func forms(n int, p *point, m map[string]int, xs []int, s string, sh uint) (int, string) {
	n = 3
	n += 2
	n -= len(xs)
	n *= 2
	n %= 7
	n <<= sh
	n &^= 1
	n++
	n--
	p.x = n
	p.y++
	*p = point{n, n}
	m["a"] = n
	m["a"] += n
	m["b"]++
	xs[0] = n
	xs[1] -= xs[0]
	s += "a"
	s = s + "b"
	n, p.x = p.x, n
	var ok bool
	n, ok = m["c"]
	_ = ok
	_, n = 0, n
	return n, s
}

func labeled(n int) int {
again:
	n--
	if n > 10 {
		goto again
	}
	for i := 0; i < n; i++ {
		n -= i
	}
	return n
}

func received(ch chan int) (v int) {
	v = <-ch
	select {
	case v = <-ch:
		v++
	default:
	}
	return
}
`
	got := rewrite(t, src, mutant.RemoveAssignments)
	if n := strings.Count(got, "if !_gomagiOn("); n < 25 {
		t.Errorf("%d assignments removed, want at least 25:\n%s", n, got)
	}
	checkEveryRewrite(t, src, mutant.RemoveAssignments)
}

func TestRewriteValueSites(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		src  string
		kind mutant.Kind
		want string
	}{
		{
			name: "a forced condition goes around the call of its operator",
			src:  "package p\n\nfunc f(n int) int {\n\tif n > 0 {\n\t\treturn 1\n\t}\n\treturn 0\n}\n",
			kind: mutant.ForceConditions,
			want: "package p\n\nfunc f(n int) int {\n\tif _gomagiForce(1, 2, _gomagiGtr(3, 4, n , 0)) {\n\t\treturn 1\n\t}\n\treturn 0\n}\n",
		},
		{
			name: "a dropped operand is forced inside the call of && and keeps its own operator",
			src:  "package p\n\nfunc f(a, b bool, n int) bool {\n\treturn a && n == 1\n}\n",
			kind: mutant.RemoveOperands,
			want: "package p\n\nfunc f(a, b bool, n int) bool {\n\treturn _gomagiLand(2, _gomagiForce(1, 0, a) , func() _gomagiBool { return ( _gomagiForce(3, 0, ((n == 1) != _gomagiOn(4)))) })\n}\n",
		},
		{
			name: "a removed ! becomes a call around its operand",
			src:  "package p\n\nfunc f(ok bool) bool {\n\treturn !ok\n}\n",
			kind: mutant.RemoveNot,
			want: "package p\n\nfunc f(ok bool) bool {\n\treturn _gomagiNot(1, ok)\n}\n",
		},
		{
			name: "a number becomes a call in its own type",
			src:  "package p\n\nimport \"time\"\n\nfunc f() time.Duration {\n\treturn 15\n}\n",
			kind: mutant.ChangeNumbers,
			want: "package p\n\nimport \"time\"\n\nfunc f() time.Duration {\n\treturn _gomagiNum[time.Duration](1, 2, 0, 15, 15 + 1, 15 - 1)\n}\n",
		},
		{
			name: "an arithmetic operator of an integer becomes each other one",
			src:  "package p\n\nfunc f(a, b int) int {\n\treturn a + b\n}\n",
			kind: mutant.ReplaceArithmetic,
			want: "package p\n\nfunc f(a, b int) int {\n\treturn _gomagiArithInt(0, [5]_gomagiInt{0, 1, 2, 3, 4}, a , b)\n}\n",
		},
		{
			name: "a comparison of strings becomes each other one",
			src:  "package p\n\nfunc f(a, b string) bool {\n\treturn a == b\n}\n",
			kind: mutant.ReplaceComparisons,
			want: "package p\n\nfunc f(a, b string) bool {\n\treturn _gomagiCompare(4, [6]_gomagiInt{2, 3, 4, 5, 0, 1}, a , b)\n}\n",
		},
		{
			name: "a bitwise assignment becomes each other one",
			src:  "package p\n\nfunc f(a, b uint8) uint8 {\n\ta &= b\n\treturn a\n}\n",
			kind: mutant.ReplaceBitwise,
			want: "package p\n\nfunc f(a, b uint8) uint8 {\n\t_gomagiBitsAssign(0, [4]_gomagiInt{0, 1, 3, 4}, 2, &(a ), b)\n\treturn a\n}\n",
		},
		{
			name: "a context argument becomes a call that may return nil",
			src:  "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) {\n\tg(ctx)\n}\n\nfunc g(context.Context) {}\n",
			kind: mutant.NilContexts,
			want: "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) {\n\tg(_gomagiCtx(1, 0, ctx))\n}\n\nfunc g(context.Context) {}\n",
		},
		{
			name: "a defer on one line calls at once with its mutant active",
			src:  "package p\n\nfunc f(done func()) {\n\tdefer done()\n}\n",
			kind: mutant.RunNow,
			want: "package p\n\nfunc f(done func()) {\n\tif _gomagiOn(1) { done() } else { defer done() }\n}\n",
		},
		{
			name: "a range loop breaks first with its mutant active",
			src:  "package p\n\nfunc f(xs []int) {\n\tfor range xs {\n\t}\n}\n",
			kind: mutant.BreakRanges,
			want: "package p\n\nfunc f(xs []int) {\n\tfor range xs {if _gomagiOn(1) { break }; \n\t}\n}\n",
		},
		{
			name: "a select goes back from its default with its mutant active",
			src:  "package p\n\nfunc f(a, b chan int) {\n\tselect {\n\tcase <-a:\n\tdefault:\n\t}\n}\n",
			kind: mutant.RemoveSelectCases,
			want: "package p\n\nfunc f(a, b chan int) {\n\t_gomagiS2: select {\n\tcase <-_gomagiZero(1, a):\n\tdefault: if _gomagiOn(2) { _gomagiYield(); goto _gomagiS2 };\n\t}\n}\n",
		},
		{
			name: "a returned error becomes a call that may return nil",
			src:  "package p\n\nfunc f(err error) (int, error) {\n\treturn 1, err\n}\n",
			kind: mutant.NilErrors,
			want: "package p\n\nfunc f(err error) (int, error) {\n\treturn 1, _gomagiNilErr(1, err)\n}\n",
		},
		{
			name: "a defer is removed as a block",
			src:  "package p\n\nfunc f(done func()) {\n\tdefer done()\n}\n",
			kind: mutant.RemoveStatements,
			want: "package p\n\nfunc f(done func()) {\n\tif !_gomagiOn(1) { defer done() }\n}\n",
		},
		{
			name: "a string becomes a call in its own type",
			src:  "package p\n\ntype key string\n\nfunc f() key {\n\treturn \"id\"\n}\n",
			kind: mutant.ChangeStrings,
			want: "package p\n\ntype key string\n\nfunc f() key {\n\treturn _gomagiStr[key](1, \"id\", \"\")\n}\n",
		},
		{
			name: "a condition becomes a call that may negate it",
			src:  "package p\n\nfunc f(ok bool) int {\n\tif ok {\n\t\treturn 1\n\t}\n\treturn 0\n}\n",
			kind: mutant.NegateConditions,
			want: "package p\n\nfunc f(ok bool) int {\n\tif _gomagiForce(0, 0, _gomagiNegate(1, ok)) {\n\t\treturn 1\n\t}\n\treturn 0\n}\n",
		},
		{
			name: "a returned boolean is forced to true",
			src:  "package p\n\nfunc f(ok bool) bool {\n\treturn ok\n}\n",
			kind: mutant.TrueReturns,
			want: "package p\n\nfunc f(ok bool) bool {\n\treturn _gomagiForce(1, 0, ok)\n}\n",
		},
		{
			name: "a context argument becomes a call that may return context.Background()",
			src:  "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) {\n\tg(ctx)\n}\n\nfunc g(context.Context) {}\n",
			kind: mutant.DetachContexts,
			want: "package p\n\nimport \"context\"\n\nfunc f(ctx context.Context) {\n\tg(_gomagiCtx(0, 1, ctx))\n}\n\nfunc g(context.Context) {}\n",
		},
		{
			name: "min becomes a function of its arguments that may compute max",
			src:  "package p\n\nfunc f(a, b int) int {\n\treturn min(a, b)\n}\n",
			kind: mutant.SwapMinMax,
			want: "package p\n\nfunc f(a, b int) int {\n\treturn func(_gomagiA, _gomagiB int) int { if _gomagiOn(1) { return max(_gomagiA, _gomagiB) }; return min(_gomagiA, _gomagiB) }(a, b)\n}\n",
		},
		{
			name: "a function of the standard library becomes a call that may return another",
			src:  "package p\n\nimport \"strings\"\n\nfunc f(s string) bool {\n\treturn strings.HasPrefix(s, \"x\")\n}\n",
			kind: mutant.SwapCalls,
			want: "package p\n\nimport \"strings\"\n\nfunc f(s string) bool {\n\treturn _gomagiCall(1, strings.HasPrefix, strings.Contains)(s, \"x\")\n}\n",
		},
		{
			name: "a channel gets a capacity that may be one",
			src:  "package p\n\nfunc f() chan int {\n\treturn make(chan int)\n}\n",
			kind: mutant.BufferChannels,
			want: "package p\n\nfunc f() chan int {\n\treturn make(chan int, _gomagiBuf(1))\n}\n",
		},
		{
			name: "a channel whose make ends with a comma gets its capacity before the comma",
			src:  "package p\n\nfunc f() chan int {\n\treturn make(chan int,\n\t)\n}\n",
			kind: mutant.BufferChannels,
			want: "package p\n\nfunc f() chan int {\n\treturn make(chan int, _gomagiBuf(1),\n\t)\n}\n",
		},
		{
			name: "a returned slice and map become calls that may return empty ones, of the result's type even where the value has another",
			src:  "package p\n\ntype ids []int\n\nfunc f(xs ids) []int {\n\treturn xs\n}\n\nfunc g() map[string]int {\n\treturn nil\n}\n",
			kind: mutant.EmptyReturns,
			want: "package p\n\ntype ids []int\n\nfunc f(xs ids) []int {\n\treturn _gomagiEmpty[[]int](1, xs, func() []int { return []int{} })\n}\n\nfunc g() map[string]int {\n\treturn _gomagiEmpty[map[string]int](2, nil, func() map[string]int { return map[string]int{} })\n}\n",
		},
		{
			name: "a break of a loop is removed as a block around its switch",
			src:  "package p\n\nfunc f(xs []int) {\n\tfor range xs {\n\t\tbreak\n\t}\n}\n",
			kind: mutant.RemoveLoopCtrl,
			want: "package p\n\nfunc f(xs []int) {\n\tfor range xs {\n\t\tif !_gomagiOn(2) { if _gomagiOn(1) { continue } else { break } }\n\t}\n}\n",
		},
		{
			name: "a boolean literal is forced to the other",
			src:  "package p\n\nfunc f() bool {\n\treturn true\n}\n",
			kind: mutant.InvertBooleans,
			want: "package p\n\nfunc f() bool {\n\treturn _gomagiForce(0, 1, true)\n}\n",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got := rewrite(t, c.src, c.kind)
			if got != c.want {
				t.Errorf("Rewrite:\n got %q\nwant %q", got, c.want)
			}
			if err := checkWithRuntime(t, got); err != nil {
				t.Errorf("rewritten source does not type-check: %v\n%s", err, got)
			}
		})
	}
}

// TestRewriteConditionSitesCompile forces conditions and drops operands and
// negations where Go puts them: an if with an init, a for, a case of a
// switch without a tag, a function literal, a package variable, a result
// and an argument, in place and in switched copies.
func TestRewriteConditionSitesCompile(t *testing.T) {
	t.Parallel()
	src := `package p

var ready = !debug && len(names) > 0

const debug = false

var names []string

func pick(n int, ok bool, m map[string]bool) int {
	if v, found := m["a"]; found && !v {
		return 1
	}
	for i := 0; i < n && ok; i++ {
		n--
	}
	switch {
	case n < 0 || !ok:
		return 0
	case m["b"]:
		return 2
	}
	check := func(s string) bool { return !m[s] || s == "" }
	if check("c") {
		return 3
	}
	return n
}

func valid(ok bool) bool {
	return wanted(!ok, ok && ready)
}

func wanted(a, b bool) bool { return a || b }
`
	checkEveryRewrite(t, src, mutant.RemoveOperands, mutant.ForceConditions, mutant.RemoveNot)
}

// TestRewriteShiftCountsCompile: Go takes any untyped constant that a uint
// holds as a shift count, whatever its default type, where a type parameter
// takes only the default type.
func TestRewriteShiftCountsCompile(t *testing.T) {
	t.Parallel()
	for _, count := range []string{"0.", "2.0", "'a'", "(0 + 0i)", "2i * -1i", "half * 4", "third", "1 << 3.0", "1 << 31", "1 << 63", "(\n\t\t2.0)", "min(2.0, 3)"} {
		t.Run(count, func(t *testing.T) {
			t.Parallel()
			src := `package p

const half, third = 0.5, 3.0

func f[T ~int8 | ~uint64](x int, n uint8, g T, xs []uint16) (int, uint64, T) {
	uint := n
	x = x << (COUNT) >> (COUNT)
	x <<= COUNT
	x >>= COUNT
	xs[0] <<= COUNT
	g = g>>(COUNT) | 1<<n
	g <<= COUNT
	var wide uint64 = 1.0<<n + 1<<n>>(COUNT)
	return x + int(uint), wide, g
}
`
			checkEveryRewrite(t, strings.ReplaceAll(src, "COUNT", count))
		})
	}
}

// TestRewriteLiteralSitesCompile changes numbers, booleans and strings
// where Go puts them: typed and untyped contexts, a shift, a slice expression, a case, a
// map key, a float, a package variable, a function literal, a call and a
// named string type.
func TestRewriteLiteralSitesCompile(t *testing.T) {
	t.Parallel()
	src := `package p

import (
	"context"
	"errors"
	"fmt"
)

type level uint8

var start = 3

func pick(n int, b []byte, m map[int]string, l level) (string, error) {
	x := 1 << n
	y := uint64(1) << 63
	if l > 200 {
		return "", fmt.Errorf("level %d over %d", l, 200)
	}
	switch n {
	case 2:
		n += 4
	}
	m[7] = "seven"
	scale := func(f float64) float64 { return f * 0.5 }
	_ = scale(2)
	_ = b[1:3]
	var on = false
	if !on {
		return fmt.Sprint(x, y, start, true), nil
	}
	return "", nil
}

func exact() float32 { return 16777217 }

func ops(a, b int, f float64, u uint8, s string) (int, float64, uint8, bool) {
	a += b
	a %= 3
	f *= 2
	u ^= 1
	u &^= u | 2
	return a%b + a/b, f / 2, u & 7, s < "m" || a == b || f != 1
}

type options struct {
	name string
	ctx  context.Context
}

func flows(ctx context.Context, xs []int, ch chan int, done func()) (o options, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("flows: %w", errors.New("panic"))
		}
	}()
	go func() {
		ch <- len(xs)
	}()
	defer done()
	for range xs {
		break
	}
	select {
	case v := <-ch:
		xs = append(xs, v)
	case ch <- 1:
	default:
	}
	for len(xs) > 3 {
		xs = xs[1:]
	}
	o = options{name: "x", ctx: ctx}
	use(ctx)
	return o, nil
}

func use(ctx context.Context) {}

func send(ch chan int, done func()) error {
	defer done()
	go done()
	ch <- 1
	var err error
	return err
}

type tag string

func known(t tag) bool {
	switch t {
	case "a", "b":
		return true
	}
	return t == "" || t+"x" == tag("yx")
}
`
	checkEveryRewrite(t, src, mutant.Optional...)
}

// TestRewriteZeroValuesBesideAParameterNamedNew: go-chi/chi names a
// parameter new, which the *new(T) of a zero return named, so the rewrite
// did not compile and the package's sites compiled one at a time.
func TestRewriteZeroValuesBesideAParameterNamedNew(t *testing.T) {
	t.Parallel()
	src := `package p

type pair struct{ a, b string }

func rewrite(old, new string) (string, error) {
	return old + new, nil
}

func both(old, new string) pair {
	return pair{a: old, b: new}
}
`
	checkEveryRewrite(t, src, mutant.ZeroReturns, mutant.ZeroFields)
}

// TestRewriteOfOddNamesAndTypesCompiles: the rewritten code must compile
// where a parameter hides int, bool, true or false, where && and || join
// values of a boolean type of their own, and where a type parameter
// allows strings. Every site there is switched: one sent to a separate
// build would mean Find gave up on it.
func TestRewriteOfOddNamesAndTypesCompiles(t *testing.T) {
	t.Parallel()
	src := `package p

type level bool

func allowed(owner, locked, admin level, n int) level {
	var in level = n >= 1 && n <= 3
	if owner && !locked || in {
		return true
	}
	return admin || owner && locked != admin
}

func hidden(int, bool, true, false uint8) uint8 {
	if int > 3 || int < bool {
		return int*bool + true
	}
	if true != false && bool > 2 {
		return false - int
	}
	return int + bool
}

func join[T ~int | ~string](a, b T) T {
	if a < b {
		return a + b
	}
	return b + a
}
`
	checkEveryRewrite(t, src)
	for _, s := range sitesOf(t, src) {
		if s.Fallback {
			t.Errorf("the site of %q on line %d is not switched", s.Text, s.Line)
		}
	}
}

// TestRewriteOfOneSurvivorCompiles: the tests of an importing package run
// the survivors alone, so a site is rewritten with any one of its mutants
// and without the others. A == left with its negation, once the other
// comparisons were killed, used to be written as a call without a name,
// and the importer's tests did not run at all.
func TestRewriteOfOneSurvivorCompiles(t *testing.T) {
	t.Parallel()
	src := `package p

func f(a, b int, c, d bool, s, u string, x, y uint8, fl float64) (bool, int, uint8) {
	n := a*b - a/b + a%b
	n += b
	n -= a
	n *= 2
	x |= y &^ 3
	x <<= 1
	x ^= y >> 2
	s += u
	if a == b || a != n && c {
		n++
	}
	if s == u || fl != 1.5 || c == d {
		n--
	}
	for i := 0; i < a && !d; i++ {
		if i >= b {
			break
		}
		n = -n
	}
	return a <= b && s < u, n, x & y
}
`
	c := newSourceChecker()
	sites := c.sites(t, src, mutant.Optional...)
	n := 0
	for i := range sites {
		if sites[i].Fallback {
			continue
		}
		for _, m := range sites[i].Mutants {
			one := sites[i]
			one.Mutants = []mutant.Mutant{m}
			got := inPlace(map[string][]byte{"/p/p.go": []byte(src)}, []mutant.Site{one})["/p/p.go"]
			if err := c.withRuntime(string(got)); err != nil {
				t.Errorf("%s %s on line %d alone: rewritten source does not type-check: %v\n%s", m.Kind, m.To, one.Line, err, got)
			}
			n++
		}
	}
	if n < 100 {
		t.Errorf("checked %d mutants, want at least 100", n)
	}
}
