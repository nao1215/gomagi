package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/nao1215/gomagi/internal/load"
)

// TestRunReusesAResultUntilSomethingItDependsOnChanges runs a copy of a
// fixture with the cache on, then changes one input at a time.
func TestRunReusesAResultUntilSomethingItDependsOnChanges(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "ops"))); err != nil {
		t.Fatal(err)
	}
	cache := t.TempDir()
	var log []string
	run := func(opts Options) ([]Package, bool) {
		t.Helper()
		var progress notes
		opts.Dir, opts.Patterns, opts.Workers, opts.MemoryLimit = dir, []string{"."}, 2, 1<<30
		opts.CacheDir, opts.Observer = cache, &progress
		pkgs, err := Run(context.Background(), opts)
		if err != nil {
			t.Fatal(err)
		}
		log = append(log, progress.String())
		return pkgs, strings.Contains(progress.String(), "from the cache")
	}

	first, hit := run(Options{})
	if hit {
		t.Fatal("the first run read the empty cache")
	}
	stored, err := filepath.Glob(filepath.Join(cache, "*.json"))
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored %v, %v; want one result; progress:\n%s", stored, err, strings.Join(log, "\n"))
	}
	if strings.Contains(log[0], "could not store") {
		t.Errorf("the result was stored, but the progress says otherwise:\n%s", log[0])
	}
	// The key names the gomagi executable that made the result.
	pkgs, err := load.Packages(context.Background(), dir, []string{"."}, "", load.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	r := newRunner(Options{MemoryLimit: 1 << 30}, "", 1)
	if r.self, err = selfHash(); err != nil {
		t.Fatal(err)
	}
	key, err := r.cacheKey(context.Background(), &pkgs[0], pkgs[0].Sites)
	if err != nil {
		t.Fatal(err)
	}
	if got := filepath.Base(stored[0]); got != key+".json" {
		t.Errorf("stored %s, want %s.json", got, key)
	}
	second, hit := run(Options{})
	if !hit {
		t.Fatal("the second run did not read the cache")
	}
	if !reflect.DeepEqual(first, second) {
		t.Errorf("the cached result differs:\n%+v\n%+v", first, second)
	}

	if _, hit := run(Options{Matrix: true}); hit {
		t.Error("a run with another flag read the cache")
	}
	test := filepath.Join(dir, "ops_test.go")
	b, err := os.ReadFile(test) // #nosec G304 -- a file this test copied
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(test, append(b, "\n// changed\n"...), 0o600); err != nil { // #nosec G703 -- a file this test copied

		t.Fatal(err)
	}
	if _, hit := run(Options{}); hit {
		t.Error("a run after a test changed read the cache")
	}
	link := filepath.Join(dir, "testdata", "input")
	if err := os.MkdirAll(filepath.Dir(link), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("a", link); err != nil {
		t.Skipf("cannot make a symbolic link here: %v", err)
	}
	run(Options{})
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("b", link); err != nil {
		t.Fatal(err)
	}
	if _, hit := run(Options{}); hit {
		t.Error("a run after a link changed where it points read the cache")
	}
}

func TestLoadCachedIgnoresWhatIsNotAResult(t *testing.T) {
	t.Parallel()
	r := newRunner(Options{CacheDir: t.TempDir()}, "", 1)
	if _, ok := r.loadCached("missing", ""); ok {
		t.Error("a missing entry was found")
	}
	if err := os.WriteFile(filepath.Join(r.opts.CacheDir, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.loadCached("broken", ""); ok {
		t.Error("a broken entry was read")
	}
	mod := filepath.Join(string(filepath.Separator)+"m", "mod")
	want := Package{ImportPath: "example.com/p", Dir: filepath.Join(mod, "p"), Mutants: []Mutant{{Status: Killed, File: filepath.Join(mod, "p", "p.go")}}}
	if _, err := r.storeCached("stored", mod, want, testInputs{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.loadCached("stored", mod); !ok || !reflect.DeepEqual(got.Result, want) {
		t.Errorf("loadCached = %+v, %t; want %+v", got.Result, ok, want)
	}
}

func TestRelTo(t *testing.T) {
	t.Parallel()
	root := filepath.Join("a", "b")
	if got := relTo(root, filepath.Join("a", "b", "c", "d.go")); got != "c/d.go" {
		t.Errorf("relTo = %q, want c/d.go", got)
	}
}

func TestStoreCachedReportsAnUnusableDirectory(t *testing.T) {
	t.Parallel()
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r := newRunner(Options{CacheDir: filepath.Join(file, "cache")}, "", 1)
	if _, err := r.storeCached("k", "", Package{}, testInputs{}, nil, nil); err == nil {
		t.Error("storeCached under a file returned no error")
	}
}

func TestFromCacheRunsWithoutTheCacheWhenTheKeyFails(t *testing.T) {
	t.Parallel()
	var progress notes
	r := newRunner(Options{CacheDir: t.TempDir(), Observer: &progress}, "", 1)
	u := &unit{pkg: &load.Package{ImportPath: "example.com/p", ModuleDir: filepath.Join(t.TempDir(), "missing")}}
	if key, _, ok := r.fromCache(context.Background(), u); key != "" || ok {
		t.Errorf("fromCache = %q, %t; want no key", key, ok)
	}
	if !strings.Contains(progress.String(), "example.com/p: running without the cache") {
		t.Errorf("the progress does not say the cache is off:\n%s", progress.String())
	}
}

// TestRunPlacesACachedResultInTheCheckoutThatReadsIt: two checkouts of the
// same code share a cache key. The result used to keep the absolute paths
// of the checkout that stored it, so the other one reported files it does
// not have.
func TestRunPlacesACachedResultInTheCheckoutThatReadsIt(t *testing.T) {
	t.Parallel()
	cache := t.TempDir()
	run := func() (string, []Package) {
		t.Helper()
		dir := t.TempDir()
		if err := os.CopyFS(dir, os.DirFS(filepath.Join("..", "..", "testdata", "ops"))); err != nil {
			t.Fatal(err)
		}
		var progress notes
		pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress})
		if err != nil {
			t.Fatal(err)
		}
		return dir, pkgs
	}
	run()
	dir, pkgs := run()
	if len(pkgs) != 1 || len(pkgs[0].Mutants) == 0 {
		t.Fatalf("got %+v", pkgs)
	}
	if pkgs[0].Dir != dir {
		t.Errorf("Dir = %s, want %s", pkgs[0].Dir, dir)
	}
	for _, m := range pkgs[0].Mutants {
		if filepath.Dir(m.File) != dir {
			t.Errorf("mutant %d is in %s, outside %s", m.ID, m.File, dir)
		}
	}
}

// TestRunReusesAResultOnlyWhileWhatTheTestsReadIsUnchanged: the key of a
// result used to hold the code and go's settings only, so a test that reads
// an environment variable or a file at the module root got the result of a
// run that saw other values. It sets an environment variable, so it does
// not run in parallel.
func TestRunReusesAResultOnlyWhileWhatTheTestsReadIsUnchanged(t *testing.T) {
	dir := copyFixture(t, "readsenv")
	cache := t.TempDir()
	// run mutates the package pkg of the fixture and reports whether its
	// result came from the cache.
	run := func(pkg string) bool {
		t.Helper()
		var progress notes
		_, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"./" + pkg}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress})
		if err != nil {
			t.Fatal(err)
		}
		return strings.Contains(progress.String(), "from the cache")
	}
	t.Setenv("READSENV_MODE", "a")
	t.Setenv("READSENV_ALLOW", "1")
	if run("sub") || run("gate") {
		t.Fatal("the first run read the empty cache")
	}
	if !run("sub") {
		t.Fatal("a second run with nothing changed did not read the cache")
	}
	t.Setenv("READSENV_MODE", "b")
	if run("sub") {
		t.Error("a run after the environment variable the test reads changed read the cache")
	}
	if !run("sub") {
		t.Fatal("a run with the new value stored did not read the cache")
	}
	// TMPDIR is gomagi's own per-run value; the tests read it through
	// os.TempDir, and it must not keep the cache from working.
	if err := os.WriteFile(filepath.Join(dir, "shared.txt"), []byte("changed\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if run("sub") {
		t.Error("a run after the module-root file the test reads changed read the cache")
	}
	// Only the negated mutant of gate reads READSENV_ALLOW; it lived with 1
	// and dies with 0.
	if !run("gate") {
		t.Fatal("a second run of gate did not read the cache")
	}
	t.Setenv("READSENV_ALLOW", "0")
	if run("gate") {
		t.Error("a run after a variable only a mutant reads changed read the cache")
	}
}

// TestRunCachesAPackageWhoseMutantCrashesATest: a test process that panics
// never writes its test log, but it failed by the mutant's own behavior,
// as a run stopped for its time does, so the whole package comes from the
// cache with the same outcomes.
func TestRunCachesAPackageWhoseMutantCrashesATest(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "panics")
	cache := t.TempDir()
	run := func() ([]Package, string) {
		t.Helper()
		var progress notes
		pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress})
		if err != nil {
			t.Fatal(err)
		}
		return pkgs, progress.String()
	}
	first, _ := run()
	second, progress := run()
	if !strings.Contains(progress, "example.com/panics: 3 mutants from the cache") || strings.Contains(progress, "run again") {
		t.Errorf("the second run did not reuse every mutant:\n%s", progress)
	}
	if !reflect.DeepEqual(statuses(first), statuses(second)) {
		t.Errorf("outcomes differ:\n%v\n%v", statuses(first), statuses(second))
	}
}

// TestRunCachesAPackageWhoseTestsWriteIntoItsDirectory: the test leaves a
// file in the package directory even without a mutant. gomagi takes it
// away again, so the next run finds the directory it hashed and reads the
// result back.
func TestRunCachesAPackageWhoseTestsWriteIntoItsDirectory(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "leftover")
	cache := t.TempDir()
	run := func() string {
		t.Helper()
		var progress notes
		if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress}); err != nil {
			t.Fatal(err)
		}
		return progress.String()
	}
	first := run()
	if _, err := os.Stat(filepath.Join(dir, "saved")); !os.IsNotExist(err) {
		t.Errorf("the file the tests saved is still in the package directory: %v\n%s", err, first)
	}
	if second := run(); !strings.Contains(second, "from the cache") {
		t.Errorf("the second run did not read the result back:\n%s", second)
	}
}

// TestRunCachesAPackageThatHoldsTheReport: a report written into the package
// directory, as --output report.html does from there, is not part of what
// the package's result depends on, so the next run reads the result back.
func TestRunCachesAPackageThatHoldsTheReport(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "leftover")
	cache := t.TempDir()
	report := filepath.Join(dir, "report.html")
	run := func(output string) string {
		t.Helper()
		var progress notes
		if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Output: output, Observer: &progress}); err != nil {
			t.Fatal(err)
		}
		return progress.String()
	}
	run(report)
	for _, text := range []string{"first", "second"} {
		if err := os.WriteFile(report, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := run(report); !strings.Contains(got, "from the cache") {
			t.Errorf("with the report %q in the directory the run did not read the result back:\n%s", text, got)
		}
	}
	// Any other file there still counts.
	if err := os.WriteFile(filepath.Join(dir, "other.html"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(report); strings.Contains(got, "from the cache") {
		t.Errorf("a new file beside the report did not change the key:\n%s", got)
	}
}

// TestRunCachesAPackageThatHoldsTheCache: with the cache inside the package
// directory, as XDG_CACHE_HOME set to a directory of the checkout puts it,
// the results stored there are not part of what the next one depends on.
func TestRunCachesAPackageThatHoldsTheCache(t *testing.T) {
	t.Parallel()
	dir := copyFixture(t, "leftover")
	cache := filepath.Join(dir, ".cache", "gomagi")
	run := func() string {
		t.Helper()
		var progress notes
		if _, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 2, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress}); err != nil {
			t.Fatal(err)
		}
		return progress.String()
	}
	run()
	for range 2 {
		if got := run(); !strings.Contains(got, "from the cache") {
			t.Errorf("with the cache in the directory the run did not read the result back:\n%s", got)
		}
	}
	// A file beside the cache still counts.
	if err := os.WriteFile(filepath.Join(dir, ".cache", "other"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := run(); strings.Contains(got, "from the cache") {
		t.Errorf("a new file beside the cache did not change the key:\n%s", got)
	}
}

// TestOwnDirsHoldTheBuildCache: XDG_CACHE_HOME puts the go command's build
// cache beside gomagi's, and every build writes to it.
func TestOwnDirsHoldTheBuildCache(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOCACHE", filepath.Join(root, "go-build"))
	if err := os.Mkdir(filepath.Join(root, "go-build"), 0o750); err != nil {
		t.Fatal(err)
	}
	got := ownDirs(context.Background(), filepath.Join(root, "gomagi"))
	if want := []string{filepath.Join(root, "gomagi"), filepath.Join(root, "go-build")}; !slices.Equal(got, want) {
		t.Errorf("ownDirs = %v, want %v", got, want)
	}
}

// statuses returns each mutant's place and outcome.
func statuses(pkgs []Package) map[string]Status {
	out := map[string]Status{}
	for _, p := range pkgs {
		for _, m := range p.Mutants {
			out[fmt.Sprintf("%s:%d:%d %s", filepath.Base(m.File), m.Line, m.Column, m.To)] = m.Status
		}
	}
	return out
}

// TestLoadCachedRejectsAnEntryThatDoesNotDecode: a field of the wrong type
// fails the decoding even when the inputs it names are unchanged.
func TestLoadCachedRejectsAnEntryThatDoesNotDecode(t *testing.T) {
	t.Parallel()
	r := newRunner(Options{CacheDir: t.TempDir()}, "", 1)
	mod := t.TempDir()
	b := fmt.Appendf(nil, `{"InputsHash":%q,"Result":{"Tests":"many"}}`, testInputs{}.hash(mod))
	if err := os.WriteFile(filepath.Join(r.opts.CacheDir, "typed.json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.loadCached("typed", mod); ok {
		t.Error("an entry that does not decode was read")
	}
}

func TestSelfHashIsTheDigestOfTheExecutable(t *testing.T) {
	t.Parallel()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(exe) // #nosec G304 -- the test binary itself
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	if got, err := selfHash(); err != nil || got != hex.EncodeToString(sum[:]) {
		t.Errorf("selfHash = %q, %v; want %x", got, err, sum)
	}
}

func TestCacheKeyInCheckoutWithSpaces(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"checkout", "my checkout"} {
		dir := filepath.Join(t.TempDir(), name)
		write(t, filepath.Join(dir, "go.mod"), "module example.com/p\n\ngo 1.26\n")
		write(t, filepath.Join(dir, "p.go"), "package p\n")
		p := &load.Package{ModuleDir: dir, ImportPath: "example.com/p"}
		r := newRunner(Options{}, "", 1)
		key, err := r.cacheKey(t.Context(), p, nil)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		write(t, filepath.Join(dir, "p_test.go"), "package p\n")
		next, err := r.cacheKey(t.Context(), p, nil)
		if err != nil || next == key {
			t.Errorf("%s: adding a test file did not produce a new key: %v", name, err)
		}
	}
}

func TestCachedHintsFollowMutantsToAnotherCheckout(t *testing.T) {
	t.Parallel()
	first, second := t.TempDir(), t.TempDir()
	r := newRunner(Options{CacheDir: t.TempDir()}, "", 1)
	m := Mutant{ID: 1, File: filepath.Join(first, "p.go"), Status: TimedOut}
	p := Package{Dir: first, Mutants: []Mutant{m}, Hints: []Hint{{Kind: HintBlocking, Mutants: []Mutant{m}}}}
	if _, err := r.storeCached("key", first, p, testInputs{}, nil, nil); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{first, second} {
		e, ok := r.loadCached("key", dir)
		if !ok {
			t.Fatal("expected a cache hit")
		}
		want := filepath.Join(dir, "p.go")
		if e.Result.Mutants[0].File != want || e.Result.Hints[0].Mutants[0].File != want {
			t.Errorf("in %s: mutant file %q, hint file %q", dir, e.Result.Mutants[0].File, e.Result.Hints[0].Mutants[0].File)
		}
	}
	if p.Mutants[0].File != m.File || p.Hints[0].Mutants[0].File != m.File {
		t.Error("storing the result modified the caller's paths")
	}
}

func TestPackageCacheTracksEmbeddedFileInAnotherPackageDirectory(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/p\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "p.go"), "package p\nimport _ \"embed\"\n//go:embed assets/value.txt\nvar value string\nfunc Add(a,b int) int { return a+b }\n")
	write(t, filepath.Join(dir, "p_test.go"), "package p\nimport \"testing\"\nfunc TestAdd(t *testing.T) { b := len(value); if Add(3,b)!=3+b { t.Fatal() } }\n")
	write(t, filepath.Join(dir, "assets", "assets.go"), "package assets\n")
	cache := t.TempDir()
	for _, tc := range []struct {
		content string
		want    Status
		hit     bool
	}{{"x", Killed, false}, {"x", Killed, true}, {"", Lived, false}} {
		write(t, filepath.Join(dir, "assets", "value.txt"), tc.content)
		var progress notes
		pkgs, err := Run(t.Context(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, CacheDir: cache, Observer: &progress})
		if err != nil {
			t.Fatal(err)
		}
		if len(pkgs) != 1 || len(pkgs[0].Mutants) != 1 || pkgs[0].Mutants[0].Status != tc.want || strings.Contains(progress.String(), "from the cache") != tc.hit {
			t.Fatalf("embedded %q: want %s (cache hit %t), got %+v\n%s", tc.content, tc.want, tc.hit, pkgs, progress.String())
		}
	}
}

// TestRunReadsTheVariablesOfEveryServedRun: a process that serves many
// runs gets a log of what each read. The testing package writes out only
// the log of the first, so the variable a later run read was not among the
// inputs and a change of it left the result of the cache in place.
func TestRunReadsTheVariablesOfEveryServedRun(t *testing.T) {
	dir, cache := t.TempDir(), t.TempDir()
	write(t, filepath.Join(dir, "go.mod"), "module example.com/p\n\ngo 1.26\n")
	write(t, filepath.Join(dir, "p.go"), "package p\n\nfunc A(n int) int { return n + 1 }\n\nfunc B(n int) int { return n + 2 }\n")
	write(t, filepath.Join(dir, "p_test.go"), "package p\n\nimport (\n\t\"os\"\n\t\"testing\"\n\t\"time\"\n)\n\nfunc init() { time.Sleep(50 * time.Millisecond) }\n\nfunc TestA(t *testing.T) {\n\tif A(0) != 1 {\n\t\tt.Fail()\n\t}\n}\n\nfunc TestB(t *testing.T) {\n\tif B(0) != 2 && os.Getenv(\"GOMAGI_TEST_STRICT\") == \"1\" {\n\t\tt.Fail()\n\t}\n}\n")
	lived := func(strict string) int {
		t.Setenv("GOMAGI_TEST_STRICT", strict)
		var progress notes
		pkgs, err := Run(context.Background(), Options{Dir: dir, Patterns: []string{"."}, Workers: 1, MemoryLimit: 1 << 30, CacheDir: cache, Observer: &progress})
		if err != nil {
			t.Fatalf("%v\n%s", err, progress.String())
		}
		n := 0
		for _, m := range pkgs[0].Mutants {
			if m.Status == Lived {
				n++
			}
		}
		return n
	}
	if n := lived("1"); n != 0 {
		t.Fatalf("%d mutants lived with the variable set, want 0", n)
	}
	if n := lived("0"); n != 1 {
		t.Errorf("%d mutants lived after the variable changed, want 1", n)
	}
}
