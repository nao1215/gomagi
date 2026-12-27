// Package gotool runs the go command and compiled test binaries.
package gotool

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Overlay maps a source path the go command reads to the file that replaces
// it. A path that does not exist adds a file to its package.
type Overlay map[string]string

// OverlayEnv returns the GOFLAGS entry that makes every go command a test
// starts, such as a go build of the package's command, read the overlay
// file at path, after the flags GOFLAGS already holds.
func OverlayEnv(path string) string {
	flag := "-overlay=" + path
	if strings.ContainsAny(path, " \t'\"") {
		// GOFLAGS splits on spaces and reads quoted fields as one.
		flag = "'" + flag + "'"
	}
	return "GOFLAGS=" + strings.TrimSpace(os.Getenv("GOFLAGS")+" "+flag)
}

// goFlags splits the value of GOFLAGS into its fields as the go command
// does: at spaces, but for a field that is quoted whole.
func goFlags(flags string) []string {
	var out []string
	for flags = strings.TrimSpace(flags); flags != ""; flags = strings.TrimSpace(flags) {
		end := strings.IndexAny(flags, " \t\n\r")
		if q := flags[0]; q == '\'' || q == '"' {
			if i := strings.IndexByte(flags[1:], q); i >= 0 {
				end = i + 2
			}
		}
		if end < 0 || end > len(flags) {
			end = len(flags)
		}
		out = append(out, flags[:end])
		flags = flags[end:]
	}
	return out
}

// flagOf returns the name and the value of the GOFLAGS field f, without
// its dashes and quotes.
func flagOf(f string) (name, value string) {
	if len(f) > 1 && (f[0] == '\'' || f[0] == '"') && f[len(f)-1] == f[0] {
		f = f[1 : len(f)-1]
	}
	name, value, _ = strings.Cut(strings.TrimLeft(f, "-"), "=")
	return name, value
}

// WithoutCover returns the value flags of GOFLAGS without the flags that
// ask for coverage. gomagi measures coverage itself, in one build; with
// them every build would be instrumented, and the sources that packages
// are loaded from would be the instrumented ones, which hold no mutant.
func WithoutCover(flags string) string {
	var kept []string
	for _, f := range goFlags(flags) {
		switch name, _ := flagOf(f); name {
		case "cover", "covermode", "coverpkg", "coverprofile":
		default:
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, " ")
}

// coverMode returns the coverage mode for a build under the GOFLAGS value
// flags: count, or atomic with the race detector, which accepts no other
// and counts as count does.
func coverMode(flags string) string {
	for _, f := range goFlags(flags) {
		if name, value := flagOf(f); name == "race" && value != "false" && value != "0" {
			return "atomic"
		}
	}
	return "count"
}

// WithCover returns the GOFLAGS value flags with what makes every build of
// the go command count the runs of each line, in the mode gomagi's own
// coverage build has. The go command's default mode only says that a line
// ran.
func WithCover(flags string) string {
	return strings.TrimSpace(flags + " -cover -covermode=" + coverMode(flags))
}

// WriteOverlay writes o as a go command overlay file at path.
func WriteOverlay(path string, o Overlay) error {
	b, err := json.Marshal(struct {
		Replace Overlay `json:"Replace"`
	}{o})
	if err != nil {
		return fmt.Errorf("encode overlay: %w", err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		return fmt.Errorf("write overlay: %w", err)
	}
	return nil
}

// BuildOptions configures BuildTest.
type BuildOptions struct {
	// ModuleDir is the directory the go command runs in.
	ModuleDir string
	// ImportPath names the package whose tests are compiled.
	ImportPath string
	// Output is the path of the test binary.
	Output string
	// OverlayFile is an overlay file; empty means none.
	OverlayFile string
	// Tags are build tags, comma separated; empty means none.
	Tags string
	// Cover instruments the package so a run can write a coverage profile.
	Cover bool
	// CoverPkg, with Cover, names the packages to instrument, separated by
	// commas, in place of the one whose tests are compiled.
	CoverPkg string
}

// CompileError is a compiler diagnostic that names a source position.
type CompileError struct {
	File string
	Line int
	Text string
}

// BuildError is returned when the test binary does not compile.
type BuildError struct {
	Output string
	Errors []CompileError
}

func (e *BuildError) Error() string {
	return "build failed:\n" + e.Output
}

// BuildTest compiles the test binary of one package.
func BuildTest(ctx context.Context, o BuildOptions) error {
	args := []string{"test", "-c", "-vet=off", "-o", o.Output}
	if o.Cover {
		args = append(args, "-cover", "-covermode="+coverMode(os.Getenv("GOFLAGS")))
		if o.CoverPkg != "" {
			args = append(args, "-coverpkg="+o.CoverPkg)
		}
	}
	if o.OverlayFile != "" {
		args = append(args, "-overlay", o.OverlayFile)
	}
	if o.Tags != "" {
		args = append(args, "-tags", o.Tags)
	}
	args = append(args, o.ImportPath)
	cmd := goCommand(ctx, o.ModuleDir, args...)
	cmd.Env = append(cmd.Env, buildTemp(o.Output)...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if _, exited := errors.AsType[*exec.ExitError](err); !exited {
		return fmt.Errorf("run go test -c: %w", err)
	}
	if toolKilled(out) {
		return fmt.Errorf("run go test -c: a tool of the build was killed, as the kernel does when memory runs out: %s", strings.TrimSpace(string(out)))
	}
	if diskFull(out) {
		return fmt.Errorf("run go test -c: the disk is full: %s", strings.TrimSpace(string(out)))
	}
	return &BuildError{Output: string(out), Errors: parseCompileErrors(o.ModuleDir, out)}
}

// diskFull reports whether out, the output of a failed build, says that a
// file could not be written for lack of room. Such a build says nothing
// about the code either.
func diskFull(out []byte) bool {
	return noRoom.Match(out)
}

var noRoom = regexp.MustCompile(`(?mi): '?(no space left on device|disk quota exceeded|there is not enough space on the disk\.)'?\s*$`)

// buildTemp returns the setting that has the go command build beside
// output, in gomagi's work directory. The go command removes the directory
// it builds in when it ends, and a build that is interrupted ends without
// that, so the directory would stay in the temporary directory. A user who
// chose GOTMPDIR keeps it.
func buildTemp(output string) []string {
	if storedTemp() != "" {
		return nil
	}
	dir := filepath.Join(filepath.Dir(output), "go-tmp")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil
	}
	return []string{"GOTMPDIR=" + dir}
}

// storedTemp is GOTMPDIR as the go command has it, from the environment or
// from what go env -w stored.
var storedTemp = sync.OnceValue(func() string {
	out, err := goCommand(context.Background(), "", "env", "GOTMPDIR").Output()
	if err != nil {
		return os.Getenv("GOTMPDIR")
	}
	return strings.TrimSpace(string(out))
})

// toolKilled reports whether out, the output of a failed build, says that
// a signal ended the compiler, the linker or another tool of the go
// command. Such a build says nothing about the code.
func toolKilled(out []byte) bool {
	return toolSignal.Match(out)
}

var toolSignal = regexp.MustCompile(`(?m)^\S.*[/\\][a-z0-9]+(\.exe)?: signal: (killed|terminated)\s*$`)

var compileErrorLine = regexp.MustCompile(`^(.+?\.go):(\d+):(?:\d+:)? (.*)$`)

func parseCompileErrors(dir string, out []byte) []CompileError {
	var errs []CompileError
	sc := bufio.NewScanner(bytes.NewReader(out))
	for sc.Scan() {
		m := compileErrorLine.FindStringSubmatch(strings.TrimSpace(sc.Text()))
		if m == nil {
			continue
		}
		line, err := strconv.Atoi(m[2])
		if err != nil {
			continue
		}
		file := m[1]
		if !filepath.IsAbs(file) {
			file = filepath.Join(dir, file)
		}
		errs = append(errs, CompileError{File: filepath.Clean(file), Line: line, Text: m[3]})
	}
	return errs
}

// goCommand returns the go command with args run in dir, with PWD naming
// dir, so the go command keeps a path through a symbolic link as it is.
func goCommand(ctx context.Context, dir string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, "go", args...) // #nosec G204 -- the arguments are gomagi's own flags and the package the user named.
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PWD="+dir)
	// Canceling kills the compilers and tools the go command started too,
	// and a descendant that keeps the output open is not waited for long.
	newGroup(cmd)
	cmd.WaitDelay = time.Second
	return cmd
}

// CoverText converts the coverage data that instrumented processes wrote
// into dir, through GOCOVERDIR, into a text profile at out. It reports
// false, writing nothing, when dir holds no data.
func CoverText(ctx context.Context, dir, out string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		return false, err
	}
	cmd := exec.CommandContext(ctx, "go", "tool", "covdata", "textfmt", "-i="+dir, "-o="+out) // #nosec G204 -- both paths are in gomagi's work directory.
	if b, err := cmd.CombinedOutput(); err != nil {
		return false, fmt.Errorf("go tool covdata textfmt: %w: %s", err, strings.TrimSpace(string(b)))
	}
	return true, nil
}

// ListTests returns the tests, examples and fuzz targets of the test binary
// r.Bin, in the order the binary lists them. Benchmarks are left out. The
// listing runs package initialization and TestMain, so it runs as any other
// run does: within r.Timeout, in its own temporary directory, and with every
// process it leaves stopped.
func ListTests(ctx context.Context, r Run) ([]string, error) {
	r.Args = []string{"-test.list", "."}
	res, err := Execute(ctx, r)
	switch {
	case err != nil:
		return nil, fmt.Errorf("list tests of %s: %w", r.Bin, err)
	case res.TimedOut:
		return nil, fmt.Errorf("list tests of %s: no answer within %v", r.Bin, r.Timeout)
	case !res.Passed:
		return nil, fmt.Errorf("list tests of %s: exit status %d:\n%s", r.Bin, res.ExitCode, res.Output)
	}
	return testNames(res.Output), nil
}

// testNameRE matches a test, example or fuzz target name; a line TestMain
// printed does not match.
var testNameRE = regexp.MustCompile(`^(Test|Example|Fuzz)[\p{L}\p{N}_]*$`)

// testNames returns the names -test.list printed, benchmarks left out.
func testNames(out []byte) []string {
	var names []string
	for line := range strings.SplitSeq(string(out), "\n") {
		if line = strings.TrimSpace(line); testNameRE.MatchString(line) {
			names = append(names, line)
		}
	}
	return names
}

// ModuleFiles are the files at a module root that change what its builds
// resolve.
var ModuleFiles = []string{"go.mod", "go.sum"}

// IsSource reports whether the file at rel is Go source.
func IsSource(rel string) bool {
	return strings.HasSuffix(rel, ".go")
}

// ForeignDir reports whether the directory at path, rel with slashes within
// a package directory, belongs to something other than the package: .git, a
// nested module, or another package, which is a directory with Go files
// outside testdata.
func ForeignDir(path, rel string) bool {
	if filepath.Base(path) == ".git" {
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		return true
	}
	if slices.Contains(strings.Split(rel, "/"), "testdata") {
		return false
	}
	entries, err := os.ReadDir(path)
	return err == nil && slices.ContainsFunc(entries, func(e os.DirEntry) bool {
		return !e.IsDir() && IsSource(e.Name())
	})
}

// Selection is which tests one run of a test binary runs, and how.
type Selection struct {
	// Only, when set, runs just these top-level tests. Each test runs
	// once, whatever the test cache holds.
	Only []string
	// Skip, when set, leaves out these top-level tests.
	Skip []string
	// FailFast stops at the first failing test.
	FailFast bool
	// Verbose reports each test, so a skip is seen.
	Verbose bool
	// CoverProfile, when set, writes a coverage profile there.
	CoverProfile string
	// Timeout, when set, makes the binary panic once it runs that long and
	// name the tests still running, which Result.Hung lists.
	Timeout time.Duration
}

// Args returns the test binary flags of s, with the two the go command
// adds to a binary it runs: an os.Exit(0) inside a test fails it, and a
// -short in GOFLAGS reaches the tests.
func (s Selection) Args() []string {
	args := []string{"-test.count=1", "-test.paniconexit0"}
	if shortAsked(os.Getenv("GOFLAGS")) {
		args = append(args, "-test.short")
	}
	if len(s.Only) > 0 {
		args = append(args, "-test.run", exactly(s.Only))
	}
	if len(s.Skip) > 0 {
		args = append(args, "-test.skip", exactly(s.Skip))
	}
	if s.FailFast {
		args = append(args, "-test.failfast")
	}
	if s.Verbose {
		args = append(args, "-test.v")
	}
	if s.CoverProfile != "" {
		args = append(args, "-test.coverprofile", s.CoverProfile)
	}
	if s.Timeout > 0 {
		args = append(args, "-test.timeout="+s.Timeout.String())
	}
	return args
}

// shortAsked reports whether goflags, the value of GOFLAGS, asks for
// -short, or for -test.short, its other name. The last of several decides,
// as for the go command.
func shortAsked(goflags string) bool {
	short := false
	for _, f := range goFlags(goflags) {
		name, value := flagOf(f)
		if (name != "short" && name != "test.short") || !strings.HasPrefix(strings.TrimLeft(f, `'"`), "-") {
			continue
		}
		short = true
		if b, err := strconv.ParseBool(value); err == nil {
			short = b
		}
	}
	return short
}

// exactly is the -test.run expression that matches the top-level tests
// names and nothing else.
func exactly(names []string) string {
	quoted := make([]string, len(names))
	for i, n := range names {
		quoted[i] = regexp.QuoteMeta(n)
	}
	return "^(" + strings.Join(quoted, "|") + ")$"
}

// Selected returns the top-level tests that args select with the
// expression Selection.Args writes, and false when args select none by
// name, as for the whole suite.
func Selected(args []string) ([]string, bool) {
	i := slices.Index(args, "-test.run")
	if i < 0 || i+1 >= len(args) {
		return nil, false
	}
	inner, prefixed := strings.CutPrefix(args[i+1], "^(")
	inner, suffixed := strings.CutSuffix(inner, ")$")
	if !prefixed || !suffixed || inner == "" {
		return nil, false
	}
	names := strings.Split(inner, "|")
	for k, n := range names {
		names[k] = strings.ReplaceAll(n, `\`, "")
	}
	return names, true
}

// TestBinary names the test binary of the package importPath in dir as go
// test names it: the last element of the path, or the one before a major
// version suffix such as v2, then ".test". Tests may check the name, as
// spf13/cobra's do to tell its own flags from the testing package's.
// Windows runs a file only when its name ends in an executable extension.
func TestBinary(dir, importPath string) string {
	name := path.Base(importPath)
	if parent := path.Dir(importPath); parent != "." && majorSuffix(name) {
		name = path.Base(parent)
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(dir, name+".test.exe")
	}
	return filepath.Join(dir, name+".test")
}

// majorSuffix reports whether elem is a major version suffix, v2 or above.
func majorSuffix(elem string) bool {
	n, err := strconv.Atoi(strings.TrimPrefix(elem, "v"))
	return strings.HasPrefix(elem, "v") && err == nil && n >= 2 && elem == "v"+strconv.Itoa(n)
}

// Run is one execution of a test binary.
type Run struct {
	Bin     string
	Dir     string
	Env     []string
	Args    []string
	Timeout time.Duration
	// Memory stops the test process once its resident memory passes this many
	// bytes, where the platform lets gomagi read it; 0 means no limit.
	Memory uint64
	// TempRoot, when set, holds a new directory that the run uses as its
	// temporary directory and that is removed afterwards, so that tests
	// writing one fixed name under os.TempDir in several processes at once
	// do not collide.
	TempRoot string
	// TestLog, when set, has the binary log there the environment variables
	// and files the tests read, as go test has it do for its cache;
	// ReadTestLog reads it.
	TestLog string
	// Resident, when set, names the top-level tests of a fail-fast run in
	// the order to run them; such a run may run them one at a time in a
	// Worker instead of a process of its own.
	Resident []string
}

// Result is the outcome of a Run.
type Result struct {
	Passed   bool
	TimedOut bool
	// OutOfMemory reports that the process was stopped for using more
	// memory than Run.Memory allows.
	OutOfMemory bool
	// ExitCode is the exit status of a process that ran to its end.
	ExitCode int
	Elapsed  time.Duration
	// CPU is the processor time the process and the children it waited for
	// used, on Linux; it is 0 elsewhere and when the process was stopped.
	CPU time.Duration
	// Failed lists the top-level tests the binary reported as failing.
	Failed []string
	// Skipped lists the top-level tests that skipped themselves or one of
	// their subtests; the binary reports skips only under -test.v.
	Skipped []string
	// Hung lists the top-level tests still running when the binary's own
	// time limit, Selection.Timeout, fired.
	Hung []string
	// Output is what the process printed, up to its first megabyte.
	Output []byte
	// Ran and Waited are how long the run's processes ran on a processor and
	// waited for one before its time limit stopped it, where WaitedKnown
	// reports that gomagi could tell: on Linux, for a run that timed out.
	Ran, Waited time.Duration
	WaitedKnown bool
}

// maxOutput bounds how much of a run's output is kept; a mutant that loops
// while printing must not exhaust memory.
const maxOutput = 1 << 20

// Execute runs r and reports how it ended. A non-zero exit is a failure, not
// an error. Cancellation by the caller interrupts the run with an error.
func Execute(parent context.Context, r Run) (Result, error) {
	// The time limit starts with the process: it bounds what the tests do,
	// and on a loaded Windows runner the preparation alone outlasted a
	// two-second limit.
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	args := r.Args
	if r.TestLog != "" {
		args = append(slices.Clone(args), "-test.testlogfile", r.TestLog)
	}
	goroot, err := goRoot(ctx, r.Dir)
	if err != nil {
		return Result{}, err
	}
	cmd := exec.CommandContext(ctx, r.Bin, args...) // #nosec G204 -- r.Bin is a test binary gomagi compiled.
	cmd.Dir = r.Dir
	cmd.Env = append(inherited(goroot), r.Env...)
	if r.Dir != "" {
		// As under go test, PWD names the directory the test runs in. An
		// inherited one names another, and a go command the test starts
		// would then resolve symbolic links in its directory and miss an
		// overlay that names the files by the linked path.
		cmd.Env = append(cmd.Env, "PWD="+r.Dir)
	}
	tmp, removeTemp, err := privateTemp(cmd, r.TempRoot)
	if err != nil {
		return Result{}, fmt.Errorf("create a temporary directory for %s: %w", r.Bin, err)
	}
	defer removeTemp()
	cmd.Env = append(cmd.Env, EnvParent+"="+strconv.Itoa(os.Getpid()))
	cmd.WaitDelay = time.Second
	g := newGroup(cmd)
	defer g.close()
	out := &limitedBuffer{limit: maxOutput}
	cmd.Stdout = out
	cmd.Stderr = out
	// The directory is there before the process writes into it.
	passed := PassDir()
	start := time.Now()
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", r.Bin, err)
	}
	defer dropPassed(passed, cmd.Process.Pid)
	var ran, waited time.Duration
	var waitedKnown atomic.Bool
	pid := cmd.Process.Pid
	limit := time.AfterFunc(r.Timeout, func() {
		if r, w, ok := schedTimes(pid); ok {
			ran, waited = r, w
			waitedKnown.Store(true)
		}
		cancel()
	})
	defer limit.Stop()
	if err := g.started(); err != nil {
		return Result{}, errors.Join(err, g.kill(), cmd.Wait())
	}
	err, exceeded, killErr := waitWatched(ctx, g, r.Memory)
	// A test may leave a child process behind, and a mutant may keep one
	// from ever ending. The group catches the processes that stay in it, and
	// stopLeftovers those that left it but kept the run's TMPDIR; a child
	// that left both can outlive the run.
	if err := stopLeftovers(g, tmp); err != nil {
		return Result{}, fmt.Errorf("stop the processes %s left: %w", r.Bin, err)
	}
	if parent.Err() != nil {
		return Result{}, errors.Join(parent.Err(), killErr)
	}
	reports := out.reports()
	res := Result{Elapsed: time.Since(start), CPU: cpuTime(cmd.ProcessState), Failed: reported(reports, failLine), Skipped: reported(reports, skipLine), Hung: hung(reports), Output: out.Bytes()}
	// The limit stores waited before it stops the process, so a run it
	// stopped finds it set.
	if waitedKnown.Load() {
		res.Ran, res.Waited, res.WaitedKnown = ran, waited, true
	}
	return settle(res, r.Bin, cmd, err, exceeded, ctx.Err() != nil, killErr)
}

// settle tells from how the process of bin ended whether res passed, failed,
// timed out or went past the memory limit.
func settle(res Result, bin string, cmd *exec.Cmd, err error, exceeded, stopped bool, killErr error) (Result, error) {
	if killErr != nil {
		return res, fmt.Errorf("stop %s past the memory limit: %w", bin, killErr)
	}
	if exceeded {
		res.OutOfMemory = true
		return res, nil
	}
	if stopped {
		res.TimedOut = true
		return res, nil
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		// The test process ended, but a child it started still held its
		// output open; the group is gone now and the process's own exit
		// status decides.
		err = nil
		if !cmd.ProcessState.Success() {
			return exited(res, cmd.ProcessState.ExitCode()), nil
		}
	}
	if err == nil {
		res.Passed = true
		return exited(res, 0), nil
	}
	if exitErr, ok := errors.AsType[*exec.ExitError](err); ok {
		return exited(res, exitErr.ExitCode()), nil
	}
	return res, fmt.Errorf("run %s: %w", bin, err)
}

// panicExit is the exit status of a Go program that panicked, as a test
// binary past its -test.timeout does.
const panicExit = 2

// exited returns res for a process that ended on its own with the status
// code. Only a panic leaves tests hung: a test can print the lines of
// that panic itself, as the tests of a tool that reads test output do, and
// pass or fail like any other.
func exited(res Result, code int) Result {
	res.ExitCode = code
	if code != panicExit {
		res.Hung = nil
	}
	return res
}

// EnvParent holds gomagi's process ID in the environment of every test
// process gomagi starts. A process of the rewritten package whose parent
// it names writes what gomagi set for it into PassDir, and one that finds
// the variable missing was started with an environment made from nothing
// and reads what its parent wrote.
const EnvParent = "GOMAGI_PARENT"

// passedFor is how long a file may stay in PassDir. A run that ended
// without removing its files leaves them, and no test process runs for a
// day.
const passedFor = 24 * time.Hour

// PassDir returns the directory that holds, under the process ID of each
// running test process, the variables gomagi set for it. The rewritten
// package holds the same path, from schemata.PassDir. Without a cache
// directory of the user it returns nothing, and nothing is passed: a
// directory under the shared temporary one could be made by another user.
// A directory that cannot be made passes nothing either, and the
// processes a test starts with an environment of its own then run without
// a mutant, as they did before.
var PassDir = sync.OnceValue(func() string {
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	dir := filepath.Join(base, "gomagi", "passed")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return dir
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return dir
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > passedFor {
			_ = os.Remove(filepath.Join(dir, e.Name())) //nolint:errcheck // a file that stays is removed by a later run.
		}
	}
	return dir
})

// dropPassed removes what the test process pid wrote into dir. A process
// that wrote nothing leaves nothing to remove.
func dropPassed(dir string, pid int) {
	if dir == "" {
		return
	}
	for _, name := range []string{strconv.Itoa(pid), strconv.Itoa(pid) + ".tmp"} {
		_ = os.Remove(filepath.Join(dir, name)) //nolint:errcheck // see PassDir.
	}
}

// inherited returns the environment of gomagi without the variables that
// would change what a test binary does behind gomagi's back: GOCOVERDIR
// makes a cover-instrumented binary write coverage data, an inherited
// GOMAGI_ACTIVE would select a mutant, an inherited GOMAGI_RECORD would
// name a record no run of gomagi asked for, and an inherited
// GOMAGI_CHILDLOG would have every run note the processes it starts.
//
// It also sets up pgregory.net/rapid, which a binary without rapid ignores.
// RAPID_SHRINKTIME is zero: a failing property spends up to thirty seconds
// making its input smaller, which changes neither that it failed nor which
// test failed. RAPID_SEED is fixed unless the environment sets it, so every
// run of a property draws the inputs it drew while its coverage was
// measured, and a mutant that one input in three reveals gets the same
// verdict on every run instead of whichever its draws gave. RAPID_NOFAILFILE
// keeps a failing run from writing a fail file under testdata, which every
// later run of the property replays first, those of other mutants
// included; with the seed fixed, a repeat reproduces the failure without it.
//
// As go test does, it puts goroot's bin first in PATH and sets GOROOT to
// goroot, the Go that builds the test binary, so that a test that starts
// the go command, as analysistest does, gets that Go and not an older one
// the environment names when the module's go line made the go command
// switch toolchains.
func inherited(goroot string) []string {
	var env []string
	seeded := false
	for _, kv := range os.Environ() {
		// Windows reads the names of variables in any case.
		name, _, _ := strings.Cut(kv, "=")
		switch name = strings.ToUpper(name); name {
		case "GOCOVERDIR", "GOMAGI_ACTIVE", "GOMAGI_RECORD", "GOMAGI_CHILDLOG", EnvParent, "RAPID_SHRINKTIME", "RAPID_NOFAILFILE", "GOROOT", "PATH":
			continue
		case "RAPID_SEED":
			seeded = true
		}
		env = append(env, kv)
	}
	env = append(env, "GOROOT="+goroot, "PATH="+filepath.Join(goroot, "bin")+string(os.PathListSeparator)+os.Getenv("PATH"))
	env = append(env, "RAPID_SHRINKTIME=0s", "RAPID_NOFAILFILE=true")
	if !seeded {
		env = append(env, "RAPID_SEED=1")
	}
	return env
}

// waitWatched waits for the group's process while watching its memory. It
// returns what the wait returned, whether the process went past limit and
// was killed for it, and the error of that kill.
func waitWatched(ctx context.Context, g *group, limit uint64) (waitErr error, exceeded bool, killErr error) {
	var over atomic.Bool
	watchCtx, stopWatch := context.WithCancel(ctx)
	watched := make(chan struct{})
	go func() {
		defer close(watched)
		watchMemory(watchCtx, g.cmd.Process.Pid, limit, func() {
			over.Store(true)
			killErr = g.kill()
		})
	}()
	waitErr = g.cmd.Wait()
	stopWatch()
	<-watched
	return waitErr, over.Load(), killErr
}

// stopLeftovers kills what a run left running: its group, and, by their
// temporary directory tmp, children that moved to a group of their own.
func stopLeftovers(g *group, tmp string) error {
	if err := g.kill(); err != nil {
		return err
	}
	if tmp == "" {
		return nil
	}
	return killStrays("TMPDIR="+tmp, g.cmd.Process.Pid)
}

// privateTemp makes a new directory under root the temporary directory of
// cmd and returns it and what removes it; with no root it changes nothing.
// The directory also names the processes the run started, wherever they
// moved.
func privateTemp(cmd *exec.Cmd, root string) (string, func(), error) {
	if root == "" {
		return "", func() {}, nil
	}
	// A test that removes a directory above its own can remove root; the
	// runs after it make it again.
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", nil, err
	}
	tmp, err := os.MkdirTemp(root, "")
	if err != nil {
		return "", nil, err
	}
	// TMPDIR is os.TempDir on Unix; TMP and TEMP on Windows.
	cmd.Env = append(cmd.Env, "TMPDIR="+tmp, "TMP="+tmp, "TEMP="+tmp)
	return tmp, func() {
		// Best effort: what stays goes with gomagi's work directory when
		// the run ends, so a failure here changes nothing about the run.
		if err := RemoveAll(tmp); err != nil {
			return
		}
	}, nil
}

// The lines of a test binary's output that report the results of tests.
const (
	failLine     = "--- FAIL: "
	skipLine     = "--- SKIP: "
	timeoutPanic = "panic: test timed out after "
)

// reported lists, once each, the top-level tests of the result lines that
// start with prefix, such as "--- FAIL: ".
func reported(out []byte, prefix string) []string {
	var names []string
	seen := map[string]bool{}
	for line := range strings.SplitSeq(string(out), "\n") {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), prefix)
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(rest, " ")
		top, _, _ := strings.Cut(name, "/")
		if !seen[top] {
			seen[top] = true
			names = append(names, top)
		}
	}
	return names
}

// TestTime returns how long the top-level test name took, as the test
// binary reported it under -test.v, and whether it did. A process takes
// time to start, which on a busy machine can outweigh what the test itself
// takes, so it orders tests by speed better than the run's elapsed time.
func TestTime(out []byte, name string) (time.Duration, bool) {
	for line := range strings.SplitSeq(string(out), "\n") {
		for _, prefix := range []string{"--- PASS: ", failLine, skipLine} {
			rest, ok := strings.CutPrefix(line, prefix+name+" (")
			if !ok {
				continue
			}
			secs, _, ok := strings.Cut(rest, "s)")
			if d, err := time.ParseDuration(secs + "s"); ok && err == nil {
				return d, true
			}
		}
	}
	return 0, false
}

// hung lists, once each, the top-level tests that the panic of a test
// binary past its -test.timeout names as running.
func hung(out []byte) []string {
	_, rest, ok := strings.Cut(string(out), timeoutPanic)
	if !ok {
		return nil
	}
	_, rest, ok = strings.Cut(rest, "running tests:\n")
	if !ok {
		return nil
	}
	var names []string
	for line := range strings.SplitSeq(rest, "\n") {
		entry, ok := strings.CutPrefix(line, "\t\t")
		if !ok {
			break
		}
		name, _, _ := strings.Cut(entry, " ")
		top, _, _ := strings.Cut(name, "/")
		if !slices.Contains(names, top) {
			names = append(names, top)
		}
	}
	return names
}

// limitedBuffer keeps the first limit bytes written to it. Past them it
// keeps, up to limit bytes more, only the lines that name a failing, skipped
// or hung test, so a test that prints a lot before it fails is still named.
type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
	// line holds the start of the line under way past the limit, and results
	// the lines past the limit that report a test's result. listing is set
	// within the list of running tests a timeout panic prints.
	line    []byte
	results bytes.Buffer
	listing bool
}

// maxLine bounds how much of a line past the limit is kept; a result line
// needs only its start.
const maxLine = 4 << 10

func (b *limitedBuffer) Write(p []byte) (int, error) {
	b.add(p)
	return len(p), nil
}

// add keeps what of p fits, and past the limit the result lines of p.
func (b *limitedBuffer) add(p []byte) {
	if room := b.limit - b.buf.Len(); room > 0 {
		n := min(room, len(p))
		b.buf.Write(p[:n])
		p = p[n:]
		if b.buf.Len() < b.limit {
			return
		}
		// The limit is reached: carry what the kept lines say into the
		// lines past it, and the line that crosses it over.
		kept := b.buf.Bytes()
		end := bytes.LastIndexByte(kept, '\n') + 1
		for line := range bytes.Lines(kept[:end]) {
			_, b.listing = result(line, b.listing)
		}
		b.extend(kept[end:])
	}
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			b.extend(p)
			return
		}
		b.extend(p[:i+1])
		var keep bool
		if keep, b.listing = result(b.line, b.listing); keep && b.results.Len()+len(b.line) <= b.limit {
			b.results.Write(b.line)
			if b.line[len(b.line)-1] != '\n' {
				b.results.WriteByte('\n')
			}
		}
		b.line = b.line[:0]
		p = p[i+1:]
	}
}

// extend adds p to the line under way, up to maxLine bytes.
func (b *limitedBuffer) extend(p []byte) {
	b.line = append(b.line, p[:min(len(p), max(maxLine-len(b.line), 0))]...)
}

// result reports whether line names a test's result to reported or hung,
// and whether the lines after it are within the list of running tests of a
// timeout panic, given whether line is.
func result(line []byte, listing bool) (keep, listingAfter bool) {
	if listing && bytes.HasPrefix(line, []byte("\t")) {
		return true, true
	}
	if bytes.Contains(line, []byte(timeoutPanic)) {
		return true, true
	}
	t := bytes.TrimSpace(line)
	return bytes.HasPrefix(t, []byte(failLine)) || bytes.HasPrefix(t, []byte(skipLine)), false
}

// reports returns what reported and hung read: the output kept, up to its
// last whole line once the limit cut it, then the result lines past the
// limit, the one under way included.
func (b *limitedBuffer) reports() []byte {
	kept := b.buf.Bytes()
	if len(kept) < b.limit {
		return kept
	}
	out := slices.Concat(kept[:bytes.LastIndexByte(kept, '\n')+1], b.results.Bytes())
	if keep, _ := result(b.line, b.listing); keep {
		out = append(out, b.line...)
	}
	return out
}

func (b *limitedBuffer) Bytes() []byte { return b.buf.Bytes() }

// LocalDeps returns the directories of local packages the tests of o.ImportPath
// build, and the files the go command reads from them, including embedded data
// and the go.mod of a module replaced by a local directory. Packages in the
// workspace, replaced by a local directory or in the module's vendor
// directory can change without go.sum changing.
func LocalDeps(ctx context.Context, o BuildOptions) (dirs, files []string, err error) {
	fields := []string{
		"ImportPath", "Dir", "Module", "GoFiles", "CgoFiles", "CFiles", "CXXFiles", "MFiles", "HFiles", "FFiles", "SFiles",
		"SwigFiles", "SwigCXXFiles", "SysoFiles", "EmbedFiles", "TestGoFiles", "XTestGoFiles", "TestEmbedFiles", "XTestEmbedFiles",
	}
	args := []string{"list", "-deps", "-test", "-buildvcs=false", "-json=" + strings.Join(fields, ",")}
	if o.Tags != "" {
		args = append(args, "-tags", o.Tags)
	}
	args = append(args, o.ImportPath)
	cmd := goCommand(ctx, o.ModuleDir, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, nil, fmt.Errorf("go list -deps %s: %w: %s", o.ImportPath, err, strings.TrimSpace(stderr.String()))
	}
	dec := json.NewDecoder(bytes.NewReader(out))
	for dec.More() {
		var p listedPackage
		if err := dec.Decode(&p); err != nil {
			return nil, nil, fmt.Errorf("go list -deps %s: %w", o.ImportPath, err)
		}
		if p.local(o.ModuleDir) {
			dirs = append(dirs, p.Dir)
			files = append(files, p.buildFiles(o.ImportPath)...)
			if m := p.Module; m.Replace != nil && m.GoMod != "" {
				files = append(files, m.GoMod)
			}
		}
	}
	slices.Sort(dirs)
	slices.Sort(files)
	return slices.Compact(dirs), slices.Compact(files), nil
}

// listedPackage is what LocalDeps asks go list about each package.
type listedPackage struct {
	ImportPath string
	Dir        string
	Module     *struct {
		Main    bool
		GoMod   string
		Replace *struct{ Version string }
	}
	GoFiles, CgoFiles, CFiles, CXXFiles, MFiles, HFiles, FFiles, SFiles, SwigFiles, SwigCXXFiles, SysoFiles []string
	EmbedFiles, TestGoFiles, XTestGoFiles, TestEmbedFiles, XTestEmbedFiles                                  []string
}

// local reports whether the sources of p come from a workspace, a local
// replacement or the vendor directory of the module in root.
func (p listedPackage) local(root string) bool {
	if p.Module == nil {
		return false
	}
	if p.Module.Main || p.Module.Replace != nil && p.Module.Replace.Version == "" {
		return true
	}
	rel, err := filepath.Rel(filepath.Join(root, "vendor"), p.Dir)
	return err == nil && filepath.IsLocal(rel)
}

// buildFiles returns the files of p that a build of the tests of target
// reads.
func (p listedPackage) buildFiles(target string) []string {
	lists := [][]string{
		p.GoFiles, p.CgoFiles, p.CFiles, p.CXXFiles, p.MFiles, p.HFiles, p.FFiles, p.SFiles, p.SwigFiles,
		p.SwigCXXFiles, p.SysoFiles, p.EmbedFiles,
	}
	// Every package names its test files, but only those of target are
	// built.
	if p.ImportPath == target {
		lists = append(lists, p.TestGoFiles, p.XTestGoFiles, p.TestEmbedFiles, p.XTestEmbedFiles)
	}
	var files []string
	for _, f := range slices.Concat(lists...) {
		// The test main package the go command writes is in its cache, by
		// absolute path, and no file of the module.
		if !filepath.IsAbs(f) {
			files = append(files, filepath.Join(p.Dir, f))
		}
	}
	return files
}

// goroots holds the GOROOT the go command reports in each directory.
var goroots = struct {
	sync.Mutex
	dir map[string]string
}{dir: map[string]string{}}

// goRoot returns the GOROOT of the Go that the go command runs in dir,
// which is a newer toolchain than the one on PATH when the go line of
// dir's module made the go command switch. It asks the go command once
// per directory.
func goRoot(ctx context.Context, dir string) (string, error) {
	goroots.Lock()
	root, ok := goroots.dir[dir]
	goroots.Unlock()
	if ok {
		return root, nil
	}
	// Every run in dir shares the answer, so the context of the run that
	// asks first, which may give it only a short wait, does not stop it.
	lookup, cancel := context.WithTimeout(context.WithoutCancel(ctx), goRootTimeout)
	defer cancel()
	out, err := goCommand(lookup, dir, "env", "GOROOT").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOROOT: %w", err)
	}
	root = strings.TrimSpace(string(out))
	goroots.Lock()
	goroots.dir[dir] = root
	goroots.Unlock()
	return root, nil
}

// goRootTimeout bounds go env GOROOT, which reads the environment and
// answers at once once the toolchain the module needs is in place.
const goRootTimeout = 2 * time.Minute

// buildEnv are the go command's settings that change what a build of dir
// produces: the Go version, the target platform and its instruction set
// levels, experiments, flags, cgo, and the workspace, whose go.work can
// replace any dependency.
var buildEnv = []string{
	"GOVERSION", "GOOS", "GOARCH", "GOAMD64", "GOARM", "GOARM64", "GO386", "GOMIPS", "GOMIPS64", "GOPPC64", "GORISCV64", "GOWASM",
	"GOEXPERIMENT", "GOFLAGS", "CGO_ENABLED", "CC", "CXX", "CGO_CFLAGS", "CGO_CPPFLAGS", "CGO_CXXFLAGS", "CGO_FFLAGS", "CGO_LDFLAGS", "GOWORK",
}

// StoredFlags returns the GOFLAGS the go command runs under: with none in
// the environment, those that go env -w stored.
func StoredFlags(ctx context.Context) (string, error) {
	out, err := goCommand(ctx, "", "env", "GOFLAGS").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOFLAGS: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// BuildCache returns the directory of the go command's build cache.
func BuildCache(ctx context.Context) (string, error) {
	out, err := goCommand(ctx, "", "env", "GOCACHE").Output()
	if err != nil {
		return "", fmt.Errorf("go env GOCACHE: %w", err)
	}
	return strings.TrimSpace(string(out)), nil
}

// Env returns the settings of buildEnv for dir, one per line, followed by
// the content of the workspace's go.work and go.work.sum when there is one.
func Env(ctx context.Context, dir string) (string, error) {
	out, err := goCommand(ctx, dir, append([]string{"env"}, buildEnv...)...).Output()
	if err != nil {
		return "", fmt.Errorf("go env: %w", err)
	}
	lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
	env := string(out)
	if work := lines[len(lines)-1]; filepath.IsAbs(work) {
		// The workspace is named from dir, as its modules are below, so
		// that another checkout of the same files has the same settings.
		env = strings.TrimSuffix(env, work+"\n") + filepath.ToSlash(relative(dir, work)) + "\n"
		for _, path := range []string{work, work + ".sum"} {
			b, err := os.ReadFile(path) // #nosec G304 -- the workspace file the go command names.
			if err != nil && !os.IsNotExist(err) {
				return "", fmt.Errorf("read workspace: %w", err)
			}
			env += fmt.Sprintf("%s %x\n", filepath.Base(path), sha256.Sum256(b))
		}
		mods, err := workspaceModules(ctx, dir)
		if err != nil {
			return "", err
		}
		env += mods
	}
	return env, nil
}

// relative returns path as seen from dir, the links of both directories
// followed, or path itself when there is no such spelling, as between two
// drives. The file at path need not exist.
func relative(dir, path string) string {
	if followed, err := filepath.EvalSymlinks(dir); err == nil {
		dir = followed
	}
	if followed, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		path = filepath.Join(followed, filepath.Base(path))
	}
	if rel, err := filepath.Rel(dir, path); err == nil {
		return rel
	}
	return path
}

// workspaceModules returns a line for the go.mod and the go.sum of each
// module of the workspace dir is in. The versions a workspace builds with
// come from all of them, so a requirement raised in one changes what the
// tests of another link.
func workspaceModules(ctx context.Context, dir string) (string, error) {
	out, err := goCommand(ctx, dir, "list", "-m", "-f", "{{.GoMod}}").Output()
	if err != nil {
		return "", fmt.Errorf("go list -m: %w", err)
	}
	var lines strings.Builder
	for mod := range strings.FieldsFuncSeq(string(out), func(r rune) bool { return r == '\n' || r == '\r' }) {
		for _, path := range []string{mod, strings.TrimSuffix(mod, ".mod") + ".sum"} {
			b, err := os.ReadFile(path) // #nosec G304 -- a module file the go command names.
			if err != nil && !os.IsNotExist(err) {
				return "", fmt.Errorf("read workspace: %w", err)
			}
			fmt.Fprintf(&lines, "%s %x\n", filepath.ToSlash(relative(dir, path)), sha256.Sum256(b))
		}
	}
	return lines.String(), nil
}
