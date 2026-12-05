package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/coverage"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

// decls returns what declsOf finds in src, as a test file when test.
func decls(t *testing.T, src string, test bool) map[string]string {
	t.Helper()
	out := map[string]string{}
	var tests map[string][]byte
	if test {
		tests = map[string][]byte{"TestF": nil}
	}
	if err := declsOf(out, "f.go", []byte(src), tests); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestDeclsHoldWhileNothingOutsideFunctionsThatCodeCanUseChanged(t *testing.T) {
	t.Parallel()
	const base = "package p\n\nimport \"fmt\"\n\nconst n = 1\n\ntype T int\n\nvar v = fmt.Sprint(n)\n\nfunc F() int { return n }\n"
	cases := []struct {
		name, src  string
		test, hold bool
	}{
		{"a function body", strings.Replace(base, "return n", "return n + 0", 1), false, true},
		{"a comment and spacing", strings.Replace(base, "const n = 1", "// n is one.\nconst n  =  1 // one", 1), false, true},
		{"a new constant", base + "const m = 2\n", false, true},
		{"a new type", base + "type U struct{}\n", false, true},
		{"a new named import", strings.Replace(base, `import "fmt"`, "import (\n\t\"fmt\"\n\t\"os\"\n)", 1), false, true},
		{"a changed constant", strings.Replace(base, "const n = 1", "const n = 2", 1), false, false},
		{"a changed type", strings.Replace(base, "type T int", "type T uint", 1), false, false},
		{"a new variable", base + "var w = 3\n", false, false},
		{"a new blank import", strings.Replace(base, `import "fmt"`, "import (\n\t\"fmt\"\n\t_ \"os\"\n)", 1), false, false},
		{"a new go:embed", strings.Replace(base, "var v", "//go:embed x\nvar v", 1), false, false},
	}
	was := decls(t, base, false)
	for _, c := range cases {
		if got := declChanged(was, decls(t, c.src, c.test)) == ""; got != c.hold {
			t.Errorf("%s: hold = %t, want %t", c.name, got, c.hold)
		}
	}

	const test = "package p\n\nfunc helper() int { return 1 }\n\nfunc TestF(t *testing.T) { _ = helper() }\n"
	tests := []struct {
		name, src string
		hold      bool
	}{
		{"a test body", strings.Replace(test, "_ = helper()", "_ = helper() + 1", 1), true},
		{"a new helper", test + "func other() {}\n", true},
		{"a changed helper", strings.Replace(test, "return 1", "return 2", 1), false},
		{"a new TestMain", test + "func TestMain(m *testing.M) { m.Run() }\n", false},
		{"a new init", test + "func init() {}\n", false},
	}
	was = decls(t, test, true)
	for _, c := range tests {
		if got := declChanged(was, decls(t, c.src, true)) == ""; got != c.hold {
			t.Errorf("test file, %s: hold = %t, want %t", c.name, got, c.hold)
		}
	}
}

func TestBlockDigestFollowsTheTextOfTheBlocksThatRan(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator), "m", "p")
	file := filepath.Join(dir, "p.go")
	digest := func(src string, blocks string) string {
		u := &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}}
		u.lines = lineStarts(u.pkg.Sources)
		lines, err := coverage.Parse([]byte("mode: count\n"+blocks), "example.com/p", dir)
		if err != nil {
			t.Fatal(err)
		}
		return blockDigest(u, lines)
	}
	src := "package p\n\nfunc F() int {\n\treturn 1\n}\n\nfunc G() int {\n\treturn 2\n}\n"
	ranF := "example.com/p/p.go:3.14,5.2 1 1\nexample.com/p/p.go:7.14,9.2 1 0\n"
	editedG := "package p\n\nfunc F() int {\n\treturn 1\n}\n\nfunc G() int {\n\treturn 3\n}\n"
	if digest(src, ranF) != digest(editedG, ranF) {
		t.Error("an edit to a function the test never ran changed its digest")
	}
	editedF := "package p\n\nfunc F() int {\n\treturn 4\n}\n\nfunc G() int {\n\treturn 2\n}\n"
	if digest(src, ranF) == digest(editedF, ranF) {
		t.Error("an edit to the function the test ran left its digest as it was")
	}
	// A child process's profile lists the same block again.
	if digest(src, ranF) != digest(src, ranF+"example.com/p/p.go:3.14,5.2 1 3\n") {
		t.Error("a block listed twice changed the digest")
	}
}

func TestStoredOutcomeHoldsWhileTheTestsItRestsOnRanTheSameCode(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests: []string{"TestA", "TestB"}, digests: []string{"a", "b"},
		excluded: []bool{false, false}, covering: [][]int{{0, 1}}, reach: []bool{false},
		sites: []mutant.Site{{}},
	}
	killedByA := mutantEntry{Status: Killed, KilledBy: []string{"TestA"}, Alone: true, Tests: map[string]string{"TestA": "a"}}
	lived := mutantEntry{Status: Lived, Tests: map[string]string{"TestA": "a", "TestB": "b"}}
	if !u.holds(killedByA, 0) || !u.holds(lived, 0) {
		t.Fatal("outcomes resting on unchanged tests do not hold")
	}
	u.digests[1] = "b2"
	if !u.holds(killedByA, 0) {
		t.Error("a kill by TestA alone stopped holding when only TestB changed")
	}
	if u.holds(lived, 0) {
		t.Error("a survivor still holds after TestB, which could now kill it, changed")
	}
	u.digests[0] = "a2"
	if u.holds(killedByA, 0) {
		t.Error("a kill by TestA still holds after TestA's code changed")
	}
	u.digests = []string{"a", "b"}
	u.covering = [][]int{{0}}
	if u.holds(lived, 0) {
		t.Error("a survivor still holds after the tests that run it changed")
	}
}

// TestRunReusesTheMutantsAnEditDoesNotReach: after an edit to one function
// of a package, --cache-mutants runs again only the mutants whose tests run
// that function, and reports the outcomes a run without the cache gives.
func TestRunReusesTheMutantsAnEditDoesNotReach(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "ops"))); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	run := func(opts Options) (Package, string) {
		t.Helper()
		var progress notes
		opts.Dir, opts.Patterns, opts.Workers, opts.MemoryLimit, opts.Observer = dir, []string{"."}, 2, 1<<30, &progress
		pkgs, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		return pkgs[0], progress.String()
	}
	outcomes := func(p Package) map[string]Status {
		out := map[string]Status{}
		for _, m := range p.Mutants {
			out[fmt.Sprintf("%d:%d %s %s", m.Line, m.Column, m.Kind, m.To)] = m.Status
		}
		return out
	}
	if _, progress := run(Options{CacheDir: cache, CacheMutants: true}); strings.Contains(progress, "by what they depend on") {
		t.Fatalf("the first run reused mutants:\n%s", progress)
	}
	src := filepath.Join(dir, "ops.go")
	b, err := os.ReadFile(src) // #nosec G304 -- a file this test copied
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), "\treturn a && b\n", "\t_ = a\n\treturn a && b\n", 1)
	if edited == string(b) {
		t.Fatal("the fixture changed; the edit no longer applies")
	}
	if err := os.WriteFile(src, []byte(edited), 0o600); err != nil { // #nosec G703 -- a file this test copied
		t.Fatal(err)
	}
	// A file no build reads and no test opens changes nothing.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cached, progress := run(Options{CacheDir: cache, CacheMutants: true})
	var reused int
	if _, err := fmt.Sscanf(progress[strings.Index(progress, ": ")+2:], "%d mutants from the cache by what they depend on", &reused); err != nil {
		t.Fatalf("no mutant came from the cache: %v\n%s", err, progress)
	}
	// The mutants of Both, which the edit changed, run again, and so does
	// the one of the constant Read, outside every function.
	again := 0
	for _, m := range cached.Mutants {
		if m.Line == 10 || (m.Line >= 16 && m.Line <= 19) {
			again++
		}
	}
	if want := len(cached.Mutants) - again; reused != want {
		t.Errorf("reused %d mutants, want %d: all but the %d of the edited function and the constant\n%s", reused, want, again, progress)
	}
	fresh, _ := run(Options{})
	if got, want := outcomes(cached), outcomes(fresh); !reflect.DeepEqual(got, want) {
		t.Errorf("outcomes with the cache\n%v\nwithout it\n%v", got, want)
	}

	// An edit to one test runs again the mutants that rest on it: those of
	// Either, which only TestEither runs, now on lines 21 to 24.
	test := filepath.Join(dir, "ops_test.go")
	b, err = os.ReadFile(test) // #nosec G304 -- a file this test copied
	if err != nil {
		t.Fatal(err)
	}
	edited = strings.Replace(string(b), `"Either is wrong"`, `"Either is not right"`, 1)
	if edited == string(b) {
		t.Fatal("the fixture changed; the edit no longer applies")
	}
	if err := os.WriteFile(test, []byte(edited), 0o600); err != nil { // #nosec G703 -- a file this test copied
		t.Fatal(err)
	}
	cached, progress = run(Options{CacheDir: cache, CacheMutants: true})
	if _, err := fmt.Sscanf(progress[strings.Index(progress, ": ")+2:], "%d mutants from the cache by what they depend on", &reused); err != nil {
		t.Fatalf("no mutant came from the cache after a test changed: %v\n%s", err, progress)
	}
	again = 0
	for _, m := range cached.Mutants {
		if m.Line == 10 || (m.Line >= 21 && m.Line <= 24) {
			again++
		}
	}
	if want := len(cached.Mutants) - again; reused != want {
		t.Errorf("reused %d mutants after TestEither changed, want %d\n%s", reused, want, progress)
	}
	fresh, _ = run(Options{})
	if got, want := outcomes(cached), outcomes(fresh); !reflect.DeepEqual(got, want) {
		t.Errorf("outcomes with the cache\n%v\nwithout it\n%v", got, want)
	}
}
