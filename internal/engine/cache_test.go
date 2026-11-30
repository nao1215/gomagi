package engine

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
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
}

func TestLoadCachedIgnoresWhatIsNotAResult(t *testing.T) {
	t.Parallel()
	r := &runner{opts: Options{CacheDir: t.TempDir()}}
	if _, ok := r.loadCached("missing"); ok {
		t.Error("a missing entry was found")
	}
	if err := os.WriteFile(filepath.Join(r.opts.CacheDir, "broken.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.loadCached("broken"); ok {
		t.Error("a broken entry was read")
	}
	want := Package{ImportPath: "example.com/p", Mutants: []Mutant{{Status: Killed}}}
	if err := r.storeCached("stored", want); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.loadCached("stored"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("loadCached = %+v, %t; want %+v", got, ok, want)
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
	r := &runner{opts: Options{CacheDir: filepath.Join(file, "cache")}}
	if err := r.storeCached("k", Package{}); err == nil {
		t.Error("storeCached under a file returned no error")
	}
}

func TestFromCacheRunsWithoutTheCacheWhenTheKeyFails(t *testing.T) {
	t.Parallel()
	var progress notes
	r := &runner{opts: Options{CacheDir: t.TempDir(), Observer: &progress}}
	p := &load.Package{ImportPath: "example.com/p", ModuleDir: filepath.Join(t.TempDir(), "missing")}
	if key, _, ok := r.fromCache(context.Background(), p, nil); key != "" || ok {
		t.Errorf("fromCache = %q, %t; want no key", key, ok)
	}
	if !strings.Contains(progress.String(), "example.com/p: running without the cache") {
		t.Errorf("the progress does not say the cache is off:\n%s", progress.String())
	}
}
