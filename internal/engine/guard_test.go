package engine

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) //nolint:gosec // a file this test wrote.
	if err != nil {
		return "<missing>"
	}
	return string(b)
}

func TestGuardUndoesWhatMutantsWrite(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "p.go"), "package p\n")
	write(t, filepath.Join(root, "testdata", "sample.csv"), "id\n1")
	write(t, filepath.Join(root, "testdata", "gone.txt"), "keep me")
	write(t, filepath.Join(root, "sub", "sub.go"), "package sub\n")
	write(t, filepath.Join(root, "nested", "go.mod"), "module nested\n")
	g, err := snapshot(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// What mutants of package p do while they run.
	time.Sleep(10 * time.Millisecond) // a coarse file system clock must see the change
	write(t, filepath.Join(root, "p.1"), "man page")
	write(t, filepath.Join(root, "testdata", "rapid", "TestX", "TestX-1.fail"), "seed")
	write(t, filepath.Join(root, "testdata", "sample.csv"), "id\n1\n")
	if err := os.Remove(filepath.Join(root, "testdata", "gone.txt")); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "p.go"), "package p // edited\n")
	write(t, filepath.Join(root, "sub", "out.txt"), "another package's directory")
	write(t, filepath.Join(root, "nested", "out.txt"), "another module")

	got, err := g.undo()
	if err != nil {
		t.Fatal(err)
	}
	checks := []struct {
		path string
		want string
	}{
		{"p.1", "<missing>"},
		{"testdata/rapid/TestX/TestX-1.fail", "<missing>"},
		{"testdata/sample.csv", "id\n1"},
		{"testdata/gone.txt", "keep me"},
		{"p.go", "package p // edited\n"},
		{"sub/out.txt", "another package's directory"},
		{"nested/out.txt", "another module"},
	}
	for _, c := range checks {
		if s := read(t, filepath.Join(root, filepath.FromSlash(c.path))); s != c.want {
			t.Errorf("%s = %q, want %q", c.path, s, c.want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "testdata", "rapid")); !os.IsNotExist(err) {
		t.Errorf("testdata/rapid is left: %v", err)
	}
	want := undone{
		Removed:  []string{"p.1", "testdata/rapid"},
		Restored: []string{"testdata/gone.txt", "testdata/sample.csv"},
		Kept:     []string{"p.go"},
	}
	if !slices.Equal(got.Removed, want.Removed) || !slices.Equal(got.Restored, want.Restored) || !slices.Equal(got.Kept, want.Kept) {
		t.Errorf("undo = %+v, want %+v", got, want)
	}
}

func TestGuardWithoutChangesDoesNothing(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, filepath.Join(root, "p.go"), "package p\n")
	g, err := snapshot(root, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	got, err := g.undo()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Removed)+len(got.Restored)+len(got.Kept) != 0 {
		t.Errorf("undo = %+v, want nothing", got)
	}
}
