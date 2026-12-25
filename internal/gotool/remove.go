package gotool

import (
	"errors"
	"io/fs"
	"os"
)

// RemoveAll removes path and what it holds, as os.RemoveAll does, and also
// what that cannot: a test that takes the permissions of a directory away
// and gives them back when it ends leaves the directory closed when a
// mutant stops it first. It changes nothing outside path, whatever links
// path holds.
func RemoveAll(path string) error {
	first := os.RemoveAll(path)
	if first == nil {
		return nil
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		return first
	}
	if err := os.Chmod(path, 0o700); err != nil { // #nosec G302 -- a directory needs the search bit to be emptied
		return first
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return first
	}
	// The walk opens each directory before it reads it and passes over
	// what it still cannot read; the removal after it reports what stays.
	walked := fs.WalkDir(root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		// A file needs no permission of its own to be removed.
		if d == nil || !d.IsDir() {
			return nil
		}
		if chmod := root.Chmod(p, 0o700); chmod != nil || err != nil {
			return fs.SkipDir
		}
		return nil
	})
	if err := errors.Join(walked, root.Close()); err != nil {
		return err
	}
	return os.RemoveAll(path)
}
