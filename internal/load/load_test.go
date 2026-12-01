package load

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/nao1215/gomagi/internal/mutant"
)

func TestPackages(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) != 1 {
		t.Fatalf("got %d packages, want 1", len(pkgs))
	}
	p := pkgs[0]
	if p.ImportPath != "example.com/calc" || p.ModulePath != "example.com/calc" || p.Name != "calc" {
		t.Errorf("package = %q in module %q named %q", p.ImportPath, p.ModulePath, p.Name)
	}
	if p.Dir != dir || p.ModuleDir != dir {
		t.Errorf("dir = %q, module dir = %q, want %q", p.Dir, p.ModuleDir, dir)
	}
	if _, ok := p.Sources[filepath.Join(dir, "calc.go")]; !ok || len(p.Sources) != 1 {
		t.Errorf("sources = %d files, want calc.go only", len(p.Sources))
	}
	if n := mutant.Count(p.Sites); n != 27 {
		t.Errorf("mutants = %d, want 27", n)
	}
}

func TestPackagesKeepsTheSitesIncludeAccepts(t *testing.T) {
	t.Parallel()
	dir, err := filepath.Abs(filepath.Join("..", "..", "testdata", "calc"))
	if err != nil {
		t.Fatal(err)
	}
	pkgs, err := Packages(context.Background(), dir, []string{"."}, "", func(_ string, line int) bool { return line == 13 })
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
	if _, err := Packages(context.Background(), empty, []string{"./..."}, "", nil); !errors.Is(err, errNoPackages) {
		t.Errorf("a module without Go files: err = %v, want errNoPackages", err)
	}
	if _, err := Packages(context.Background(), dir, []string{"./missing"}, "", nil); err == nil {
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
	if _, err := Packages(ctx, dir, []string{"."}, "", nil); !errors.Is(err, context.Canceled) {
		t.Errorf("Packages after cancel = %v, want context.Canceled", err)
	}
}
