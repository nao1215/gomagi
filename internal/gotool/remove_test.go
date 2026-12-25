package gotool

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// TestRemoveAllRemovesWhatATestLeftWithoutPermissions: a test that takes
// the permissions of a directory away and is stopped by a mutant before it
// gives them back leaves what os.RemoveAll cannot remove.
func TestRemoveAllRemovesWhatATestLeftWithoutPermissions(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "work")
	locked := filepath.Join(root, "run", "locked")
	if err := os.MkdirAll(filepath.Join(locked, "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(locked, "inner", "file")
	if err := os.WriteFile(file, []byte("x"), 0o400); err != nil {
		t.Fatal(err)
	}
	// A link to a directory outside is removed, not followed.
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.MkdirAll(outside, 0o500); err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(outside, filepath.Join(root, "run", "link")); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{filepath.Join(locked, "inner"), locked} {
		if err := os.Chmod(dir, 0); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		// Whatever the outcome, t.TempDir must be able to remove the rest.
		for _, dir := range []string{locked, filepath.Join(locked, "inner")} {
			if err := os.Chmod(dir, 0o700); err != nil && !os.IsNotExist(err) { // #nosec G302 -- a directory of the test
				t.Error(err)
			}
		}
	})
	if err := RemoveAll(root); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if _, err := os.Lstat(root); !os.IsNotExist(err) {
		t.Errorf("the directory is still there: %v", err)
	}
	if info, err := os.Stat(outside); err != nil || info.Mode().Perm() != 0o500 && runtime.GOOS != "windows" {
		t.Errorf("the directory the link names changed: %v, %v", info, err)
	}
	if err := RemoveAll(root); err != nil {
		t.Errorf("RemoveAll of what is gone: %v", err)
	}
}

// TestRemoveAllRemovesAClosedDirectory covers the directory named itself.
func TestRemoveAllRemovesAClosedDirectory(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(t.TempDir(), "closed")
	if err := os.MkdirAll(filepath.Join(dir, "inner"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.Chmod(dir, 0o700); err != nil && !os.IsNotExist(err) { // #nosec G302 -- a directory of the test
			t.Error(err)
		}
	})
	if err := RemoveAll(dir); err != nil {
		t.Fatalf("RemoveAll: %v", err)
	}
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Errorf("the directory is still there: %v", err)
	}
}
