// Package workdir makes the private module copies that tests run in, so that
// tests which write next to their sources cannot disturb each other when
// several mutants of one package run at the same time.
package workdir

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

// Copy copies the module tree at src into dst, which must not exist. Version
// control directories are skipped; symbolic links are recreated as links.
func Copy(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return fmt.Errorf("relative path of %s: %w", path, err)
		}
		target := filepath.Join(dst, rel)
		switch {
		case d.IsDir():
			if skipDir(d.Name()) && path != src {
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o750)
		case d.Type()&fs.ModeSymlink != 0:
			link, err := os.Readlink(path)
			if err != nil {
				return fmt.Errorf("read link %s: %w", path, err)
			}
			return os.Symlink(link, target) //nolint:gosec // target is inside gomagi's private copy, which nothing else writes.
		case d.Type().IsRegular():
			return copyFile(path, target, d)
		}
		return nil
	})
}

func skipDir(name string) bool {
	return name == ".git" || name == ".hg" || name == ".svn"
}

func copyFile(src, dst string, d fs.DirEntry) error {
	info, err := d.Info()
	if err != nil {
		return fmt.Errorf("stat %s: %w", src, err)
	}
	in, err := os.Open(src) //nolint:gosec // src is a file of the module being tested.
	if err != nil {
		return fmt.Errorf("open %s: %w", src, err)
	}
	defer in.Close()                                                                     //nolint:errcheck // read-only file; a close error cannot lose data.
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm()) //nolint:gosec // dst is inside the private copy.
	if err != nil {
		return fmt.Errorf("create %s: %w", dst, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(fmt.Errorf("copy %s: %w", src, err), out.Close())
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close %s: %w", dst, err)
	}
	return nil
}
