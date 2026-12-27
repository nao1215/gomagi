package gotool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestParseCompileErrors(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "mod")
	// An absolute path on this platform: C:\... on Windows, /... elsewhere.
	other := filepath.Join(t.TempDir(), "work dir", "src", "save.go")
	out := []byte("# example.com/calc [example.com/calc.test]\n" +
		"./calc.go:12:7: invalid operation: x < y (mismatched types)\n" +
		"./calc file.go:4:2: see other.go:9: original declaration\r\n" +
		other + ":325:22: invalid operation: cannot take address\n" +
		"calc.go:99999999999999999999: a line number past int\n" +
		"calc.go:3: some error without a column\n" +
		"note: module requires Go 1.27\n")
	got := parseCompileErrors(dir, out)
	want := []CompileError{
		{File: filepath.Join(dir, "calc.go"), Line: 12, Text: "invalid operation: x < y (mismatched types)"},
		{File: filepath.Join(dir, "calc file.go"), Line: 4, Text: "see other.go:9: original declaration"},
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

func TestHung(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		out  string
		want []string
	}{
		{"a suite that ends has no hung test", "--- FAIL: TestA (0.00s)\nFAIL\n", nil},
		{
			"the tests running when the time limit fired",
			"=== RUN   TestSlow\npanic: test timed out after 9m0s\n\trunning tests:\n\t\tTestSlow (9m0s)\n\t\tTestWait/sub (8m59s)\n\ngoroutine 1 [running]:\n",
			[]string{"TestSlow", "TestWait"},
		},
		{"a limit that fired outside any test", "panic: test timed out after 1s\n\ngoroutine 1 [running]:\n", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := hung([]byte(c.out)); !slices.Equal(got, c.want) {
				t.Errorf("hung = %q, want %q", got, c.want)
			}
		})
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

// TestLimitedBufferKeepsTheResultsPastTheLimit: the lines that name a
// failing, skipped or hung test still count when they come after the part
// of the output that is kept, even split across writes, while the output
// itself stays within the limit.
func TestLimitedBufferKeepsTheResultsPastTheLimit(t *testing.T) {
	t.Parallel()
	b := &limitedBuffer{limit: 256}
	for _, s := range []string{
		strings.Repeat("noise\n", 42) + "noise noise noise noise\n--- FA", "IL: TestA (0.00s)\n",
		"    --- SKIP: TestB/sub (0.00s)\nmore noise\n",
		"panic: test timed out after 1s\n\trunning tests:\n\t\tTestC (1s)\n\t\tTestD/x (1s)\n\ngoroutine 1 [running]:\n\t\tTestE (1s)\n",
		"--- FAIL: TestF (0.00s)", // the run ended before the line did
	} {
		if n, err := b.Write([]byte(s)); n != len(s) || err != nil {
			t.Fatalf("Write(%q) = %d, %v", s, n, err)
		}
	}
	if len(b.Bytes()) != 256 {
		t.Errorf("kept %d bytes, want 256", len(b.Bytes()))
	}
	res := b.reports()
	if got, want := reported(res, "--- FAIL: "), []string{"TestA", "TestF"}; !slices.Equal(got, want) {
		t.Errorf("failed %q, want %q", got, want)
	}
	if got, want := reported(res, "--- SKIP: "), []string{"TestB"}; !slices.Equal(got, want) {
		t.Errorf("skipped %q, want %q", got, want)
	}
	if got, want := hung(res), []string{"TestC", "TestD"}; !slices.Equal(got, want) {
		t.Errorf("hung %q, want %q", got, want)
	}
}

// TestLimitedBufferFollowsATimeoutListAcrossTheLimit: the list of running
// tests that a timeout panic within the kept output starts may go on past
// the limit.
func TestLimitedBufferFollowsATimeoutListAcrossTheLimit(t *testing.T) {
	t.Parallel()
	head := "panic: test timed out after 1s\n\trunning tests:\n\t\tTestA (1s)\n"
	b := &limitedBuffer{limit: len(head) + 4}
	b.add([]byte(head + "\t\tTestB (1s)\n\t\tTestC (1s)\n\ngoroutine 1 [running]:\n\t\tTestD (1s)\n"))
	if got, want := hung(b.reports()), []string{"TestA", "TestB", "TestC"}; !slices.Equal(got, want) {
		t.Errorf("hung %q, want %q", got, want)
	}
}

// TestLimitedBufferBoundsTheResultsItKeeps: a mutant that prints result
// lines without end must not exhaust memory either.
func TestLimitedBufferBoundsTheResultsItKeeps(t *testing.T) {
	t.Parallel()
	b := &limitedBuffer{limit: 16}
	line := []byte("--- FAIL: TestA (0.00s)\n")
	for range 1000 {
		b.add(line)
	}
	b.add(append([]byte("--- FAIL: "), bytes.Repeat([]byte("x"), 2*maxLine)...))
	if n := len(b.reports()); n > 2*16+maxLine {
		t.Errorf("kept %d bytes of results for a limit of 16", n)
	}
}

// TestExecuteNamesTheTestsPastAMegabyteOfOutput: a test that prints more
// than the output gomagi keeps before it fails, or before the binary's own
// time limit stops it, is still named.
func TestExecuteNamesTheTestsPastAMegabyteOfOutput(t *testing.T) {
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"go.mod": "module example.com/p\n\ngo 1.26\n",
		"p.go":   "package p\n",
		"p_test.go": `package p

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

func TestNoisyFail(t *testing.T) {
	fmt.Print(strings.Repeat("noise\n", 2<<20/6))
	t.Fatal("failing")
}

func TestNoisySkip(t *testing.T) {
	fmt.Print(strings.Repeat("noise\n", 2<<20/6))
	t.Skip("skipping")
}

func TestNoisyHang(t *testing.T) {
	fmt.Print(strings.Repeat("noise\n", 2<<20/6))
	time.Sleep(time.Minute)
}

func TestTranscript(t *testing.T) {
	fmt.Print("panic: test timed out after 1s\nrunning tests:\n\t\tTestGhost (1s)\n")
	if os.Getenv("TRANSCRIPT_FAILS") != "" {
		t.Error("failed after printing")
	}
}
`,
	})
	bin := filepath.Join(t.TempDir(), "p.test")
	if err := BuildTest(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/p", Output: bin}); err != nil {
		t.Fatal(err)
	}
	var env []string
	run := func(test string, args ...string) Result {
		t.Helper()
		res, err := Execute(context.Background(), Run{Bin: bin, Dir: dir, Env: env, Args: append([]string{"-test.v", "-test.run", "^" + test + "$"}, args...), Timeout: time.Minute, TempRoot: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if len(res.Output) > maxOutput {
			t.Errorf("%s: kept %d bytes of output", test, len(res.Output))
		}
		return res
	}
	if res := run("TestNoisyFail"); res.Passed || !slices.Equal(res.Failed, []string{"TestNoisyFail"}) {
		t.Errorf("TestNoisyFail: passed %v, failed %q", res.Passed, res.Failed)
	}
	if res := run("TestNoisySkip"); !res.Passed || !slices.Equal(res.Skipped, []string{"TestNoisySkip"}) {
		t.Errorf("TestNoisySkip: passed %v, skipped %q", res.Passed, res.Skipped)
	}
	if res := run("TestNoisyHang", "-test.timeout", "2s"); res.Passed || !slices.Equal(res.Hung, []string{"TestNoisyHang"}) {
		t.Errorf("TestNoisyHang: passed %v, hung %q", res.Passed, res.Hung)
	}
	// A test that prints what a test binary past its limit prints, as the
	// tests of a tool for test output do, did not run past any limit.
	if res := run("TestTranscript"); !res.Passed || len(res.Hung) > 0 {
		t.Errorf("TestTranscript: passed %v, hung %q", res.Passed, res.Hung)
	}
	env = []string{"TRANSCRIPT_FAILS=1"}
	if res := run("TestTranscript"); res.Passed || len(res.Hung) > 0 || !slices.Equal(res.Failed, []string{"TestTranscript"}) {
		t.Errorf("TestTranscript failing: passed %v, hung %q, failed %q", res.Passed, res.Hung, res.Failed)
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
	writeExecutable(t, bin, "#!/bin/sh\necho \"shrink=$RAPID_SHRINKTIME seed=$RAPID_SEED nofailfile=$RAPID_NOFAILFILE\"\n")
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
	got, _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/good"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{filepath.Join(dir, "good")}; !slices.Equal(got, want) {
		t.Errorf("LocalDeps = %v, want %v", got, want)
	}
	if _, _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/mixed/none", Tags: "x"}); err == nil {
		t.Error("LocalDeps of a missing package returned no error")
	}
}

// TestLocalDepsIncludesAReplacedSiblingModule: a module that a replace
// directive points at a local directory can change without go.sum changing,
// so its files belong to the cache key as much as the module's own.
func TestLocalDepsIncludesAReplacedSiblingModule(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"app/go.mod": "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/app.go": "package app\n\nimport \"example.com/dep\"\n\n// F adds one to dep.Input.\nfunc F() int { return dep.Input() + 1 }\n",
		"dep/go.mod": "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go": "package dep\n\n// Input returns two.\nfunc Input() int { return 2 }\n",
	})
	app := filepath.Join(root, "app")
	got, _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: app, ImportPath: "example.com/app"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{app, filepath.Join(root, "dep")}; !slices.Equal(got, want) {
		t.Errorf("LocalDeps = %v, want %v", got, want)
	}
}

// TestBuildFilesListsWhatABuildReads: the Go files, assembly and embedded
// files of the package and of a replaced sibling module, its tests, and no
// file a build does not read.
func TestBuildFilesListsWhatABuildReads(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"app/go.mod":       "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/app.go":       "package app\n\nimport (\n\t_ \"embed\"\n\n\t\"example.com/dep\"\n)\n\n//go:embed data.txt\nvar data string\n\n// F adds one to dep.Input.\nfunc F() int { return dep.Input() + len(data) }\n",
		"app/app_test.go":  "package app\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) { _ = F() }\n",
		"app/data.txt":     "x",
		"app/README.md":    "not built",
		"app/other_x.go":   "//go:build never\n\npackage app\n",
		"dep/go.mod":       "module example.com/dep\n\ngo 1.26\n",
		"dep/dep.go":       "package dep\n\n// Input returns two.\nfunc Input() int\n",
		"dep/dep_amd64.s":  "TEXT ·Input(SB),4,$0-8\n\tMOVQ $2, ret+0(FP)\n\tRET\n",
		"dep/dep_arm64.s":  "TEXT ·Input(SB),4,$0-8\n\tMOVD $2, R0\n\tMOVD R0, ret+0(FP)\n\tRET\n",
		"dep/dep_other.go": "//go:build !amd64 && !arm64\n\npackage dep\n\n// Input returns two.\nfunc Input() int { return 2 }\n",
		"dep/dep_test.go":  "package dep\n\nimport \"testing\"\n\nfunc TestInput(t *testing.T) { _ = Input() }\n",
	})
	app, dep := filepath.Join(root, "app"), filepath.Join(root, "dep")
	_, got, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: app, ImportPath: "example.com/app"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{filepath.Join(app, "app.go"), filepath.Join(app, "app_test.go"), filepath.Join(app, "data.txt"), filepath.Join(dep, "dep.go"), filepath.Join(dep, "go.mod")}
	switch runtime.GOARCH {
	case "amd64", "arm64":
		want = append(want, filepath.Join(dep, "dep_"+runtime.GOARCH+".s"))
	default:
		want = append(want, filepath.Join(dep, "dep_other.go"))
	}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("BuildFiles =\n%v\nwant\n%v", got, want)
	}
	if _, _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: app, ImportPath: "example.com/none", Tags: "x"}); err == nil {
		t.Error("BuildFiles of a missing package returned no error")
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

// TestEnvFollowsTheFlagsOfThePreprocessor: -D in CGO_CPPFLAGS sets what
// the C code of a package compiles to, as CGO_CFLAGS does.
func TestEnvFollowsTheFlagsOfThePreprocessor(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CGO_CPPFLAGS", "-DSTRICT=0")
	was, err := Env(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CGO_CPPFLAGS", "-DSTRICT=1")
	now, err := Env(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if was == now {
		t.Error("Env is the same with another CGO_CPPFLAGS")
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
		{"the whole suite", Selection{}, []string{"-test.count=1", "-test.paniconexit0"}},
		{"covering tests, fastest first", Selection{Only: []string{"TestB", "TestA"}, FailFast: true}, []string{"-test.count=1", "-test.paniconexit0", "-test.run", "^(TestB|TestA)$", "-test.failfast"}},
		{"the whole suite, stopping at a failure", Selection{FailFast: true}, []string{"-test.count=1", "-test.paniconexit0", "-test.failfast"}},
		{"the suite without colliding tests", Selection{Skip: []string{"TestPort", "TestFile"}, FailFast: true}, []string{"-test.count=1", "-test.paniconexit0", "-test.skip", "^(TestPort|TestFile)$", "-test.failfast"}},
		{"one test with coverage", Selection{Only: []string{"TestA"}, Verbose: true, CoverProfile: "c.out"}, []string{"-test.count=1", "-test.paniconexit0", "-test.run", "^(TestA)$", "-test.v", "-test.coverprofile", "c.out"}},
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
		{"example.com/m/v2", "m"},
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
		writeExecutable(t, path, "#!/bin/sh\n"+body)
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

// TestEnvFollowsEveryModuleOfTheWorkspace: the versions a workspace builds
// with come from the go.mod of each module it uses, so a requirement
// raised in one of them changes the dependencies of the tests of another.
// The cache key read the go.mod of the tested module alone.
func TestEnvFollowsEveryModuleOfTheWorkspace(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	for _, name := range []string{"mod", "peer"} {
		if err := os.Mkdir(filepath.Join(root, name), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name, "go.mod"), []byte("module example.com/"+name+"\n\ngo 1.26\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(root, "go.work"), []byte("go 1.26\n\nuse (\n\t./mod\n\t./peer\n)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(root, "mod")
	was, err := Env(context.Background(), mod)
	if err != nil {
		t.Fatal(err)
	}
	peer := filepath.Join(root, "peer", "go.mod")
	if err := os.WriteFile(peer, []byte("module example.com/peer\n\ngo 1.26\n\nrequire example.com/dep v1.2.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	now, err := Env(context.Background(), mod)
	if err != nil {
		t.Fatal(err)
	}
	if was == now {
		t.Errorf("Env is the same after a requirement of another module of the workspace changed:\n%s", now)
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

// writeTree writes files, by slash-separated path relative to a new
// temporary directory, and returns the directory.
func writeTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// echoScript writes a shell script that prints body, a double-quoted
// string the shell expands, and returns its path. The script is written
// before the caller runs in parallel: a process another test starts
// meanwhile would inherit a script still open for writing, and running it
// would fail with "text file busy".
func echoScript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in test binary is a shell script")
	}
	bin := filepath.Join(t.TempDir(), "p.test")
	writeExecutable(t, bin, "#!/bin/sh\necho \""+body+"\"\n")
	return bin
}

// writeExecutable writes an executable file while no process starts. A
// process another test starts meanwhile would inherit the file still open
// for writing until it runs its own program, and running the file then
// fails with "text file busy".
func writeExecutable(t *testing.T, path, content string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil { // #nosec G306 -- the file must be executable.
		t.Fatal(err)
	}
}

func TestWriteOverlay(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "overlay.json")
	if err := WriteOverlay(path, Overlay{"/m/p.go": "/w/p.go"}); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path) // #nosec G304 -- a file this test wrote.
	if err != nil {
		t.Fatal(err)
	}
	if got, want := string(b), `{"Replace":{"/m/p.go":"/w/p.go"}}`; got != want {
		t.Errorf("overlay file %s, want %s", got, want)
	}
	if err := WriteOverlay(filepath.Join(t.TempDir(), "missing", "overlay.json"), Overlay{}); err == nil {
		t.Error("WriteOverlay into a missing directory returned no error")
	}
}

// TestBuildTestKeepsTheGoCommandsWorkBesideTheBinary: the go command
// builds in a directory of its own under the temporary directory and
// removes it when it ends. A build that is interrupted never removes it, so
// it lies beside the binary, which gomagi removes. -work makes the go
// command leave the directory, as an interrupted one does.
func TestBuildTestKeepsTheGoCommandsWorkBesideTheBinary(t *testing.T) {
	if storedTemp() != "" {
		t.Skip("GOTMPDIR is set")
	}
	dir := writeTree(t, map[string]string{
		"go.mod":    "module example.com/p\n\ngo 1.26\n",
		"p.go":      "package p\n\n// F returns one.\nfunc F() int { return 1 }\n",
		"p_test.go": "package p\n\nimport \"testing\"\n\nfunc TestF(t *testing.T) {\n\tif F() != 1 {\n\t\tt.Fatal()\n\t}\n}\n",
	})
	t.Setenv("GOFLAGS", "-work")
	out := t.TempDir()
	if err := BuildTest(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/p", Output: filepath.Join(out, "p.test")}); err != nil {
		t.Fatal(err)
	}
	left, err := filepath.Glob(filepath.Join(out, "*", "go-build*"))
	if err != nil || len(left) != 1 {
		t.Errorf("the go command's work is not beside the binary: %v, %v", left, err)
	}
}

func TestBuildTest(t *testing.T) {
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"go.mod":    "module example.com/p\n\ngo 1.26\n",
		"p.go":      "package p\n\n// F returns one.\nfunc F() int { return 1 }\n",
		"extra.go":  "//go:build extra\n\npackage p\n\n// G returns two.\nfunc G() int { return 2 }\n",
		"p_test.go": "package p\n\nimport \"testing\"\n\nfunc TestG(t *testing.T) {\n\tif F()+G() != 3 {\n\t\tt.Fatal(\"sum\")\n\t}\n}\n",
	})
	// The replacement lies outside the package, as gomagi's rewritten
	// sources do.
	broken := filepath.Join(writeTree(t, map[string]string{"p.go": "package p\n\n// F returns one.\nfunc F() int { return missing }\n"}), "p.go")
	overlay := filepath.Join(t.TempDir(), "overlay.json")
	if err := WriteOverlay(overlay, Overlay{filepath.Join(dir, "p.go"): broken}); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name    string
		o       BuildOptions
		errLine int // the line of the compile error, 0 for a build that succeeds
	}{
		{"the build tags select the file the test needs", BuildOptions{Tags: "extra"}, 0},
		{"without the tag the test does not compile", BuildOptions{}, 6},
		{"the overlay replaces a source file", BuildOptions{Tags: "extra", OverlayFile: overlay}, 4},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			c.o.ModuleDir, c.o.ImportPath, c.o.Output = dir, "example.com/p", filepath.Join(t.TempDir(), "p.test")
			err := BuildTest(context.Background(), c.o)
			if c.errLine == 0 {
				if err != nil {
					t.Fatal(err)
				}
				if _, err := os.Stat(c.o.Output); err != nil {
					t.Errorf("no test binary: %v", err)
				}
				return
			}
			be, ok := errors.AsType[*BuildError](err)
			if !ok {
				t.Fatalf("BuildTest = %v, want a BuildError", err)
			}
			if len(be.Errors) == 0 || be.Errors[0].Line != c.errLine {
				t.Errorf("compile errors %+v, want one on line %d\n%s", be.Errors, c.errLine, be.Output)
			}
		})
	}
}

func TestCoverTextConvertsTheCoverageData(t *testing.T) {
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"go.mod":  "module example.com/cmd\n\ngo 1.26\n",
		"main.go": "package main\n\nfunc main() { println(1) }\n",
	})
	bin := filepath.Join(t.TempDir(), "cmd")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := goCommand(context.Background(), dir, "build", "-cover", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build -cover: %v\n%s", err, out)
	}
	data := t.TempDir()
	run := exec.CommandContext(context.Background(), bin) // #nosec G204 -- a binary this test built.
	run.Env = append(os.Environ(), "GOCOVERDIR="+data)
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("run: %v\n%s", err, out)
	}
	out := filepath.Join(t.TempDir(), "cover.out")
	ok, err := CoverText(context.Background(), data, out)
	if err != nil || !ok {
		t.Fatalf("CoverText = %v, %v; want true, nil", ok, err)
	}
	b, err := os.ReadFile(out) // #nosec G304 -- the profile this test asked for.
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(b), "mode: ") || !strings.Contains(string(b), "example.com/cmd/main.go:3.") {
		t.Errorf("profile:\n%s", b)
	}
}

func TestForeignDir(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		".git/HEAD":             "ref: refs/heads/main\n",
		"nested/go.mod":         "module example.com/nested\n",
		"other/other.go":        "package other\n",
		"testdata/fixture/f.go": "package fixture\n",
		"docs/readme.md":        "notes\n",
	})
	cases := []struct {
		rel  string
		want bool
	}{
		{".git", true},
		{"nested", true},
		{"other", true},
		{"testdata/fixture", false},
		{"docs", false},
	}
	for _, c := range cases {
		if got := ForeignDir(filepath.Join(root, filepath.FromSlash(c.rel)), c.rel); got != c.want {
			t.Errorf("ForeignDir(%q) = %t, want %t", c.rel, got, c.want)
		}
	}
}

func TestExecutePassesTheTestLogFlagOnlyWhenAsked(t *testing.T) {
	bin := echoScript(t, "$*")
	t.Parallel()
	cases := []struct {
		name    string
		testLog string
		want    string
	}{
		{"no test log", "", "-test.run ^TestA$"},
		{"a test log", "/w/testlog", "-test.run ^TestA$ -test.testlogfile /w/testlog"},
	}
	for _, c := range cases {
		res, err := Execute(context.Background(), Run{Bin: bin, Dir: t.TempDir(), Args: []string{"-test.run", "^TestA$"}, TestLog: c.testLog, Timeout: 10 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(res.Output)); got != c.want {
			t.Errorf("%s: the binary got %q, want %q", c.name, got, c.want)
		}
	}
}

// TestExecuteSetsPWDToTheDirectory: a go command a test starts resolves a
// symbolic link in its directory unless PWD names the directory as given.
func TestExecuteSetsPWDToTheDirectory(t *testing.T) {
	bin := echoScript(t, "$PWD")
	t.Parallel()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	res, err := Execute(context.Background(), Run{Bin: bin, Dir: link, Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(res.Output)); got != link {
		t.Errorf("PWD = %q, want %q", got, link)
	}
}

// TestExecuteDropsTheVariablesThatChangeABinary: GOCOVERDIR would make a
// cover-instrumented binary write coverage data, and GOMAGI_ACTIVE would
// select a mutant.
func TestExecuteDropsTheVariablesThatChangeABinary(t *testing.T) {
	bin := echoScript(t, "cover=$GOCOVERDIR active=$GOMAGI_ACTIVE home=$HOME")
	t.Setenv("GOCOVERDIR", t.TempDir())
	t.Setenv("GOMAGI_ACTIVE", "7")
	t.Setenv("HOME", "/home/kept")
	res, err := Execute(context.Background(), Run{Bin: bin, Dir: t.TempDir(), Timeout: 10 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := strings.TrimSpace(string(res.Output)), "cover= active= home=/home/kept"; got != want {
		t.Errorf("the binary saw %q, want %q", got, want)
	}
}

// TestLocalDepsFollowsTheBuildTags: a test file behind a build tag can
// import another package of the module.
func TestLocalDepsFollowsTheBuildTags(t *testing.T) {
	t.Parallel()
	dir := writeTree(t, map[string]string{
		"go.mod":      "module example.com/m\n\ngo 1.26\n",
		"a/a.go":      "package a\n",
		"a/a_test.go": "//go:build extra\n\npackage a\n\nimport _ \"example.com/m/b\"\n",
		"b/b.go":      "package b\n",
	})
	cases := []struct {
		tags string
		want []string
	}{
		{"", []string{filepath.Join(dir, "a")}},
		{"extra", []string{filepath.Join(dir, "a"), filepath.Join(dir, "b")}},
	}
	for _, c := range cases {
		got, _, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/m/a", Tags: c.tags})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("tags %q: LocalDeps = %v, want %v", c.tags, got, c.want)
		}
	}
}

// TestExecuteStartsTheClockWithTheProcess: the time limit bounds what the
// test process does, not gomagi's preparation of it. On a loaded Windows
// runner that preparation outlasted a two-second limit, and the run ended
// as an error that stopped gomagi before the process started.
func TestExecuteStartsTheClockWithTheProcess(t *testing.T) {
	t.Parallel()
	bin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	res, err := Execute(context.Background(), Run{Bin: bin, Args: []string{"version"}, Dir: t.TempDir(), Timeout: time.Nanosecond, TempRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("a run whose limit passed before its process started: %v", err)
	}
	if !res.TimedOut && !res.Passed {
		t.Errorf("the run neither timed out nor passed: %+v", res)
	}
}

func TestSelectedReadsWhatSelectionArgsWrote(t *testing.T) {
	t.Parallel()
	names := []string{"TestA", "ExampleB_c", "FuzzD"}
	got, ok := Selected(Selection{Only: names, FailFast: true}.Args())
	if !ok || !slices.Equal(got, names) {
		t.Errorf("Selected = %v, %t; want %v", got, ok, names)
	}
	if _, ok := Selected(Selection{Skip: []string{"TestA"}}.Args()); ok {
		t.Error("a run that skips tests selects none by name")
	}
}

func TestSelectedRejectsIncompleteSelections(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name string
		args []string
		want []string
		ok   bool
	}{
		{"empty", nil, nil, false}, {"missing value", []string{"-test.run"}, nil, false}, {"missing prefix", []string{"-test.run", "TestA)$"}, nil, false}, {"missing suffix", []string{"-test.run", "^(TestA"}, nil, false}, {"empty group", []string{"-test.run", "^()$"}, nil, false}, {"first argument", []string{"-test.run", "^(TestA|TestB)$"}, []string{"TestA", "TestB"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			got, ok := Selected(c.args)
			if ok != c.ok || !slices.Equal(got, c.want) {
				t.Errorf("Selected=%v,%t, want %v,%t", got, ok, c.want, c.ok)
			}
		})
	}
}

func TestBuildFilesFollowsTaggedTestDependencies(t *testing.T) {
	t.Parallel()
	dir := writeTree(t, map[string]string{"go.mod": "module example.com/m\n\ngo 1.26\n", "a/a.go": "package a\n", "a/a_test.go": "//go:build extra\n\npackage a\n\nimport _ \"example.com/m/b\"\n", "b/b.go": "package b\n"})
	for _, c := range []struct {
		tags  string
		files []string
	}{{"", []string{"a/a.go"}}, {"extra", []string{"a/a.go", "a/a_test.go", "b/b.go"}}} {
		_, got, err := LocalDeps(t.Context(), BuildOptions{ModuleDir: dir, ImportPath: "example.com/m/a", Tags: c.tags})
		if err != nil {
			t.Fatal(err)
		}
		want := make([]string, len(c.files))
		for i, f := range c.files {
			want[i] = filepath.Join(dir, filepath.FromSlash(f))
		}
		if !slices.Equal(got, want) {
			t.Errorf("tags %q: files=%v, want %v", c.tags, got, want)
		}
	}
}

func TestMajorSuffixRequiresACanonicalVersion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		part string
		want bool
	}{{"v2", true}, {"v20", true}, {"v1", false}, {"v02", false}, {"2", false}, {"v+2", false}, {"v", false}, {"v2.0", false}} {
		if got := majorSuffix(c.part); got != c.want {
			t.Errorf("majorSuffix(%q)=%t, want %t", c.part, got, c.want)
		}
	}
}

func TestLocalKeepsOnlyLocallyChangeableModules(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, module, below string
		want                bool
	}{
		{"standard library", `null`, "p", false},
		{"main module", `{"Main":true}`, "p", true},
		{"versioned dependency", `{"Main":false}`, "p", false},
		{"vendored dependency", `{"Main":false}`, "vendor/example.com/p", true},
		{"local replacement", `{"Replace":{"Version":""}}`, "p", true},
		{"versioned replacement", `{"Replace":{"Version":"v1.2.3"}}`, "p", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var p listedPackage
			if err := json.Unmarshal([]byte(`{"Module":`+c.module+`}`), &p); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			p.Dir = filepath.Join(root, filepath.FromSlash(c.below))
			if got := p.local(root); got != c.want {
				t.Errorf("local = %t, want %t", got, c.want)
			}
		})
	}
}

// TestInheritedGivesTheGoThatBuilds: as under go test, the bin of the Go
// that builds the binary leads PATH and GOROOT names that Go, in place of
// the GOROOT and PATH of gomagi's environment, whatever case names them.
func TestInheritedGivesTheGoThatBuilds(t *testing.T) {
	old, goroot := filepath.Join(t.TempDir(), "old"), filepath.Join(t.TempDir(), "new")
	t.Setenv("GOROOT", old)
	t.Setenv("PATH", filepath.Join(old, "bin"))
	want := []string{"GOROOT=" + goroot, "PATH=" + filepath.Join(goroot, "bin") + string(os.PathListSeparator) + filepath.Join(old, "bin")}
	var got []string
	for _, kv := range inherited(goroot) {
		if k, _, _ := strings.Cut(kv, "="); slices.Contains([]string{"GOROOT", "PATH"}, strings.ToUpper(k)) {
			got = append(got, kv)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("inherited(%s) sets %q, want %q", goroot, got, want)
	}
}

// TestInheritedDropsGomagisOwnSwitches: a variable gomagi sets for one run,
// left in its own environment by a run that started it, reaches no test
// binary. Windows reads a name in any case, so one in another case goes
// too.
func TestInheritedDropsGomagisOwnSwitches(t *testing.T) {
	for _, kv := range []string{"GOMAGI_ACTIVE=3", "Gomagi_Record=/tmp/record", "GOMAGI_CHILDLOG=/tmp/log", "GOCOVERDIR=/tmp/cover", "GOMAGI_PARENT=1"} {
		k, v, _ := strings.Cut(kv, "=")
		t.Setenv(k, v)
	}
	for _, kv := range inherited(t.TempDir()) {
		if k, _, _ := strings.Cut(kv, "="); slices.Contains([]string{"GOMAGI_ACTIVE", "GOMAGI_RECORD", "GOMAGI_CHILDLOG", "GOCOVERDIR", EnvParent}, strings.ToUpper(k)) {
			t.Errorf("inherited keeps %s", kv)
		}
	}
}

// TestExecuteNamesItselfAndRemovesWhatTheProcessPassed: the test process
// finds gomagi's process ID in EnvParent, and the file it wrote under its
// own in PassDir is gone when the run ends.
func TestExecuteNamesItselfAndRemovesWhatTheProcessPassed(t *testing.T) {
	if at := os.Getenv("GOTOOL_PASSED_AT"); at != "" {
		if os.Getenv(EnvParent) != strconv.Itoa(os.Getppid()) {
			t.Fatalf("%s = %q, want the parent %d", EnvParent, os.Getenv(EnvParent), os.Getppid())
		}
		pid := strconv.Itoa(os.Getpid())
		if err := os.WriteFile(filepath.Join(PassDir(), pid), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(at, []byte(pid), 0o600); err != nil { // #nosec G703 -- the test below names the file.
			t.Fatal(err)
		}
		return
	}
	t.Parallel()
	at := filepath.Join(t.TempDir(), "pid")
	res, err := Execute(context.Background(), Run{
		Bin: os.Args[0], Args: []string{"-test.run=^TestExecuteNamesItselfAndRemovesWhatTheProcessPassed$"},
		Dir: t.TempDir(), Env: []string{"GOTOOL_PASSED_AT=" + at}, Timeout: time.Minute, TempRoot: t.TempDir(),
	})
	if err != nil || !res.Passed {
		t.Fatalf("the run: %v\n%s", err, res.Output)
	}
	pid, err := os.ReadFile(at) // #nosec G304 -- the file is inside this test's temporary directory.
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(PassDir(), string(pid))); !errors.Is(err, fs.ErrNotExist) { // #nosec G703 -- the process this test started wrote its ID.
		t.Errorf("what process %s passed is still there: %v", pid, err)
	}
}

// TestGoRootOutlivesTheContextOfTheRunThatAsks: every run in the directory
// shares the answer, so the deadline of the first run to ask, such as a run
// whose wait for a worker is short, does not stop the go command.
func TestGoRootOutlivesTheContextOfTheRunThatAsks(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), time.Nanosecond)
	defer cancel()
	<-ctx.Done()
	root, err := goRoot(ctx, t.TempDir())
	if err != nil || root == "" {
		t.Fatalf("goRoot = %q, %v; want the GOROOT", root, err)
	}
}

func TestTestTimeReadsWhatTheTestReported(t *testing.T) {
	t.Parallel()
	out := []byte("=== RUN   TestSlow\n--- PASS: TestSlow (1.02s)\n=== RUN   TestFast\n--- PASS: TestFast (0.00s)\n=== RUN   TestSub\n    --- PASS: TestSub/a (0.30s)\n--- FAIL: TestSub (0.31s)\nPASS\n")
	cases := []struct {
		name string
		want time.Duration
		ok   bool
	}{
		{"TestSlow", 1020 * time.Millisecond, true},
		{"TestFast", 0, true},
		{"TestSub", 310 * time.Millisecond, true},
		{"TestMissing", 0, false},
	}
	for _, c := range cases {
		if got, ok := TestTime(out, c.name); got != c.want || ok != c.ok {
			t.Errorf("TestTime(%s) = %v, %t; want %v, %t", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestCancellationDuringBuildAndExecution(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell stand-in for the go command and test binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "go")
	writeExecutable(t, bin, "#!/bin/sh\ncase $1 in env) exit 0;; esac\necho started > ready\nexec sleep 30\n")
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, mode := range []string{"build", "test"} {
		t.Run(mode, func(t *testing.T) {
			work := t.TempDir()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() {
				if mode == "build" {
					done <- BuildTest(ctx, BuildOptions{ModuleDir: work, ImportPath: ".", Output: filepath.Join(work, "p.test")})
					return
				}
				_, err := Execute(ctx, Run{Dir: work, Bin: bin, Timeout: time.Minute})
				done <- err
			}()
			for {
				if _, err := os.Stat(filepath.Join(work, "ready")); err == nil {
					break
				}
				select {
				case err := <-done:
					t.Fatalf("exited before cancellation: %v", err)
				case <-ctx.Done():
					t.Fatal("process never signaled readiness")
				case <-time.After(10 * time.Millisecond):
				}
			}
			cancel()
			if err := <-done; !errors.Is(err, context.Canceled) {
				t.Errorf("interrupted %s returned %v, want context.Canceled", mode, err)
			}
		})
	}
	// A limit imposed by gomagi still produces a timed-out verdict.
	res, err := Execute(t.Context(), Run{Dir: t.TempDir(), Bin: bin, Timeout: 100 * time.Millisecond})
	if err != nil || !res.TimedOut {
		t.Errorf("test process limit: timed out %t, error %v", res.TimedOut, err)
	}
	// A compiler that exits with an error still yields a build failure.
	writeExecutable(t, bin, "#!/bin/sh\nexit 1\n")
	if _, ok := errors.AsType[*BuildError](BuildTest(t.Context(), BuildOptions{ModuleDir: dir})); !ok {
		t.Error("expected a build error")
	}
}

// TestWithoutCover: gomagi measures coverage itself, so the coverage flags
// of GOFLAGS go, and the others stay as they are written, quotes included.
func TestWithoutCover(t *testing.T) {
	t.Parallel()
	cases := []struct{ in, want string }{
		{"", ""},
		{"-cover", ""},
		{"-race -cover -tags=a", "-race -tags=a"},
		{"--cover=true -covermode=atomic -coverpkg=./... -coverprofile=c.out -v", "-v"},
		{"'-ldflags=-X main.v=1 -s' -cover", "'-ldflags=-X main.v=1 -s'"},
		{"-covermode atomic", "atomic"},
		{"-tags=cover -mod=mod", "-tags=cover -mod=mod"},
		{"\"-coverpkg=a b\" -count=1", "-count=1"},
		// The go command splits at a line break too.
		{"-cover=true\n-tags=extra\r-v", "-tags=extra -v"},
	}
	for _, c := range cases {
		if got := WithoutCover(c.in); got != c.want {
			t.Errorf("WithoutCover(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// TestCoverModeFollowsTheRaceDetector: the go command takes only the
// atomic mode with -race, which counts as the count mode does.
func TestCoverModeFollowsTheRaceDetector(t *testing.T) {
	t.Parallel()
	cases := map[string]string{
		"":               "count",
		"-v":             "count",
		"-race":          "atomic",
		"-tags=a --race": "atomic",
		"-race=true":     "atomic",
		"-race=false":    "count",
		"-tags=race":     "count",
	}
	for flags, want := range cases {
		if got := coverMode(flags); got != want {
			t.Errorf("coverMode(%q) = %q, want %q", flags, got, want)
		}
	}
}

// TestToolKilled: a compiler or a linker that the kernel killed, as it
// does when a container runs out of memory, says nothing about whether the
// package compiles. Taken for a compile error, it made a mutant NOT VIABLE.
func TestToolKilled(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"# example.com/p\n./p.go:3:9: undefined: x\n":                                                false,
		"go build example.com/p: /usr/lib/go/pkg/tool/linux_amd64/compile: signal: killed\n":         true,
		"# example.com/p.test\n/usr/lib/go/pkg/tool/linux_amd64/link: signal: killed\n":              true,
		"go build runtime: /usr/lib/go/pkg/tool/linux_amd64/asm: signal: terminated\n":               true,
		"# example.com/p\n./p.go:3:9: cannot use \"signal: killed\" (untyped string) as int value\n": false,
		"": false,
	}
	for out, want := range cases {
		if got := toolKilled([]byte(out)); got != want {
			t.Errorf("toolKilled(%q) = %v, want %v", out, got, want)
		}
	}
}

// TestDiskFull: a build that ran out of room failed for the disk, and a
// mutant in it is not one that does not compile.
func TestDiskFull(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"# example.com/p\n./p.go:3:9: undefined: x\n":                                                            false,
		"go build example.com/p: write /tmp/go-build1/b001/_pkg_.a: no space left on device\n":                   true,
		"# example.com/p.test\n/usr/lib/go/pkg/tool/linux_amd64/link: writing output: no space left on device\n": true,
		"go build example.com/p: mkdir C:\\tmp\\go-build1: There is not enough space on the disk.\r\n":           true,
		"# example.com/p\n./p.go:3:9: cannot use \"no space left on device\" (untyped string) as int value\n":    false,
		// A quota on the directory, as a tmpfs may have.
		"# example.com/p.test\n/usr/lib/go/pkg/tool/linux_amd64/link: mapping output file failed: disk quota exceeded\n": true,
		// The assembler of a cgo build quotes the message and starts it
		// with a capital.
		"Fatal error: can't fill 256 bytes in section .data of p.o: 'No space left on device'\n": true,
		"": false,
	}
	for out, want := range cases {
		if got := diskFull([]byte(out)); got != want {
			t.Errorf("diskFull(%q) = %v, want %v", out, got, want)
		}
	}
}

// TestArgsRunTheBinaryAsTheGoCommandDoes: go test makes an os.Exit(0)
// inside a test a failure, and passes on a -short it reads in GOFLAGS. A
// binary gomagi starts itself gets both, or a mutant that leaves a test
// early passes, and a test the user skips with -short kills.
func TestArgsRunTheBinaryAsTheGoCommandDoes(t *testing.T) {
	for _, tc := range []struct {
		goflags string
		short   bool
	}{
		{"", false},
		{"-mod=mod", false},
		{"-short", true},
		{"-mod=mod --short=true", true},
		{"-short=false", false},
		{"-short=1 -short=0", false},
		// The go command takes the name the test binary knows as well.
		{"-test.short", true},
		{"-test.short -short=false", false},
		// A field quoted whole is a flag as well.
		{"-short '-test.short=false'", false},
		{`"-short"`, true},
		{"-tags=short", false},
	} {
		t.Setenv("GOFLAGS", tc.goflags)
		args := Selection{}.Args()
		if !slices.Contains(args, "-test.paniconexit0") {
			t.Errorf("GOFLAGS %q: %v has no -test.paniconexit0", tc.goflags, args)
		}
		if got := slices.Contains(args, "-test.short"); got != tc.short {
			t.Errorf("GOFLAGS %q: -test.short is %t in %v, want %t", tc.goflags, got, args, tc.short)
		}
	}
}

// TestEnvIsTheSameInAnotherCheckout: a cache restored into a checkout at
// another path is read back only when the key names no absolute path, so
// the workspace and its modules are named from the module's directory.
func TestEnvIsTheSameInAnotherCheckout(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"go.work":     "go 1.26\n\nuse (\n\t./mod\n\t./peer\n)\n",
		"mod/go.mod":  "module example.com/mod\n\ngo 1.26\n",
		"peer/go.mod": "module example.com/peer\n\ngo 1.26\n",
	}
	var envs []string
	for range 2 {
		env, err := Env(context.Background(), filepath.Join(writeTree(t, files), "mod"))
		if err != nil {
			t.Fatal(err)
		}
		envs = append(envs, env)
	}
	if envs[0] != envs[1] {
		t.Errorf("Env differs between two checkouts of one workspace:\n%s\n%s", envs[0], envs[1])
	}
}

// TestLocalDepsIncludesTheModuleFileOfAReplacedModule: the go.mod of a
// module replaced by a local directory sets the language version its
// packages build with, and it is outside the directory of a package below
// the module's root.
func TestLocalDepsIncludesTheModuleFileOfAReplacedModule(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"app/go.mod":     "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v0.0.0\n\nreplace example.com/dep => ../dep\n",
		"app/app.go":     "package app\n\nimport \"example.com/dep/sub\"\n\n// F adds one to sub.Input.\nfunc F() int { return sub.Input() + 1 }\n",
		"dep/go.mod":     "module example.com/dep\n\ngo 1.21\n",
		"dep/sub/sub.go": "package sub\n\n// Input returns two.\nfunc Input() int { return 2 }\n",
	})
	_, got, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: filepath.Join(root, "app"), ImportPath: "example.com/app"})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, "dep", "go.mod"); !slices.Contains(got, want) {
		t.Errorf("LocalDeps files = %v, want %s among them", got, want)
	}
}

// TestLocalDepsIncludesAVendoredPackage: the source the tests build from
// the vendor directory can be edited while go.mod, go.sum and
// vendor/modules.txt stay as they are.
func TestLocalDepsIncludesAVendoredPackage(t *testing.T) {
	t.Parallel()
	root := writeTree(t, map[string]string{
		"go.mod":                      "module example.com/app\n\ngo 1.26\n\nrequire example.com/dep v1.0.0\n",
		"app.go":                      "package app\n\nimport \"example.com/dep\"\n\n// F adds one to dep.N.\nfunc F() int { return dep.N + 1 }\n",
		"vendor/modules.txt":          "# example.com/dep v1.0.0\n## explicit; go 1.22\nexample.com/dep\n",
		"vendor/example.com/dep/d.go": "package dep\n\n// N is one.\nconst N = 1\n",
	})
	dirs, files, err := LocalDeps(context.Background(), BuildOptions{ModuleDir: root, ImportPath: "example.com/app"})
	if err != nil {
		t.Fatal(err)
	}
	dep := filepath.Join(root, "vendor", "example.com", "dep")
	if !slices.Contains(dirs, dep) || !slices.Contains(files, filepath.Join(dep, "d.go")) {
		t.Errorf("LocalDeps = %v, %v; want the vendored package %s and its file", dirs, files, dep)
	}
}

// TestRelativeFollowsTheLinksOfAFileThatIsMissing: the go.sum of a module
// often does not exist, and its directory can be reached through a link,
// as a temporary directory is on macOS.
func TestRelativeFollowsTheLinksOfAFileThatIsMissing(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("making a symbolic link needs a privilege on Windows")
	}
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "real"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	if got := relative(filepath.Join(root, "real"), filepath.Join(root, "link", "go.sum")); got != "go.sum" {
		t.Errorf("relative = %q, want go.sum", got)
	}
}
