package gotool

import (
	"context"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestParseTestDeps(t *testing.T) {
	t.Parallel()
	// p imports os/exec, q's tests link p, r's own test imports it, and s
	// links it only through the testing package, as every test binary does.
	out := []byte("example.com/m/p\t/m/p\t/m\tfmt,os/exec\tfmt,os/exec,,\n" +
		"example.com/m/q\t/m/q\t/m\tfmt,example.com/m/p\texample.com/m/p,testing,\n" +
		"example.com/m/q.test\t/m/q\t/m\tfmt,os/exec,example.com/m/p,example.com/m/q [example.com/m/q.test]\tos,testing,,\n" +
		"example.com/m/r\t/m/r\t/m\tfmt\tfmt,testing,os/exec\n" +
		"example.com/m/r.test\t/m/r\t/m\tos/exec,example.com/m/r\tos,testing,,\n" +
		"example.com/m/s\t/m/s\t/m\tfmt\tfmt,testing,\n" +
		"example.com/m/s.test\t/m/s\t/m\tos/exec,example.com/m/s\tos,testing,,\n" +
		"garbage\n")
	want := []TestDeps{
		{ImportPath: "example.com/m/q", Dir: "/m/q", ModuleDir: "/m", Deps: []string{"fmt", "os/exec", "example.com/m/p", "example.com/m/q"}, Execs: true},
		{ImportPath: "example.com/m/r", Dir: "/m/r", ModuleDir: "/m", Deps: []string{"os/exec", "example.com/m/r"}, Execs: true},
		{ImportPath: "example.com/m/s", Dir: "/m/s", ModuleDir: "/m", Deps: []string{"os/exec", "example.com/m/s"}},
	}
	if got := parseTestDeps(out); !reflect.DeepEqual(got, want) {
		t.Errorf("parseTestDeps = %+v, want %+v", got, want)
	}
}

// TestPackageDirsResolvesPatterns: a pattern resolves to the directories
// of the packages it names, and one that names none fails, so a mistyped
// --critical does not pass for a package tested hard.
func TestPackageDirsResolvesPatterns(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go list")
	}
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "critical"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := PackageDirs(context.Background(), dir, []string{"./auth/..."}, "")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "auth")}; !slices.Equal(got, want) {
		t.Errorf("PackageDirs = %q, want %q", got, want)
	}
	// go list reports a directory that does not exist as an error of its
	// package, which GOFLAGS=-e would otherwise let pass, and only warns
	// about an import path pattern that matches nothing.
	for _, pattern := range []string{"./nothing/...", "./nothing", "example.com/critical/nothing/..."} {
		if _, err := PackageDirs(context.Background(), dir, []string{"./auth/...", pattern}, ""); err == nil || !strings.Contains(err.Error(), "nothing") {
			t.Errorf("%s names nothing: error %v", pattern, err)
		}
	}
}
