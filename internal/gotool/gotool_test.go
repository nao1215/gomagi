package gotool

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestParseCompileErrors(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "mod")
	// An absolute path on this platform: C:\... on Windows, /... elsewhere.
	other := filepath.Join(t.TempDir(), "p0", "src", "save.go")
	out := []byte("# example.com/calc [example.com/calc.test]\n" +
		"./calc.go:12:7: invalid operation: x < y (mismatched types)\n" +
		other + ":325:22: invalid operation: cannot take address\n" +
		"calc.go:3: some error without a column\n" +
		"note: module requires Go 1.27\n")
	got := parseCompileErrors(dir, out)
	want := []CompileError{
		{File: filepath.Join(dir, "calc.go"), Line: 12, Text: "invalid operation: x < y (mismatched types)"},
		{File: other, Line: 325, Text: "invalid operation: cannot take address"},
		{File: filepath.Join(dir, "calc.go"), Line: 3, Text: "some error without a column"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("parseCompileErrors:\n got %+v\nwant %+v", got, want)
	}
}

func TestReported(t *testing.T) {
	t.Parallel()
	out := []byte("=== RUN   TestA\n--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/sub (0.00s)\n--- PASS: TestB (0.00s)\n--- FAIL: TestC (1.20s)\n" +
		"--- PASS: TestD (0.00s)\n    --- SKIP: TestD/windows (0.00s)\n--- SKIP: TestE (0.00s)\nFAIL\n")
	cases := []struct {
		prefix string
		want   []string
	}{
		{"--- FAIL: ", []string{"TestA", "TestC"}},
		{"--- SKIP: ", []string{"TestD", "TestE"}},
	}
	for _, c := range cases {
		if got := reported(out, c.prefix); !slices.Equal(got, c.want) {
			t.Errorf("reported(%q) = %q, want %q", c.prefix, got, c.want)
		}
	}
}

func TestLimitedBufferKeepsTheStart(t *testing.T) {
	t.Parallel()
	b := &limitedBuffer{limit: 4}
	for _, s := range []string{"ab", "cdef", "gh"} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if got := string(b.Bytes()); got != "abcd" {
		t.Errorf("kept %q, want %q", got, "abcd")
	}
}

func TestBuildErrorShowsTheCompilerOutput(t *testing.T) {
	t.Parallel()
	e := &BuildError{Output: "p.go:3:1: syntax error"}
	if e.Error() != "build failed:\np.go:3:1: syntax error" {
		t.Errorf("Error() = %q", e.Error())
	}
}

func TestExecuteReportsABinaryThatCannotStart(t *testing.T) {
	t.Parallel()
	_, err := Execute(context.Background(), Run{Bin: filepath.Join(t.TempDir(), "missing"), Dir: t.TempDir(), Timeout: time.Second, TempRoot: t.TempDir()})
	if err == nil {
		t.Error("Execute of a missing binary succeeded")
	}
}

func TestLocalDepsListsTheModuleDirectoriesATestBuilds(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mixed"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/good"}, "example.com/mixed")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "good")}; !slices.Equal(got, want) {
		t.Errorf("LocalDeps = %v, want %v", got, want)
	}
	if _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/none", Tags: "x"}, "example.com/mixed"); err == nil {
		t.Error("LocalDeps of a missing package returned no error")
	}
}

func TestEnvNamesTheToolchain(t *testing.T) {
	t.Parallel()
	got, err := Env(context.Background(), t.TempDir())
	if err != nil || !strings.HasPrefix(got, "go1.") {
		t.Errorf("Env = %q, %v; want the go version first", got, err)
	}
	if _, err := Env(context.Background(), filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("Env in a missing directory returned no error")
	}
}

func TestOverlayEnvKeepsGOFLAGSAndQuotesASpace(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=mod")
	if got, want := OverlayEnv("/w/overlay.json"), "GOFLAGS=-mod=mod -overlay=/w/overlay.json"; got != want {
		t.Errorf("OverlayEnv = %q, want %q", got, want)
	}
	if got, want := OverlayEnv("/my work/overlay.json"), "GOFLAGS=-mod=mod '-overlay=/my work/overlay.json'"; got != want {
		t.Errorf("OverlayEnv = %q, want %q", got, want)
	}
}

func TestTestNamesKeepsOnlyNames(t *testing.T) {
	t.Parallel()
	out := []byte("TestA\nExampleB\nFuzzC\nBenchmarkD\nsetting up the database\nTestÉté\nok  \texample.com/p\t0.001s\n\n")
	if got, want := testNames(out), []string{"TestA", "ExampleB", "FuzzC", "TestÉté"}; !slices.Equal(got, want) {
		t.Errorf("testNames = %q, want %q", got, want)
	}
}

func TestSelectionArgs(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		s    Selection
		want []string
	}{
		{"the whole suite", Selection{}, []string{"-test.count=1"}},
		{"covering tests, fastest first", Selection{Only: []string{"TestB", "TestA"}, FailFast: true}, []string{"-test.count=1", "-test.run", "^(TestB|TestA)$", "-test.failfast"}},
		{"the rest of the suite", Selection{Skip: []string{"TestA"}, FailFast: true}, []string{"-test.count=1", "-test.skip", "^(TestA)$", "-test.failfast"}},
		{"one test with coverage", Selection{Only: []string{"TestA"}, Verbose: true, CoverProfile: "c.out"}, []string{"-test.count=1", "-test.run", "^(TestA)$", "-test.v", "-test.coverprofile", "c.out"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := c.s.Args(); !slices.Equal(got, c.want) {
				t.Errorf("Args = %q, want %q", got, c.want)
			}
		})
	}
}
