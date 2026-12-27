package schemata

import (
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strings"
	"testing"
)

// TestWithRecorderKeepsEveryLine: like the helpers, the recorder's imports
// join the line of the package clause, its variables, with a flag for each
// ID, the line where the imports end, and its other declarations follow the
// last line, and it type-checks beside a package that declares the names of the
// packages it imports.
func TestWithRecorderKeepsEveryLine(t *testing.T) {
	t.Parallel()
	src := "// Package p does little.\npackage p\n\nimport \"os\"\n\nvar _ = os.Args\n\nvar cmp, strconv, sync, atomic, unsafe int\n"
	got, err := WithRecorder([]byte(src), 3)
	if err != nil {
		t.Fatal(err)
	}
	wantStart := "// Package p does little.\npackage p; import (_gomagiCmp \"cmp\"; _gomagiContext \"context\"; _gomagiOS \"os\"; _gomagiStrconv \"strconv\"; _gomagiSync \"sync\"; _gomagiAtomic \"sync/atomic\"; _gomagiUnsafe \"unsafe\")\n\nimport \"os\"; var (_gomagiPassed = _gomagiPass(); _gomagiRecord = _gomagiPassedEnv(\"GOMAGI_RECORD\"); _gomagiSeen [4]_gomagiAtomic.Bool; _gomagiNoted [4]bool; _gomagiOnce _gomagiSync.Once; _gomagiOut *_gomagiOS.File)\n\nvar _ = os.Args\n"
	if !strings.HasPrefix(string(got), wantStart) {
		t.Errorf("WithRecorder starts with\n%s\nwant\n%s", got[:min(len(got), len(wantStart))], wantStart)
	}
	if err := typeCheck(got); err != nil {
		t.Errorf("the file with the recorder does not type-check: %v", err)
	}
}

// TestRecorderDeclaresEveryHelper: a rewritten file calls the helpers by
// name, so the recorder must declare every function of the runtime that the
// rewriting calls, and the rewritten sources must type-check with it.
func TestRecorderDeclaresEveryHelper(t *testing.T) {
	t.Parallel()
	runtime, err := WithRuntime([]byte("package p\n"))
	if err != nil {
		t.Fatal(err)
	}
	recorder, err := WithRecorder([]byte("package p\n"), 1)
	if err != nil {
		t.Fatal(err)
	}
	have := declared(string(recorder))
	// These belong to the guards of the active mutant and to the note of a
	// started process, which the recorder has none of.
	own := []string{"_gomagiNoLimit", "_gomagiEnv", "_gomagiPick", "_gomagiStop", "_gomagiArm", "_gomagiAfterGC", "_gomagiHeld", "_gomagiNoteStart"}
	for _, name := range declared(string(runtime)) {
		if !slices.Contains(have, name) && !slices.Contains(own, name) {
			t.Errorf("the recorder does not declare %s", name)
		}
	}
	got := rewrite(t, "package p\n\nfunc f(a, b int, u uint, x bool, s string, fl float64) int {\n\t_ = a+b + a-b + a*b + a/b + a%b + a&b + a|b + a^b + a&^b + a<<u + a>>u + -a\n\t_ = a < b || a <= b && a > b || a >= b || a == b\n\t_ = x && x || x\n\ta += b; a -= b; a *= b; a /= b; a %= b; a &= b; a |= b; a ^= b; a &^= b; a <<= u; a >>= u\n\ts += \"!\"\n\tfl *= 2\n\ta++\n\tb--\n\tfor i := 0; i < 3; i++ {\n\t\tif i > 1 {\n\t\t\tbreak\n\t\t}\n\t}\n\treturn a\n}\n")
	withRecorder, err := WithRecorder([]byte(got), 60)
	if err != nil {
		t.Fatal(err)
	}
	if err := typeCheck(withRecorder); err != nil {
		t.Errorf("the rewritten source does not type-check with the recorder: %v\n%s", err, got)
	}
}

// declared lists the functions src declares whose names start with _gomagi.
func declared(src string) []string {
	var names []string
	for line := range strings.Lines(src) {
		if rest, ok := strings.CutPrefix(line, "func _gomagi"); ok {
			names = append(names, "_gomagi"+rest[:strings.IndexAny(rest, "[(")])
		}
	}
	return names
}

// typeCheck type-checks src as the only file of package p.
func typeCheck(src []byte) error {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "/p/p.go", src, 0)
	if err != nil {
		return err
	}
	conf := types.Config{Importer: importer.ForCompiler(fset, "source", nil)}
	_, err = conf.Check("p", fset, []*ast.File{file}, nil)
	return err
}

// TestRecorderDoesNotNameAny: a package may declare any itself, and the
// recorder is added to that package like the helpers.
func TestRecorderDoesNotNameAny(t *testing.T) {
	t.Parallel()
	got, err := WithRecorder([]byte("package p\n\nfunc any(a, b bool) bool { return a || b }\n"), 3)
	if err != nil {
		t.Fatal(err)
	}
	if err := typeCheck(got); err != nil {
		t.Errorf("the recorder does not type-check in a package that declares any: %v", err)
	}
}
