package load

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/tools/go/packages"

	"github.com/nao1215/gomagi/internal/mutant"
)

func TestPackages(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	p := pkgs[0]
	if p.ImportPath != "example.com/calc" || p.ModulePath != "example.com/calc" {
		t.Errorf("package = %q in module %q", p.ImportPath, p.ModulePath)
	}
	if p.Dir != dir || p.ModuleDir != dir {
		t.Errorf("dir = %q, module dir = %q, want %q", p.Dir, p.ModuleDir, dir)
	}
	if _, ok := p.Sources[filepath.Join(dir, "calc.go")]; !ok || len(p.Sources) != 1 {
		t.Errorf("sources = %d files, want calc.go only", len(p.Sources))
	}
	if n := mutant.Count(p.Sites); n != 26 {
		t.Errorf("mutants = %d, want 26", n)
	}
}

func TestPackagesKeepsTheSitesIncludeAccepts(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{Lines: func(_ string, line int) bool { return line == 13 }})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs[0].Sites) == 0 {
		t.Fatal("no site on line 13")
	}
	for _, s := range pkgs[0].Sites {
		if s.Line != 13 {
			t.Errorf("a site on line %d is kept", s.Line)
		}
	}
}

// TestPackagesKeepsTheKindsTheFilterAccepts: a site loses the mutants of
// the kinds left out, and a site left with none goes.
func TestPackagesKeepsTheKindsTheFilterAccepts(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "ops"))
	if err != nil {
		t.Fatal(err)
	}
	all, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	left := Filter{Kinds: func(k mutant.Kind) bool { return k != mutant.RemoveSelfAssignments && k != mutant.InvertBitwise }}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", left)
	if err != nil {
		t.Fatal(err)
	}
	count := func(sites []mutant.Site) map[mutant.Kind]int {
		n := map[mutant.Kind]int{}
		for _, s := range sites {
			if len(s.Mutants) == 0 {
				t.Errorf("a site at %d:%d has no mutant left", s.Line, s.Column)
			}
			for _, m := range s.Mutants {
				n[m.Kind]++
			}
		}
		return n
	}
	before, after := count(all[0].Sites), count(pkgs[0].Sites)
	if before[mutant.RemoveSelfAssignments] == 0 || before[mutant.InvertBitwise] == 0 || before[mutant.InvertAssignments] == 0 {
		t.Fatalf("the fixture lacks a kind: %v", before)
	}
	want := maps.Clone(before)
	delete(want, mutant.RemoveSelfAssignments)
	delete(want, mutant.InvertBitwise)
	if !maps.Equal(after, want) {
		t.Errorf("kinds = %v, want %v", after, want)
	}
}

func TestPackagesErrors(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	empty := t.TempDir()
	if err := os.WriteFile(filepath.Join(empty, "go.mod"), []byte("module example.com/empty\n\ngo 1.26\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(empty, "docs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := Packages(context.Background(), empty, []string{"./..."}, "", Filter{}); !errors.Is(err, errNoPackages) {
		t.Errorf("a module without Go files: err = %v, want errNoPackages", err)
	}
	if _, err := Packages(context.Background(), dir, []string{"./missing"}, "", Filter{}); err == nil {
		t.Error("a missing directory: err = nil, want an error")
	}
}

// TestPackagesStopsWhenCancelled: loading ran the go command without the
// context, so an interrupt waited for it.
func TestPackagesStopsWhenCancelled(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Packages(ctx, dir, []string{"."}, "", Filter{}); !errors.Is(err, context.Canceled) {
		t.Errorf("Packages after cancel = %v, want context.Canceled", err)
	}
}

// writeModule writes files, by path relative to a new temporary directory,
// and returns the directory.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestPackagesLoadsTheFilesOfTheBuildTags(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, map[string]string{
		"go.mod":   "module example.com/tagged\n\ngo 1.26\n",
		"plain.go": "package tagged\n\n// F adds one.\nfunc F(x int) int { return x + 1 }\n",
		"extra.go": "//go:build extra\n\npackage tagged\n\n// G subtracts one.\nfunc G(x int) int { return x - 1 }\n",
	})
	cases := []struct {
		tags  string
		files []string
	}{
		{tags: "", files: []string{"plain.go"}},
		{tags: "extra", files: []string{"extra.go", "plain.go"}},
	}
	for _, c := range cases {
		pkgs, err := Packages(context.Background(), dir, []string{"."}, c.tags, Filter{})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for path := range pkgs[0].Sources {
			got = append(got, filepath.Base(path))
		}
		slices.Sort(got)
		if !slices.Equal(got, c.files) {
			t.Errorf("tags %q: sources %v, want %v", c.tags, got, c.files)
		}
	}
}

// TestPackagesSkipsAPackageWithOnlyTests: a directory of test files only
// comes first in ./... and must not end the packages after it.
func TestPackagesSkipsAPackageWithOnlyTests(t *testing.T) {
	t.Parallel()
	dir := writeModule(t, map[string]string{
		"go.mod":      "module example.com/m\n\ngo 1.26\n",
		"a/a_test.go": "package a\n",
		"b/b.go":      "package b\n\n// F adds one.\nfunc F(x int) int { return x + 1 }\n",
	})
	pkgs, err := Packages(context.Background(), dir, []string{"./..."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 || pkgs[0].ImportPath != "example.com/m/b" {
		t.Errorf("packages %+v, want example.com/m/b only", pkgs)
	}
}

// TestPackagesOutsideAModule: in GOPATH mode a package has no module, and
// its directory stands for the module's.
func TestPackagesOutsideAModule(t *testing.T) {
	t.Setenv("GO111MODULE", "off")
	dir := writeModule(t, map[string]string{
		"gp.go": "package gp\n\nconst name = \"onions\"\n\n// F adds one.\nfunc F(x int) int { return x + 1 }\n\n// Buffer has a constant capacity that turns negative with 5 - len(name).\nfunc Buffer() []byte { return make([]byte, 0, 5+len(name)) }\n",
	})
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", Filter{})
	if err != nil {
		t.Fatal(err)
	}
	p := pkgs[0]
	if p.ModuleDir != dir || p.ModulePath != "" || p.GoVersion != "" {
		t.Errorf("module dir %q, path %q, go %q, want %q, \"\", \"\"", p.ModuleDir, p.ModulePath, p.GoVersion, dir)
	}
	notViable := map[int]bool{}
	for _, s := range p.Sites {
		for _, m := range s.Mutants {
			notViable[s.Line] = m.NotViable
		}
	}
	if want := map[int]bool{6: false, 9: true}; !maps.Equal(notViable, want) {
		t.Errorf("not viable by line %v, want %v", notViable, want)
	}
}

// TestPackagesInANestedModule: a directory under the module that has its own
// go.mod belongs to another module. Named from the outer module, it loads
// when go.work lists that module, and otherwise fails with an error that
// names the module's directory and how to reach it.
func TestPackagesInANestedModule(t *testing.T) {
	t.Parallel()
	nested := map[string]string{
		"go.mod":                  "module example.com/outer\n\ngo 1.26\n",
		"outer.go":                "package outer\n\n// F adds one.\nfunc F(x int) int { return x + 1 }\n",
		"inner/go.mod":            "module example.com/inner\n\ngo 1.26\n",
		"inner/calc/calc.go":      "package calc\n\n// Add adds.\nfunc Add(a, b int) int { return a + b }\n",
		"inner/calc/calc_test.go": "package calc\n",
	}
	const hint = "./inner/calc is in the module in inner, not in the module gomagi runs in: run gomagi in inner, or add that module to go.work"
	cases := []struct {
		name    string
		goWork  string
		pattern string
		want    string // the package loaded, empty when the load fails
		wantErr string
	}{
		{name: "without go.work", pattern: "./inner/calc", wantErr: hint},
		{name: "without go.work, a wildcard", pattern: "./inner/...", wantErr: "./inner/... is in the module in inner"},
		{name: "a go.work without the module", goWork: "go 1.26\n\nuse .\n", pattern: "./inner/calc", wantErr: hint},
		{name: "a go.work with the module", goWork: "go 1.26\n\nuse (\n\t.\n\t./inner\n)\n", pattern: "./inner/calc", want: "example.com/inner/calc"},
		{name: "the outer module", pattern: "./...", want: "example.com/outer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			files := maps.Clone(nested)
			if c.goWork != "" {
				files["go.work"] = c.goWork
			}
			dir := writeModule(t, files)
			pkgs, err := Packages(context.Background(), dir, []string{c.pattern}, "", Filter{})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want one that contains %q", err, c.wantErr)
				}
				if strings.Contains(err.Error(), "-: ") {
					t.Errorf("err = %v, want no position placeholder", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(pkgs) != 1 || pkgs[0].ImportPath != c.want {
				t.Errorf("packages %+v, want %s only", pkgs, c.want)
			}
		})
	}
}

func TestNewerGoNamesTheModuleAndTheGoToInstallWith(t *testing.T) {
	t.Parallel()
	pkg := func(goVersion string) []*packages.Package {
		return []*packages.Package{{Module: &packages.Module{Path: "example.com/m", GoVersion: goVersion}}}
	}
	tests := []struct {
		name, goVersion, built, want string
	}{
		{"a newer release", "1.27.0", "go1.26.11", "example.com/m needs go 1.27.0, newer than go1.26.11 that built this gomagi: install gomagi with Go 1.27.0 or newer, as in GOTOOLCHAIN=go1.27.0 go install github.com/nao1215/gomagi/cmd/gomagi@latest"},
		{"a newer language", "1.27", "go1.26.11", "example.com/m needs go 1.27, newer than go1.26.11 that built this gomagi: install gomagi with Go 1.27 or newer, as in GOTOOLCHAIN=go1.27.0 go install github.com/nao1215/gomagi/cmd/gomagi@latest"},
		{"a newer patch of the same language", "1.26.12", "go1.26.11", ""},
		{"an older language", "1.22", "go1.26.11", ""},
		{"no go line", "", "go1.26.11", ""},
		{"a development build", "1.27.0", "devel go1.28-abcdef", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := newerGo(pkg(tt.goVersion), tt.built); got != tt.want {
				t.Errorf("newerGo(%q, %q) = %q, want %q", tt.goVersion, tt.built, got, tt.want)
			}
		})
	}
}

// TestPackagesTellsFindTheKindsLeftOut: with CONDITIONALS_NEGATION left
// out, NEGATE_CONDITIONS negates the integer comparisons of testdata/calc
// that it otherwise leaves to CONDITIONALS_NEGATION.
func TestPackagesTellsFindTheKindsLeftOut(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	negated := func(f Filter) int {
		pkgs, err := Packages(context.Background(), dir, []string{"."}, "", f)
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for _, s := range pkgs[0].Sites {
			for _, m := range s.Mutants {
				if m.Kind == mutant.NegateConditions {
					n++
				}
			}
		}
		return n
	}
	optional := []mutant.Kind{mutant.NegateConditions}
	with := negated(Filter{Optional: optional})
	without := negated(Filter{Optional: optional, Kinds: func(k mutant.Kind) bool { return k != mutant.ConditionalsNegation }, Disabled: []mutant.Kind{mutant.ConditionalsNegation}})
	if without <= with {
		t.Errorf("NEGATE_CONDITIONS made %d mutants with CONDITIONALS_NEGATION and %d without, want more without", with, without)
	}
}

// TestNewerCommandNamesTheGoThatRunsAndTheGoToInstallWith: a go command
// newer than the Go that built gomagi writes type data that gomagi cannot
// read, for the standard library too, whatever the go line of the module.
func TestNewerCommandNamesTheGoThatRunsAndTheGoToInstallWith(t *testing.T) {
	t.Parallel()
	unread := []string{`a.go:5:8: could not import math/rand/v2 (internal error in importing "math/rand/v2")`}
	tests := []struct {
		name, running, built string
		errs                 []string
		want                 string
	}{
		{"a newer go command", "go1.27.0", "go1.26.11", unread, "the go command is go1.27.0, newer than go1.26.11 that built this gomagi, which cannot read the packages it compiles: install gomagi with it, as in GOTOOLCHAIN=go1.27.0 go install github.com/nao1215/gomagi/cmd/gomagi@latest"},
		{"a newer patch of the same language", "go1.26.12", "go1.26.11", unread, ""},
		{"an older go command", "go1.25.3", "go1.26.11", unread, ""},
		{"errors of the code alone", "go1.27.0", "go1.26.11", []string{"a.go:9:2: undefined: rand"}, ""},
		{"an import cycle", "go1.27.0", "go1.26.11", []string{"a.go:3:8: could not import example.com/r/p (import cycle: [example.com/r/p])"}, ""},
		{"a go command that names no release", "devel go1.28-abcdef", "go1.26.11", unread, ""},
		{"a development build", "go1.27.0", "devel go1.28-abcdef", unread, ""},
		{"no go command", "", "go1.26.11", unread, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if got := newerCommand(tt.errs, tt.running, tt.built); got != tt.want {
				t.Errorf("newerCommand(%q, %q) = %q, want %q", tt.running, tt.built, got, tt.want)
			}
		})
	}
}

// TestPackagesKeepsASiteWhenALaterLineOfItIsAccepted: a statement that
// goes over several lines is changed by a change to any of them, so the
// lines of a diff select its sites wherever in it they fall. The lines
// inside a block or a function literal within the site belong to the
// statements there, and select only those.
func TestPackagesKeepsASiteWhenALaterLineOfItIsAccepted(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := `package p

func Sum(a, b, c int) int {
	total := a +
		b
	note(
		total,
	)
	if total > 0 {
		total++
		c++
	}
	go func() {
		total--
	}()
	return total + c
}

func note(int) {}
`
	for name, content := range map[string]string{"go.mod": "module example.com/p\n\ngo 1.22\n", "p.go": src} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cases := []struct {
		line int
		want []string
	}{
		{4, []string{"4 ARITHMETIC_BASE"}},
		{5, []string{"4 ARITHMETIC_BASE"}},
		{7, []string{"6 REMOVE_CALLS"}},
		{8, []string{"6 REMOVE_CALLS"}},
		{9, []string{"9 CONDITIONALS_BOUNDARY", "9 CONDITIONALS_NEGATION"}},
		{11, []string{"10 REMOVE_BLOCKS", "11 INCREMENT_DECREMENT"}},
		{14, []string{"14 INCREMENT_DECREMENT"}},
		{15, []string{"13 REMOVE_STATEMENTS"}},
	}
	for _, c := range cases {
		keep := Filter{
			Lines:    func(_ string, line int) bool { return line == c.line },
			Optional: []mutant.Kind{mutant.RemoveCalls, mutant.RemoveBlocks, mutant.RemoveStatements},
		}
		pkgs, err := Packages(context.Background(), dir, []string{"."}, "", keep)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, s := range pkgs[0].Sites {
			for _, m := range s.Mutants {
				got = append(got, fmt.Sprintf("%d %s", s.Line, m.Kind))
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) {
			t.Errorf("line %d: got %v, want %v", c.line, got, c.want)
		}
	}
}
