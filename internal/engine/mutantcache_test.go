package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

	// Go initializes variables in the order of their declarations, where
	// the references between them leave it a choice, and a mutant reached
	// while it does can end otherwise in the other order.
	const two = "package p\n\nvar a = next()\n\nvar b = next()\n"
	if declChanged(decls(t, two, false), decls(t, "package p\n\nvar b = next()\n\nvar a = next()\n", false)) == "" {
		t.Error("two variables swapped: hold = true, want false")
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
	reused, ok := reusedMutants(progress)
	if !ok {
		t.Fatalf("no mutant came from the cache:\n%s", progress)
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
	if reused, ok = reusedMutants(progress); !ok {
		t.Fatalf("no mutant came from the cache after a test changed:\n%s", progress)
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

func TestTestsOfRequiresCompleteCoverageDigests(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		edit func(*unit)
		want map[string]string
	}{
		{"covering tests", func(*unit) {}, map[string]string{"TestB": "b"}},
		{"suite reaches site", func(u *unit) { u.reach[0] = true }, map[string]string{"TestA": "a", "TestB": "b"}},
		{"whole suite", func(u *unit) { u.wholeSuite = true }, map[string]string{"TestA": "a", "TestB": "b"}},
		{"child processes", func(u *unit) { u.starters = []int{0} }, map[string]string{"TestA": "a", "TestB": "b"}},
		{"excluded test", func(u *unit) { u.excluded[0] = true }, nil},
		{"missing digest", func(u *unit) { u.digests = []string{"a"} }, nil},
		{"empty covering digest", func(u *unit) { u.digests[1] = "" }, nil},
		{"no covering tests", func(u *unit) { u.covering[0] = nil }, map[string]string{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB"}, digests: []string{"a", "b"}, excluded: []bool{false, false}, covering: [][]int{{1}}, reach: []bool{false}}
			c.edit(u)
			if got := u.testsOf(0); !reflect.DeepEqual(got, c.want) {
				t.Errorf("testsOf = %v, want %v", got, c.want)
			}
		})
	}
}

func TestEntryOfKeepsOnlyReusableOutcomes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		edit  func(*unit, *Mutant)
		want  bool
		alone bool
	}{
		{"survived", func(*unit, *Mutant) {}, true, false},
		{"kill confirmed alone", func(u *unit, m *Mutant) { m.Status = Killed; m.KilledBy = []string{"TestA"}; u.noteKilledAlone(1) }, true, true},
		{"suite kill", func(u *unit, m *Mutant) {
			m.Status = Killed
			m.KilledBy = []string{"TestA"}
			u.noteKilledAlone(1)
			m.SuiteOnly = true
		}, true, false},
		{"memory kill", func(u *unit, m *Mutant) {
			m.Status = Killed
			m.KilledBy = []string{"TestA"}
			u.noteKilledAlone(1)
			m.OutOfMemory = true
		}, true, false},
		{"unconfirmed kill", func(_ *unit, m *Mutant) { m.Status = Killed; m.KilledBy = []string{"TestA"} }, true, false},
		{"kill without named tests", func(u *unit, m *Mutant) { m.Status = Killed; u.noteKilledAlone(1) }, true, false},
		{"only the suite reaches the site", func(u *unit, m *Mutant) {
			u.reach[0], u.covering[0] = true, nil
			m.Status, m.SuiteOnly = Killed, true
			m.KilledBy = []string{"TestB"}
		}, false, false},
		{"missing key", func(u *unit, _ *Mutant) { delete(u.mutantKeys, 1) }, false, false},
		{"must run again", func(u *unit, _ *Mutant) { u.again = []int{1} }, false, false},
		{"not viable", func(_ *unit, m *Mutant) { m.Status = NotViable }, false, false},
		{"not covered", func(_ *unit, m *Mutant) { m.Status = NotCovered }, false, false},
		{"missing test digest", func(u *unit, _ *Mutant) { u.digests[1] = "" }, false, false},
		{"unknown killer", func(u *unit, m *Mutant) {
			m.Status = Killed
			m.KilledBy = []string{"TestMissing"}
			u.noteKilledAlone(1)
		}, false, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u := &unit{tests: []string{"TestA", "TestB"}, digests: []string{"a", "b"}, excluded: []bool{false, false}, covering: [][]int{{0, 1}}, reach: []bool{false}, mutantKeys: map[int]string{1: "key"}, mutantSites: map[int]int{1: 0}}
			m := Mutant{ID: 1, Status: Lived}
			c.edit(u, &m)
			e, ok := u.entryOf(m, false)
			if ok != c.want {
				t.Fatalf("entryOf = %+v, %t, want %t", e, ok, c.want)
			}
			if !ok {
				return
			}
			want := map[string]string{"TestA": "a", "TestB": "b"}
			if c.alone {
				want = map[string]string{"TestA": "a"}
			}
			if e.Alone != c.alone || !reflect.DeepEqual(e.Tests, want) || e.Status != m.Status || e.SuiteOnly != m.SuiteOnly || e.OutOfMemory != m.OutOfMemory || !reflect.DeepEqual(e.KilledBy, m.KilledBy) {
				t.Errorf("entry = %+v for %+v, want alone %t, tests %v", e, m, c.alone, want)
			}
		})
	}
}

func TestDeclChangedNamesTheFirstChange(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"import", "const", "type", "func", "fixed"} {
		for _, operation := range []string{"add", "remove", "edit", "unchanged"} {
			t.Run(kind+"/"+operation, func(t *testing.T) {
				t.Parallel()
				was, now := map[string]string{}, map[string]string{}
				if operation != "add" {
					was["src z.go var value,"] = kind + " old"
					was["src a.go var first,"] = kind + " old"
				}
				if operation != "remove" {
					now["src z.go var value,"] = kind + " old"
					now["src a.go var first,"] = kind + " old"
				}
				if operation == "edit" {
					now["src z.go var value,"] = kind + " new"
					now["src a.go var first,"] = kind + " new"
				}
				want := ""
				if operation == "edit" || kind == "fixed" && operation != "unchanged" {
					want = "a.go: var first"
				}
				if got := declChanged(was, now); got != want {
					t.Errorf("declChanged = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestOffsetOfCoveragePositions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		pos  coverage.Pos
		want int
	}{
		{coverage.Pos{Line: 0, Column: 1}, -1}, {coverage.Pos{Line: 1, Column: 1}, 0}, {coverage.Pos{Line: 2, Column: 3}, 12}, {coverage.Pos{Line: 3, Column: 1}, 24}, {coverage.Pos{Line: 4, Column: 1}, -1},
	} {
		if got := offsetOf([]int{0, 10, 24}, c.pos); got != c.want {
			t.Errorf("offsetOf(%+v) = %d, want %d", c.pos, got, c.want)
		}
	}
}

func TestMutantKeyTracksFunctionAndRelativeSite(t *testing.T) {
	t.Parallel()
	const src = "package p\nfunc F() int { return 1+2 }\n"
	file := filepath.Join(t.TempDir(), "p.go")
	makeUnit := func() *unit {
		start := strings.Index(src, "1+2")
		return &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}, sites: []mutant.Site{{File: file, Func: [2]int{10, len(src) - 1}, Start: start, End: start + 3, OpOffset: start + 1}}}
	}
	m := mutant.Mutant{Kind: mutant.ArithmeticBase, From: token.ADD, To: token.SUB}
	original := makeUnit().mutantKey("common", 0, m)
	for _, c := range []struct {
		name        string
		edit        func(*unit, *mutant.Mutant)
		common      string
		same, empty bool
	}{
		{"unchanged", func(*unit, *mutant.Mutant) {}, "common", true, false},
		{"common inputs", func(*unit, *mutant.Mutant) {}, "changed", false, false},
		{"outside a function", func(u *unit, _ *mutant.Mutant) { u.sites[0].Func = [2]int{} }, "common", false, true},
		{"function outside source", func(u *unit, _ *mutant.Mutant) { u.sites[0].Func[1] = len(src) + 1 }, "common", false, true},
		{"function at end of source", func(u *unit, _ *mutant.Mutant) { u.sites[0].Func[1] = len(src) }, "common", false, false},
		{"operator", func(_ *unit, m *mutant.Mutant) { m.To = token.MUL }, "common", false, false},
		{"site start", func(u *unit, _ *mutant.Mutant) { u.sites[0].Start++ }, "common", false, false},
		{"site end", func(u *unit, _ *mutant.Mutant) { u.sites[0].End++ }, "common", false, false},
		{"operator position", func(u *unit, _ *mutant.Mutant) { u.sites[0].OpOffset++ }, "common", false, false},
		{"function changed", func(u *unit, _ *mutant.Mutant) { u.pkg.Sources[file] = []byte(strings.Replace(src, "1+2", "2+2", 1)) }, "common", false, false},
		{"function moved", func(u *unit, _ *mutant.Mutant) {
			u.pkg.Sources[file] = []byte("\n" + src)
			s := &u.sites[0]
			s.Func[0]++
			s.Func[1]++
			s.Start++
			s.End++
			s.OpOffset++
		}, "common", true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			u, mut := makeUnit(), m
			c.edit(u, &mut)
			got := u.mutantKey(c.common, 0, mut)
			if (got == "") != c.empty || (got == original) != c.same {
				t.Errorf("key=%q, same=%t empty=%t; want same=%t empty=%t", got, got == original, got == "", c.same, c.empty)
			}
		})
	}
}

func TestDeclsDistinguishInitializersImportsAndMethods(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, src, changed string
		hold               bool
	}{
		{"dot import", "package p\nimport . \"fmt\"\n", "package p\n", false},
		{"cgo preamble", "package p\n// #define N 1\nimport \"C\"\n", "package p\n// #define N 2\nimport \"C\"\n", false},
		{"grouped constants", "package p\nconst ( A=iota; B )\n", "package p\n", false},
		{"blank declarations", "package p\nvar _=f()\nvar _=g()\n", "package p\nvar _=f()\nvar _=h()\n", false},
		{"test method", "package p\nfunc (x T) TestF() { f() }\n", "package p\nfunc (x T) TestF() { g() }\n", false},
		{"helper receiver", "package p\nfunc (x T) Help() {}\n", "package p\nfunc (x U) Help() {}\n", true},
		{"helper directive", "package p\n//go:noinline\nfunc help() {}\n", "package p\nfunc help() {}\n", false},
		{"ordinary helper comment", "package p\n// helper\nfunc help() {}\n", "package p\nfunc help() {}\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			was, now := decls(t, c.src, true), decls(t, c.changed, true)
			if got := declChanged(was, now) == ""; got != c.hold {
				t.Errorf("hold=%t, want %t; before=%v after=%v", got, c.hold, was, now)
			}
		})
	}
}

func TestFoldTestsKeepsMissingDigestsUnknown(t *testing.T) {
	t.Parallel()
	u := &unit{tests: []string{"TestA", "TestB", "TestC", "TestD"}, digests: []string{"a", "", "c"}}
	foldTests(u, map[string][]byte{"TestA": []byte("body"), "TestB": []byte("body"), "TestD": []byte("body")})
	if u.digests[0] == "a" || u.digests[0] == "" || u.digests[1] != "" || u.digests[2] != "c" {
		t.Fatalf("folded=%v", u.digests)
	}
	other := &unit{tests: []string{"TestA"}, digests: []string{"a"}}
	foldTests(other, map[string][]byte{"TestA": []byte("changed")})
	if other.digests[0] == u.digests[0] {
		t.Error("changed test body did not invalidate its digest")
	}
	for _, c := range []struct{ name, want string }{{"TestA", u.digests[0]}, {"TestB", ""}, {"TestC", "c"}, {"TestD", ""}, {"Missing", ""}} {
		if got := u.digestOf(c.name); got != c.want {
			t.Errorf("digestOf(%s)=%q, want %q", c.name, got, c.want)
		}
	}
	if u.holds(mutantEntry{}, 0) {
		t.Error("entry without test digests holds")
	}
}

func TestLoadMutantsInvalidatesChangedInputs(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		edit   func(*mutantFile)
		want   bool
		reason string
	}{
		{"unchanged", func(*mutantFile) {}, true, ""},
		{"different common inputs", func(f *mutantFile) { f.Common = "old" }, false, "go.mod, the flags"},
		{"changed declaration", func(f *mutantFile) { f.Decls = map[string]string{"src p.go var x,": "fixed old"} }, false, "p.go: var x changed"},
		{"changed file input", func(f *mutantFile) { f.InputsHash = "old" }, false, "a file or variable the tests read changed"},
		{"missing inputs hash", func(f *mutantFile) { f.InputsHash = "" }, false, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var progress notes
			cache, mod := t.TempDir(), t.TempDir()
			r := newRunner(Options{CacheDir: cache, Observer: &progress}, "", 1)
			r.self = "self"
			u := &unit{pkg: &load.Package{ImportPath: "example.com/p", ModuleDir: mod}, mutantCommon: "common", decls: map[string]string{"src p.go var x,": "fixed new"}}
			f := mutantFile{Common: "common", Decls: u.decls, InputsHash: (testInputs{}).hash(mod), Mutants: map[string]mutantEntry{"key": {Status: Lived}}}
			c.edit(&f)
			b, err := json.Marshal(f)
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(cache, mutantCacheName(r.self, u.pkg.ImportPath)+".json"), string(b))
			got, ok := r.loadMutants(u)
			if ok != c.want {
				t.Fatalf("loadMutants=%+v,%t, want %t", got, ok, c.want)
			}
			if ok && !reflect.DeepEqual(got, f) {
				t.Errorf("loaded=%+v, want %+v", got, f)
			}
			if c.reason != "" && !strings.Contains(progress.String(), c.reason) {
				t.Errorf("note=%q, want %q", progress.String(), c.reason)
			}
		})
	}
}

func TestHashBuildFileSeparatesDeclarationsTestBodiesAndDependencies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	testFile := filepath.Join(dir, "p_test.go")
	dep := filepath.Join(t.TempDir(), "p.go")
	write(t, testFile, "package p\nfunc TestA(t *testing.T) { f() }\nfunc helper() { g() }\n")
	write(t, dep, "package q\nfunc F() { f() }\n")
	u := &unit{pkg: &load.Package{Dir: dir, ModuleDir: dir, Sources: map[string][]byte{file: []byte("package p\nconst N=1\nfunc F() { f() }\n")}}, decls: map[string]string{}}
	tests := map[string][]byte{"TestA": nil}
	h := sha256.New()
	empty := hex.EncodeToString(h.Sum(nil))
	if err := hashBuildFile(u, h, file, tests); err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(h.Sum(nil)) != empty || len(u.decls) != 1 || u.decls["src p.go const N,"] == "" {
		t.Fatalf("own source: declarations=%v, hash=%x", u.decls, h.Sum(nil))
	}
	if err := hashBuildFile(u, h, testFile, tests); err != nil {
		t.Fatal(err)
	}
	if len(tests["TestA"]) == 0 || u.decls["test p_test.go func helper"] == "" || hex.EncodeToString(h.Sum(nil)) != empty {
		t.Fatalf("test file: declarations=%v, tests=%v, hash=%x", u.decls, tests, h.Sum(nil))
	}
	if err := hashBuildFile(u, h, dep, tests); err != nil {
		t.Fatal(err)
	}
	if hex.EncodeToString(h.Sum(nil)) == empty {
		t.Error("dependency content not hashed")
	}
	if err := hashBuildFile(u, h, filepath.Join(dir, "missing"), tests); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing file error=%v", err)
	}
}

func TestStoreMutantsPreservesReusedEntriesAndDropsUncacheableOnes(t *testing.T) {
	t.Parallel()
	cache, mod := t.TempDir(), t.TempDir()
	r := newRunner(Options{CacheDir: cache}, "", 1)
	r.self = "self"
	reused := mutantEntry{Status: Killed, KilledBy: []string{"TestA"}, Alone: true, Tests: map[string]string{"TestA": "a"}}
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p", ModuleDir: mod}, mutantCommon: "common", tests: []string{"TestA"}, digests: []string{"a"}, excluded: []bool{false}, reach: []bool{false}, covering: [][]int{{0}}, mutantKeys: map[int]string{1: "reused", 2: "new", 3: "invalid"}, mutantSites: map[int]int{1: 0, 2: 0, 3: 0}, reusedEntries: map[int]mutantEntry{1: reused}, decls: map[string]string{"src p.go const N,": "const abc"}}
	res := Package{Mutants: []Mutant{{ID: 1, Status: Killed}, {ID: 2, Status: Lived}, {ID: 3, Status: NotViable}, {ID: 4, Status: Killed}}}
	if err := r.storeMutants(u, res); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(cache, mutantCacheName(r.self, u.pkg.ImportPath)+".json")) // #nosec G304 -- the cache file this test wrote.
	if err != nil {
		t.Fatal(err)
	}
	var got mutantFile
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	want := mutantFile{Common: "common", Decls: u.decls, InputsHash: (testInputs{}).hash(mod), Mutants: map[string]mutantEntry{"reused": reused, "new": {Status: Lived, Tests: map[string]string{"TestA": "a"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("stored=%+v, want %+v", got, want)
	}
	// The next run replaces the old outcomes, including ones no longer present.
	if err := r.storeMutants(u, Package{}); err != nil {
		t.Fatal(err)
	}
	stored, ok := r.loadMutants(u)
	if !ok || len(stored.Mutants) != 0 {
		t.Errorf("replacement=%+v,%t", stored, ok)
	}
}

func TestSurvivorCacheDeclarationDiagnostics(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ name, before, after, reason string }{
		{"initialization", "func init() { f() }", "func init() { g() }", "f.go: func init 0"},
		{"test main", "func TestMain(m *testing.M) { m.Run() }", "func TestMain(m *testing.M) { prepare(); m.Run() }", "f.go: func TestMain 0"},
		{"multiple variable names", "var A,B = 1,2", "var A,B = 1,3", "f.go: var A,B"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			scan := func(body string) map[string]string {
				out := map[string]string{}
				if err := declsOf(out, "test f.go", []byte("package p\n"+body), map[string][]byte{}); err != nil {
					t.Fatal(err)
				}
				return out
			}
			was, now := scan(c.before), scan(c.after)
			if got := declChanged(was, now); got != c.reason {
				t.Errorf("invalidation reason=%q, want %q", got, c.reason)
			}
		})
	}
}

func TestSurvivorCacheSemicolonsAndLiteralChanges(t *testing.T) {
	t.Parallel()
	base := decls(t, "package p\nfunc helper() {\nf(1)\ng(2)\n}\n", true)
	if got := declChanged(base, decls(t, "package p; func helper() { f(1); g(2); };", true)); got != "" {
		t.Errorf("explicit semicolons invalidated cache: %s", got)
	}
	if got := declChanged(base, decls(t, "package p\nfunc helper() {\nf(3)\ng(2)\n}\n", true)); got == "" {
		t.Error("changed literal reused the cache")
	}
}

func TestSurvivorCacheEmbeddedData(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "data.txt")
	u := &unit{pkg: &load.Package{Dir: dir, ModuleDir: dir}, decls: map[string]string{}}
	var sums []string
	for _, data := range []string{"not Go source", "changed data"} {
		write(t, file, data)
		h := sha256.New()
		if err := hashBuildFile(u, h, file, nil); err != nil {
			t.Fatal(err)
		}
		sums = append(sums, hex.EncodeToString(h.Sum(nil)))
	}
	if sums[0] == sums[1] || len(u.decls) != 0 {
		t.Errorf("embedded data not hashed as bytes: %v, %v", sums, u.decls)
	}
}

func TestSurvivorCacheRejectsPartlyDecodedJSON(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	r := newRunner(Options{CacheDir: dir}, "", 1)
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p", ModuleDir: dir}}
	data := fmt.Sprintf(`{"inputsHash":%q,"mutants":"not a map"}`, (testInputs{}).hash(dir))
	write(t, filepath.Join(dir, mutantCacheName(r.self, u.pkg.ImportPath)+".json"), data)
	if f, ok := r.loadMutants(u); ok {
		t.Fatalf("partly decoded cache accepted: %+v", f)
	}
}

func TestSurvivorBlockDigestBounds(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	file := filepath.Join(dir, "p.go")
	for _, c := range []struct {
		name, span string
		changed    bool
	}{
		{"starts at first byte", "1.1,1.4", true},
		{"ends at source length", "1.2,1.4", true},
		{"missing line", "2.1,2.2", false},
		{"reversed range", "1.3,1.2", false},
		{"past source end", "1.1,1.5", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			lines, err := coverage.Parse([]byte("mode: count\np/p.go:"+c.span+" 1 1\n"), "p", dir)
			if err != nil {
				t.Fatal(err)
			}
			digest := func(src string) string {
				u := &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}}
				u.lines = lineStarts(u.pkg.Sources)
				return blockDigest(u, lines)
			}
			if got := digest("abc") != digest("xyz"); got != c.changed {
				t.Errorf("changed=%t want %t", got, c.changed)
			}
		})
	}
}

// reusedMutants reads how many mutants progress says came from the cache.
// It looks for that line alone: on a slow machine a line that names what
// is still running can come first.
func reusedMutants(progress string) (int, bool) {
	for line := range strings.SplitSeq(progress, "\n") {
		_, rest, found := strings.Cut(line, ": ")
		var n int
		if _, err := fmt.Sscanf(rest, "%d mutants from the cache by what they depend on", &n); found && err == nil {
			return n, true
		}
	}
	return 0, false
}

func TestReusedMutantsSkipsTheLinesBeforeIt(t *testing.T) {
	t.Parallel()
	progress := "no mutant finished in the last 1m0s; still running: example.com/ops: build for 59s\nexample.com/ops: 23 mutants from the cache by what they depend on\n"
	if n, ok := reusedMutants(progress); !ok || n != 23 {
		t.Errorf("reusedMutants = %d, %t, want 23, true", n, ok)
	}
	if _, ok := reusedMutants("example.com/ops: build for 59s\n"); ok {
		t.Error("reusedMutants found a count in progress without one")
	}
}

func TestMutantCacheDetectsReorderedIotaConstants(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/p\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "p_test.go"), "package p\nimport \"testing\"\nfunc TestAdd(t *testing.T) { if Add(3,B)!=3+B { t.Fatal() } }\n")
	opts := Options{Dir: dir, Patterns: []string{"."}, Workers: 1, CacheDir: t.TempDir(), CacheMutants: true}
	for _, tc := range []struct {
		specs string
		want  Status
	}{
		{"A = iota\nB = iota", Killed},
		{"A  =  iota\nB = iota", Killed},
		{"B = iota\nA = iota", Lived},
	} {
		write(t, filepath.Join(dir, "p.go"), "package p\nconst (\n"+tc.specs+"\n)\nfunc Add(a,b int) int { return a+b }\n")
		pkgs, err := Run(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 || pkgs[0].Mutants[0].Status != tc.want {
			t.Fatalf("after %q: want %s, got %+v", tc.specs, tc.want, pkgs)
		}
	}
}

func TestMatrixCacheIncludesNewKillingTest(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/p\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "p.go"), "package p\nfunc Add(a,b int) int { return a+b }\n")
	const base = "package p\nimport \"testing\"\nfunc TestA(t *testing.T) { if Add(2,1)!=3 { t.Fatal() } }\n"
	test := filepath.Join(dir, "p_test.go")
	write(t, test, base)
	opts := Options{Dir: dir, Patterns: []string{"."}, Workers: 1, CacheDir: t.TempDir(), CacheMutants: true, Matrix: true}
	run := func(want []string) {
		t.Helper()
		pkgs, err := Run(t.Context(), opts)
		if err != nil {
			t.Fatal(err)
		}
		if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 || !reflect.DeepEqual(pkgs[0].Mutants[0].KilledBy, want) {
			t.Fatalf("want kills by %v, got %+v", want, pkgs)
		}
	}
	run([]string{"TestA"})
	write(t, test, base+"func TestB(t *testing.T) { if Add(3,2)!=5 { t.Fatal() } }\n")
	run([]string{"TestA", "TestB"})
}

// TestBlockDigestFollowsWhatNoBlockHolds: coverage counts a case from
// after its colon and a function from its brace, so the labels of a switch
// and the parameters of a function are in no block. An edit to them in a
// function the test ran changes what the test does all the same.
func TestBlockDigestFollowsWhatNoBlockHolds(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator), "m", "p")
	file := filepath.Join(dir, "p.go")
	const blocks = "example.com/p/p.go:3.20,4.11 1 1\nexample.com/p/p.go:5.13,6.14 1 1\nexample.com/p/p.go:8.2,8.14 1 0\nexample.com/p/p.go:11.20,12.11 1 0\nexample.com/p/p.go:13.10,14.14 1 0\nexample.com/p/p.go:16.2,16.14 1 0\n"
	digest := func(src string) string {
		u := &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}}
		u.lines = lineStarts(u.pkg.Sources)
		lines, err := coverage.Parse([]byte("mode: count\n"+blocks), "example.com/p", dir)
		if err != nil {
			t.Fatal(err)
		}
		return blockDigest(u, lines)
	}
	const src = "package p\n\nfunc F(x int) bool {\n\tswitch x {\n\tcase 0, 1:\n\t\treturn true\n\t}\n\treturn false\n}\n\nfunc G(x int) bool {\n\tswitch x {\n\tcase 7:\n\t\treturn true\n\t}\n\treturn false\n}\n"
	for name, edit := range map[string][2]string{
		"a case label":   {"case 0, 1:", "case 9, 1:"},
		"a parameter":    {"func F(x int) bool", "func F(x int8) bool"},
		"a switch value": {"switch x {\n\tcase 0", "switch y := x; y {\n\tcase 0"},
	} {
		if digest(src) == digest(strings.Replace(src, edit[0], edit[1], 1)) {
			t.Errorf("an edit to %s of the function the test ran left its digest as it was", name)
		}
	}
	if digest(src) != digest(strings.Replace(src, "case 7:", "case 8:", 1)) {
		t.Error("an edit to a case label of a function the test never ran changed its digest")
	}
}

// TestDeclsFollowWhatAnExampleMustPrint: the comment that ends an example
// says what it must print, and in which order.
func TestDeclsFollowWhatAnExampleMustPrint(t *testing.T) {
	t.Parallel()
	const src = "package p\n\nimport \"fmt\"\n\nfunc ExampleF() {\n\tfmt.Println(\"a\")\n\tfmt.Println(\"b\")\n\t// Output:\n\t// a\n\t// b\n}\n\nfunc TestF(t *testing.T) {\n\t// A note.\n}\n"
	sums := func(src string) map[string][]byte {
		tests := map[string][]byte{"ExampleF": nil, "TestF": nil}
		if err := declsOf(map[string]string{}, "f_test.go", []byte(src), tests); err != nil {
			t.Fatal(err)
		}
		return tests
	}
	was := sums(src)
	now := sums(strings.Replace(src, "// Output:", "// Unordered output:", 1))
	if reflect.DeepEqual(was["ExampleF"], now["ExampleF"]) {
		t.Error("an example that may now print in any order kept its hash")
	}
	now = sums(strings.Replace(src, "// A note.", "// Another note.", 1))
	if !reflect.DeepEqual(was["TestF"], now["TestF"]) {
		t.Error("a comment in a test changed its hash")
	}
}

// TestDeclsFollowTheDirectivesInsideAGroup: each variable of a group has
// its own //go:embed, and two swapped give each the other file.
func TestDeclsFollowTheDirectivesInsideAGroup(t *testing.T) {
	t.Parallel()
	const src = "package p\n\nimport _ \"embed\"\n\nvar (\n\t//go:embed off.txt\n\ta string\n\t//go:embed on.txt\n\tb string\n)\n"
	swapped := strings.NewReplacer("off.txt", "on.txt", "on.txt", "off.txt").Replace(src)
	if declChanged(decls(t, src, false), decls(t, swapped, false)) == "" {
		t.Error("two swapped //go:embed directives of one group hold the outcomes")
	}
}

// TestDeclChangedFollowsAFunctionMovedToAnotherTestFile: a helper that went
// from one test file and came in another is the same helper only when its
// text is.
func TestDeclChangedFollowsAFunctionMovedToAnotherTestFile(t *testing.T) {
	t.Parallel()
	const helper = "package p\n\nfunc strict() bool { return false }\n"
	const empty = "package p\n"
	both := func(a, b string) map[string]string {
		out := map[string]string{}
		for name, src := range map[string]string{"test a_test.go": a, "test b_test.go": b} {
			if err := declsOf(out, name, []byte(src), map[string][]byte{}); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	was := both(helper, empty)
	if got := declChanged(was, both(empty, helper)); got != "" {
		t.Errorf("a helper moved as it is: %q changed", got)
	}
	if declChanged(was, both(empty, strings.Replace(helper, "false", "true", 1))) == "" {
		t.Error("a helper moved and changed holds the outcomes")
	}
}

// TestDeclChangedFollowsAnImportThatNamesAnotherPackage: code that says
// rand.IntN stays the same text when its file imports another rand.
func TestDeclChangedFollowsAnImportThatNamesAnotherPackage(t *testing.T) {
	t.Parallel()
	const src = "package p\n\nimport (\n\t\"fmt\"\n\t\"math/rand\"\n)\n\nfunc F() { fmt.Println(rand.Int()) }\n"
	was := decls(t, src, false)
	for name, c := range map[string]struct {
		old, new string
		hold     bool
	}{
		"another path under the same name":  {`"math/rand"`, `"math/rand/v2"`, false},
		"another path under the same alias": {`"math/rand"`, `rand "crypto/rand"`, false},
		"an alias for the same path":        {`"math/rand"`, `rand "math/rand"`, true},
		"one import more":                   {`"fmt"`, "\"fmt\"\n\t\"os\"", true},
	} {
		if got := declChanged(was, decls(t, strings.Replace(src, c.old, c.new, 1), false)) == ""; got != c.hold {
			t.Errorf("%s: hold = %t, want %t", name, got, c.hold)
		}
	}
}

// TestDeclsOfKeepsBothTestsOfOneName: a package and its external test
// package may each hold a test of the same name, and both run. A change to
// either is a change of that name's tests, whichever file is read last.
func TestDeclsOfKeepsBothTestsOfOneName(t *testing.T) {
	t.Parallel()
	hashOf := func(inner string) string {
		t.Helper()
		tests := map[string][]byte{"TestAdd": nil}
		for _, f := range [][2]string{
			{"test a_test.go", "package p\nfunc TestAdd(t *testing.T) { " + inner + " }\n"},
			{"test b_test.go", "package p_test\nfunc TestAdd(t *testing.T) { _ = 1 }\n"},
		} {
			if err := declsOf(map[string]string{}, f[0], []byte(f[1]), tests); err != nil {
				t.Fatal(err)
			}
		}
		return string(tests["TestAdd"])
	}
	if hashOf("_ = Add(2, 1)") == hashOf("if Add(2, 1) != 3 { t.Fatal() }") {
		t.Error("a change to the test read first left the hash of the name as it was")
	}
}

// TestRunKeepsTheMutantsAPartOfThemLeftOut: a run of one shard, or of the
// lines of a diff, stores the outcomes of its own mutants and keeps those
// of the others, so the next run of them all still finds them.
func TestRunKeepsTheMutantsAPartOfThemLeftOut(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "ops"))); err != nil {
		t.Fatal(err)
	}
	cache, control := t.TempDir(), t.TempDir()
	// The key of the package holds every file of its directory and the
	// outcomes of the mutants do not, so a new note misses the first and
	// leaves the second to answer.
	run := func(note string, opts Options) int {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte(note), 0o600); err != nil {
			t.Fatal(err)
		}
		var progress notes
		opts.Dir, opts.Patterns, opts.Workers, opts.MemoryLimit, opts.Observer = dir, []string{"."}, 2, 1<<30, &progress
		opts.CacheMutants = true
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		reused, _ := reusedMutants(progress.String())
		return reused
	}
	run("first", Options{CacheDir: cache})
	if err := os.CopyFS(control, os.DirFS(cache)); err != nil {
		t.Fatal(err)
	}
	want := run("second", Options{CacheDir: control})
	if want == 0 {
		t.Fatal("a run of every mutant reused none of the first run's")
	}
	if part := run("third", Options{CacheDir: cache, Shard: Shard{Index: 1, Count: 2}}); part == 0 || part >= want {
		t.Fatalf("the shard reused %d mutants of %d", part, want)
	}
	if got := run("fourth", Options{CacheDir: cache}); got != want {
		t.Errorf("after a run of one shard, a run of every mutant reused %d, want %d", got, want)
	}
	// A run of the lines a diff names leaves the others out as a shard does.
	first := func(_ string, line int) bool { return line < 50 }
	if part := run("fifth", Options{CacheDir: cache, Include: first}); part == 0 || part >= want {
		t.Fatalf("the run of some lines reused %d mutants of %d", part, want)
	}
	if got := run("sixth", Options{CacheDir: cache}); got != want {
		t.Errorf("after a run of some lines, a run of every mutant reused %d, want %d", got, want)
	}
}

// TestLeftOutDropsWhatADeclarationThatWentMayHaveFed: the outcome of a
// mutant a part of the run left out stays only while the declarations
// stand as they were stored. A constant may go without running every
// mutant again, because no code that stayed uses it, and a function left
// out did not stay: it may come back as it was, with a constant of
// another value.
func TestLeftOutDropsWhatADeclarationThatWentMayHaveFed(t *testing.T) {
	t.Parallel()
	stored := mutantFile{
		Decls:   map[string]string{"a.go D": "const 1", "a.go T": "type 2"},
		Mutants: map[string]mutantEntry{"mine": {Status: Lived}, "other": {Status: Lived}},
	}
	keys := map[int]string{1: "mine"}
	if got := leftOut(stored, keys, stored.Decls, true); len(got) != 1 || got["other"].Status != Lived {
		t.Errorf("with the declarations as stored, left out %v, want the other mutant", got)
	}
	if got := leftOut(stored, keys, map[string]string{"a.go T": "type 2"}, true); len(got) != 0 {
		t.Errorf("with a constant gone, left out %v, want none", got)
	}
	if got := leftOut(stored, keys, stored.Decls, false); len(got) != 0 {
		t.Errorf("in a run of every mutant, left out %v, want none", got)
	}
}

// TestRunKeepsApproximateResultsOutOfThePlainCache: a result that
// --cache-mutants put together from what each mutant depends on is an
// approximation, and --cache alone is how a user checks it. A run with
// --cache alone must not read such a result back as its own.
func TestRunKeepsApproximateResultsOutOfThePlainCache(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "ops"))); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	run := func(opts Options) string {
		t.Helper()
		var progress notes
		opts.Dir, opts.Patterns, opts.Workers, opts.MemoryLimit, opts.Observer = dir, []string{"."}, 2, 1<<30, &progress
		opts.CacheDir = cache
		if _, err := Run(context.Background(), opts); err != nil {
			t.Fatal(err)
		}
		return progress.String()
	}
	run(Options{CacheMutants: true})
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("notes\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if progress := run(Options{CacheMutants: true}); !strings.Contains(progress, "by what they depend on") {
		t.Fatalf("the second run reused no mutant:\n%s", progress)
	}
	if progress := run(Options{}); strings.Contains(progress, "from the cache") {
		t.Errorf("--cache alone read back what --cache-mutants stored:\n%s", progress)
	}
	if progress := run(Options{}); !strings.Contains(progress, "from the cache") {
		t.Errorf("--cache alone did not read back its own result:\n%s", progress)
	}
	if progress := run(Options{CacheMutants: true}); !strings.Contains(progress, "from the cache") {
		t.Errorf("--cache-mutants did not read back its own result:\n%s", progress)
	}
}

// TestBlockDigestFollowsWhatComesAfterAFunctionLiteral: coverage ends the
// block of a statement at the brace of a function literal in it, and the
// block of the literal at its closing brace. What the statement holds after
// that, the arguments the literal is called with, is in neither.
func TestBlockDigestFollowsWhatComesAfterAFunctionLiteral(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(string(filepath.Separator), "m", "p")
	file := filepath.Join(dir, "p.go")
	const blocks = "example.com/p/p.go:3.14,4.25 1 1\nexample.com/p/p.go:4.25,4.37 1 1\nexample.com/p/p.go:7.14,8.25 1 0\nexample.com/p/p.go:8.25,8.37 1 0\n"
	digest := func(src string) string {
		u := &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}}
		u.lines = lineStarts(u.pkg.Sources)
		lines, err := coverage.Parse([]byte("mode: count\n"+blocks), "example.com/p", dir)
		if err != nil {
			t.Fatal(err)
		}
		return blockDigest(u, lines)
	}
	const src = "package p\n\nfunc N() int {\n\treturn func(x int) int { return x }(1)\n}\n\nfunc M() int {\n\treturn func(x int) int { return x }(5)\n}\n"
	if digest(src) == digest(strings.Replace(src, "}(1)", "}(0)", 1)) {
		t.Error("an edit to the argument of a literal the test called left its digest as it was")
	}
	if digest(src) != digest(strings.Replace(src, "}(5)", "}(6)", 1)) {
		t.Error("an edit to the argument of a literal the test never called changed its digest")
	}
}

// TestStoredKillDoesNotHoldOnceItsTestIsFlaky: a kill by a test that fails
// now and then without a mutant counts only when it repeats. One stored
// before the test showed that was held to less, so it runs again.
func TestStoredKillDoesNotHoldOnceItsTestIsFlaky(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests: []string{"TestA", "TestB"}, digests: []string{"a", "b"},
		excluded: []bool{false, false}, covering: [][]int{{0, 1}}, reach: []bool{false},
		sites: []mutant.Site{{}},
	}
	killedByA := mutantEntry{Status: Killed, KilledBy: []string{"TestA"}, Alone: true, Tests: map[string]string{"TestA": "a"}}
	killedByB := mutantEntry{Status: Killed, KilledBy: []string{"TestB"}, Alone: true, Tests: map[string]string{"TestB": "b"}}
	lived := mutantEntry{Status: Lived, Tests: map[string]string{"TestA": "a", "TestB": "b"}}
	u.markFlaky([]string{"TestA"})
	if u.holds(killedByA, 0) {
		t.Error("a kill by TestA still holds after TestA turned out flaky")
	}
	if !u.holds(killedByB, 0) || !u.holds(lived, 0) {
		t.Error("outcomes that rest on no failure of the flaky test stopped holding")
	}
}

// TestMutantKeyTellsTwoFunctionsOfTheSameTextApart: a file can declare
// init more than once, with the same text, and the two run at different
// times. Their mutants are two mutants, each with its own outcome.
func TestMutantKeyTellsTwoFunctionsOfTheSameTextApart(t *testing.T) {
	t.Parallel()
	const fn = "func init() { x++ }"
	const src = "package p\n\nvar x int\n\n" + fn + "\n\nfunc init() { x = 0 }\n\n" + fn + "\n"
	file := filepath.Join(t.TempDir(), "p.go")
	first, second := strings.Index(src, fn), strings.LastIndex(src, fn)
	site := func(at int) mutant.Site {
		op := at + strings.Index(fn, "++")
		return mutant.Site{File: file, Func: [2]int{at, at + len(fn)}, Start: op - 1, End: op + 2, OpOffset: op}
	}
	keys := func(src string, sites ...mutant.Site) []string {
		u := &unit{pkg: &load.Package{Sources: map[string][]byte{file: []byte(src)}}, sites: sites}
		var out []string
		for s := range sites {
			out = append(out, u.mutantKey("common", s, mutant.Mutant{Kind: mutant.IncrementDecrement, From: token.INC, To: token.DEC}))
		}
		return out
	}
	both := keys(src, site(first), site(second))
	if both[0] == both[1] {
		t.Error("the mutants of two init functions of the same text have one key")
	}
	// A line added above moves both functions and changes neither key.
	if moved := keys("\n"+src, site(first+1), site(second+1)); !slices.Equal(moved, both) {
		t.Error("the keys changed when the functions moved down a line")
	}
}

// TestFuncHeadsKeepOneTailForAStatementOfManyLiterals: a table of function
// literals is one statement, and what follows its first literal holds what
// follows the others. A tail for each would grow with the square of the
// table.
func TestFuncHeadsKeepOneTailForAStatementOfManyLiterals(t *testing.T) {
	t.Parallel()
	var src strings.Builder
	src.WriteString("package p\n\nfunc F() []func() int {\n\treturn []func() int{\n")
	for range 200 {
		src.WriteString("\t\tfunc() int { return 1 },\n")
	}
	src.WriteString("\t}\n}\n")
	heads := funcHeads([]byte(src.String()))
	if len(heads) != 1 || len(heads[0].text) > 3*src.Len() {
		t.Errorf("the head of F holds %d bytes for a source of %d", len(heads[0].text), src.Len())
	}
}

// TestStoredOutcomeDoesNotHoldForASiteOnlyTheSuiteReaches: what a test ran
// alone leaves out the code the suite ran on its way to such a site.
func TestStoredOutcomeDoesNotHoldForASiteOnlyTheSuiteReaches(t *testing.T) {
	t.Parallel()
	u := &unit{
		tests: []string{"TestA"}, digests: []string{"a"}, excluded: []bool{false},
		covering: [][]int{nil}, reach: []bool{true}, sites: []mutant.Site{{}},
	}
	killed := mutantEntry{Status: Killed, KilledBy: []string{"TestA"}, Alone: true, Tests: map[string]string{"TestA": "a"}}
	if u.holds(killed, 0) {
		t.Error("a stored kill holds for a site only the suite reaches")
	}
	u.covering[0], u.reach[0] = []int{0}, false
	if !u.holds(killed, 0) {
		t.Error("the same kill does not hold for a site TestA reaches alone")
	}
}
