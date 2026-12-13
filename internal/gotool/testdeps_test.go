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
	out := []byte("example.com/m/p\t/m/p\t/m\tfmt,example.com/m/q\n" +
		"example.com/m/q.test\t/m/q\t/m\tfmt,example.com/m/p,example.com/m/q [example.com/m/q.test]\n" +
		"garbage\n")
	want := []TestDeps{{ImportPath: "example.com/m/q", Dir: "/m/q", ModuleDir: "/m", Deps: []string{"fmt", "example.com/m/p", "example.com/m/q"}}}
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
