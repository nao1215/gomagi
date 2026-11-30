package engine

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Test binaries run in the package directory, so a mutant can write there:
// a man page generated into "" instead of a temporary directory, a rapid
// failure file, a fixture rewritten in place. A guard remembers the files of
// a package directory before its mutants run and puts them back afterwards.
// It covers the package directory and its non-package subdirectories, such
// as testdata, not other packages, nested modules or .git.

// Copies are kept for files up to backupFileLimit bytes, up to
// backupTotalLimit bytes per package; a larger file that changes can only be
// reported.
const (
	backupFileLimit  = 1 << 20
	backupTotalLimit = 64 << 20
)

type entry struct {
	dir  bool
	size int64
	mod  time.Time
	mode fs.FileMode
	// saved is the path of the copy, or empty when none was kept.
	saved string
}

type guard struct {
	root    string
	backup  string
	entries map[string]entry
}

// undone lists, by slash-separated path within the package directory, what
// undo removed, what it restored and what changed but was left as it is: a
// Go source file, which the user may be editing, or a file too large to copy.
type undone struct {
	Removed  []string
	Restored []string
	Kept     []string
}

// snapshot records the files under root and copies the small ones into
// backup, a directory of gomagi's own.
func snapshot(root, backup string) (*guard, error) {
	g := &guard{root: root, backup: backup, entries: map[string]entry{}}
	var total int64
	err := g.walk(func(rel string, d fs.DirEntry) error {
		info, err := d.Info()
		if err != nil {
			return err
		}
		e := entry{dir: d.IsDir(), size: info.Size(), mod: info.ModTime(), mode: info.Mode()}
		if info.Mode().IsRegular() && info.Size() <= backupFileLimit && total+info.Size() <= backupTotalLimit {
			e.saved = filepath.Join(backup, strconv.Itoa(len(g.entries)))
			if err := copyFile(filepath.Join(root, filepath.FromSlash(rel)), e.saved, 0o600); err != nil {
				return err
			}
			total += info.Size()
		}
		g.entries[rel] = e
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("record the files of %s: %w", root, err)
	}
	return g, nil
}

// undo removes what appeared under root since the snapshot and restores
// what changed or disappeared, except Go source files.
func (g *guard) undo() (undone, error) {
	var u undone
	var errs []error
	seen := map[string]bool{}
	var added []string
	err := g.walk(func(rel string, d fs.DirEntry) error {
		seen[rel] = true
		e, ok := g.entries[rel]
		if !ok {
			added = append(added, rel)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if info, err := d.Info(); err == nil && !e.dir && changed(e, info) {
			errs = append(errs, g.put(rel, e, &u))
		}
		return nil
	})
	errs = append(errs, err)
	for _, rel := range added {
		if isGo(rel) {
			u.Kept = append(u.Kept, rel)
			continue
		}
		errs = append(errs, os.RemoveAll(filepath.Join(g.root, filepath.FromSlash(rel))))
		u.Removed = append(u.Removed, rel)
	}
	for rel, e := range g.entries {
		if !seen[rel] && !e.dir {
			errs = append(errs, g.put(rel, e, &u))
		}
	}
	slices.Sort(u.Removed)
	slices.Sort(u.Restored)
	slices.Sort(u.Kept)
	if err := errors.Join(errs...); err != nil {
		return u, fmt.Errorf("undo what the mutants wrote in %s: %w", g.root, err)
	}
	return u, nil
}

// put writes the saved copy of rel back, or records it as kept.
func (g *guard) put(rel string, e entry, u *undone) error {
	if e.saved == "" || isGo(rel) {
		u.Kept = append(u.Kept, rel)
		return nil
	}
	path := filepath.Join(g.root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	if err := copyFile(e.saved, path, e.mode.Perm()); err != nil {
		return err
	}
	u.Restored = append(u.Restored, rel)
	return os.Chtimes(path, e.mod, e.mod)
}

// walk calls fn for every file and directory under the guarded root that
// belongs to the package, by slash-separated relative path.
func (g *guard) walk(fn func(rel string, d fs.DirEntry) error) error {
	return walkPackage(g.root, fn)
}

// walkPackage calls fn for every file and directory under root that belongs
// to the package in root, by slash-separated relative path: the package's
// files and its subdirectories that hold no other package, such as testdata.
func walkPackage(root string, fn func(rel string, d fs.DirEntry) error) error {
	return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() && foreign(path, rel) {
			return filepath.SkipDir
		}
		return fn(rel, d)
	})
}

// foreign reports whether the directory at path, rel within the package
// directory, belongs to something else: .git, a nested module, or another
// package, which is a directory with Go files outside testdata.
func foreign(path, rel string) bool {
	if filepath.Base(path) == ".git" {
		return true
	}
	if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
		return true
	}
	if slices.Contains(strings.Split(rel, "/"), "testdata") {
		return false
	}
	matches, err := filepath.Glob(filepath.Join(path, "*.go"))
	return err == nil && len(matches) > 0
}

func changed(e entry, info fs.FileInfo) bool {
	return info.Size() != e.size || !info.ModTime().Equal(e.mod) || info.Mode() != e.mode
}

func isGo(rel string) bool {
	return strings.HasSuffix(rel, ".go")
}

func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from) // #nosec G304 -- a file of the package gomagi runs, or gomagi's own copy of one.
	if err != nil {
		return err
	}
	defer in.Close()                                                      //nolint:errcheck // read only; the copy's own close is checked.
	out, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, perm) // #nosec G304 -- see above.
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(err, out.Close())
	}
	return out.Close()
}
