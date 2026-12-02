package gotool

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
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

// TestExecuteSetsUpRapidForMutationTesting: a failing rapid property spends
// up to thirty seconds making its input smaller, which changes nothing gomagi
// reports. Its random inputs differ between runs, so a mutant that one
// input in three reveals was killed in some runs of sqly's
// TestShellWriteBackStateMachine and lived in others; a fixed seed gives
// every run the same inputs unless the environment chose a seed, and no
// fail file under testdata replays one mutant's input in another's run.
func TestExecuteSetsUpRapidForMutationTesting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the script needs a POSIX shell")
	}
	cases := []struct {
		name string
		seed string // RAPID_SEED in gomagi's environment, "" for unset
		want string
	}{
		{"an unset seed is fixed", "", "shrink=0s seed=1 nofailfile=true"},
		{"a seed the environment chose stays", "42", "shrink=0s seed=42 nofailfile=true"},
	}
	bin := filepath.Join(t.TempDir(), "p.test")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho \"shrink=$RAPID_SHRINKTIME seed=$RAPID_SEED nofailfile=$RAPID_NOFAILFILE\"\n"), 0o700); err != nil { // #nosec G306 -- the script must be executable.
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv("RAPID_SHRINKTIME", "30s")
			t.Setenv("RAPID_NOFAILFILE", "false")
			if c.seed == "" {
				t.Setenv("RAPID_SEED", "")
				if err := os.Unsetenv("RAPID_SEED"); err != nil {
					t.Fatal(err)
				}
			} else {
				t.Setenv("RAPID_SEED", c.seed)
			}
			res, err := Execute(context.Background(), Run{Bin: bin, Dir: t.TempDir(), Timeout: 10 * time.Second, TempRoot: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(res.Output)); got != c.want {
				t.Errorf("the test binary saw %q, want %q", got, c.want)
			}
		})
	}
}

func TestLocalDepsListsTheModuleDirectoriesATestBuilds(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "mixed"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/good"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "good")}; !slices.Equal(got, want) {
		t.Errorf("LocalDeps = %v, want %v", got, want)
	}
	if _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/none", Tags: "x"}); err == nil {
		t.Error("LocalDeps of a missing package returned no error")
	}
}

// TestLocalDepsIncludesAReplacedSiblingModule: a module that a replace
// directive points at a local directory can change without go.sum changing,
// so its files belong to the cache key as much as the module's own.
func TestLocalDepsIncludesAReplacedSiblingModule(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for name, content := range map[string]string{
		"app/go.mod": "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/app.go": "package app\n\nimport \"example.com/dep\"\n\n// F adds one to dep.Input.\nfunc F() int { return dep.Input() + 1 }\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go": "package dep\n\n// Input returns two.\nfunc Input() int { return 2 }\n",
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(root, "app")
	got, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: app, ImportPath: "example.com/app"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{app, filepath.Join(root, "dep")}; !slices.Equal(got, want) {
		t.Errorf("LocalDeps = %v, want %v", got, want)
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
		{"the whole suite, stopping at a failure", Selection{FailFast: true}, []string{"-test.count=1", "-test.failfast"}},
		{"the suite without colliding tests", Selection{Skip: []string{"TestPort", "TestFile"}, FailFast: true}, []string{"-test.count=1", "-test.skip", "^(TestPort|TestFile)$", "-test.failfast"}},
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

func TestTestBinaryNamesTheBinaryAsGoTestDoes(t *testing.T) {
	t.Parallel()
	cases := []struct {
		importPath string
		want       string
	}{
		{"github.com/spf13/cobra", "cobra"},
		{"github.com/robfig/cron/v3", "cron"},
		{"github.com/tidwall/btree/v2/internal", "internal"},
		{"example.com/v1", "v1"},
		{"example.com/v02", "v02"},
		{"v2", "v2"},
		{"p", "p"},
	}
	for _, c := range cases {
		t.Run(c.importPath, func(t *testing.T) {
			t.Parallel()
			want := filepath.Join("dir", c.want+".test")
			if runtime.GOOS == "windows" {
				want += ".exe"
			}
			if got := TestBinary("dir", c.importPath); got != want {
				t.Errorf("TestBinary(%q) = %q, want %q", c.importPath, got, want)
			}
		})
	}
}

func TestCoverTextWritesNothingForAnEmptyDirectory(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "children.out")
	ok, err := CoverText(context.Background(), t.TempDir(), out)
	if err != nil || ok {
		t.Fatalf("CoverText = %v, %v; want false, nil", ok, err)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("CoverText wrote %s: %v", out, err)
	}
}

// TestListTestsStopsABinaryThatHangs: -test.list still runs TestMain and
// package initialization, which can block. Listing used to wait for ever.
func TestListTestsStopsABinaryThatHangs(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in test binary is a shell script")
	}
	dir := t.TempDir()
	script := func(name, body string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o700); err != nil { // #nosec G306 -- an executable this test runs.
			t.Fatal(err)
		}
		return path
	}
	// The scripts are written before the test runs in parallel: a process
	// another test starts meanwhile would inherit a script still open for
	// writing, and running it would fail with "text file busy".
	quick := script("quick", "echo TestA\necho BenchmarkB\necho ExampleC\n")
	hang := script("hang", "echo TestA\nsleep 30\n")
	t.Parallel()
	got, err := ListTests(context.Background(), Run{Bin: quick, Dir: dir, Timeout: time.Minute})
	if err != nil || !slices.Equal(got, []string{"TestA", "ExampleC"}) {
		t.Errorf("ListTests = %v, %v; want [TestA ExampleC]", got, err)
	}
	start := time.Now()
	if _, err := ListTests(context.Background(), Run{Bin: hang, Dir: dir, Timeout: 200 * time.Millisecond}); err == nil {
		t.Error("ListTests of a binary that hangs returned no error")
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("ListTests took %v to give up", took)
	}
}

// TestEnvFollowsTheWorkspace: a go.work that replaces a dependency changes
// what the build links without changing the module, and the cache key read
// only the module's files.
func TestEnvFollowsTheWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	mod := filepath.Join(root, "mod")
	if err := os.Mkdir(mod, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(mod, "go.mod"), []byte("module example.com/mod\n\ngo 1.26\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	without, err := Env(context.Background(), mod)
	if err != nil {
		t.Fatal(err)
	}
	work := filepath.Join(root, "go.work")
	if err := os.WriteFile(work, []byte("go 1.26\n\nuse ./mod\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	with, err := Env(context.Background(), mod)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(work, []byte("go 1.26\n\nuse ./mod\n\nreplace example.com/dep => example.com/dep v1.0.1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	replaced, err := Env(context.Background(), mod)
	if err != nil {
		t.Fatal(err)
	}
	if without == with || with == replaced {
		t.Errorf("Env did not change with the workspace:\n%s\n%s\n%s", without, with, replaced)
	}
}

// TestGoCommandStopsItsWholeTree: a cancelled build killed the go command
// alone, and a compiler it started could live on and keep its output open.
func TestGoCommandStopsItsWholeTree(t *testing.T) {
	t.Parallel()
	cmd := goCommand(context.Background(), t.TempDir(), "version")
	if cmd.Cancel == nil || cmd.WaitDelay == 0 {
		t.Errorf("Cancel set %v, WaitDelay %v; want the group killed and a bounded wait", cmd.Cancel != nil, cmd.WaitDelay)
	}
}
