package workdir

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestCopy(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/m\n")
	write("pkg/testdata/in.txt", "fixture")
	write(".git/HEAD", "ref: refs/heads/main\n")
	if runtime.GOOS != "windows" {
		if err := os.Symlink("in.txt", filepath.Join(src, "pkg", "testdata", "link.txt")); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(t.TempDir(), "copy")
	if err := Copy(src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "pkg", "testdata", "in.txt")); err != nil || string(b) != "fixture" { //nolint:gosec // a file of the copy this test made.
		t.Errorf("copied file = %q, %v", b, err)
	}
	if _, err := os.Stat(filepath.Join(dst, ".git")); !os.IsNotExist(err) {
		t.Errorf("the .git directory was copied: %v", err)
	}
	if runtime.GOOS != "windows" {
		if link, err := os.Readlink(filepath.Join(dst, "pkg", "testdata", "link.txt")); err != nil || link != "in.txt" {
			t.Errorf("symlink = %q, %v; want it recreated as a link", link, err)
		}
	}
	if err := Copy(src, dst); err == nil {
		t.Error("copying onto an existing tree succeeded; want an error")
	}
}
