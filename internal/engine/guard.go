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

	"github.com/nao1215/gomagi/internal/gotool"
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
	// link is where a symbolic link pointed.
	link string
}

type guard struct {
	root    string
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
	g := &guard{root: root, entries: map[string]entry{}}
	var total int64
	err := walkPackage(g.root, func(rel string, d fs.DirEntry) error {
		info, err := d.Info()
		if err != nil {
			return err
		}
		e := entry{dir: d.IsDir(), size: info.Size(), mod: info.ModTime(), mode: info.Mode()}
		if info.Mode()&fs.ModeSymlink != 0 {
			if e.link, err = os.Readlink(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
				return err
			}
		}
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
	err := walkPackage(g.root, func(rel string, d fs.DirEntry) error {
		seen[rel] = true
		e, ok := g.entries[rel]
		if !ok {
			added = append(added, rel)
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if e.dir && !d.IsDir() {
			// A directory became a file or a symbolic link: replace it
			// with a directory, so its files are not restored through it.
			errs = append(errs, g.dirAgain(rel))
			return nil
		}
		if info, err := d.Info(); err == nil && !e.dir && g.changed(rel, e, info) {
			errs = append(errs, g.put(rel, e, &u))
		}
		return nil
	})
	errs = append(errs, err)
	for _, rel := range added {
		if gotool.IsSource(rel) {
			u.Kept = append(u.Kept, rel)
			continue
		}
		errs = append(errs, os.RemoveAll(filepath.Join(g.root, filepath.FromSlash(rel))))
		u.Removed = append(u.Removed, rel)
	}
	for rel, e := range g.entries {
		switch {
		case seen[rel]:
		case e.dir:
			errs = append(errs, g.dirAgain(rel))
			u.Restored = append(u.Restored, rel)
		default:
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

// put writes the saved copy of rel back, or the link it was, or records it
// as kept.
func (g *guard) put(rel string, e entry, u *undone) error {
	if (e.saved == "" && e.link == "") || gotool.IsSource(rel) {
		u.Kept = append(u.Kept, rel)
		return nil
	}
	path := filepath.Join(g.root, filepath.FromSlash(rel))
	if dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel))); dir != "." {
		if err := g.dirAgain(dir); err != nil {
			return err
		}
	}
	// Whatever is there now goes first: writing to it would follow a
	// symbolic link a mutant left out of the package.
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	u.Restored = append(u.Restored, rel)
	if e.link != "" {
		return os.Symlink(e.link, path)
	}
	if err := copyFile(e.saved, path, e.mode.Perm()); err != nil {
		return err
	}
	return os.Chtimes(path, e.mod, e.mod)
}

// dirAgain makes every directory on the path rel a real directory within
// the root, removing a file or symbolic link that stands in for one, so
// nothing restored below it leaves the package.
func (g *guard) dirAgain(rel string) error {
	path := g.root
	for part := range strings.SplitSeq(rel, "/") {
		path = filepath.Join(path, part)
		info, err := os.Lstat(path)
		switch {
		case err == nil && info.IsDir():
			continue
		case err == nil:
			if err := os.Remove(path); err != nil {
				return err
			}
		case !errors.Is(err, fs.ErrNotExist):
			return err
		}
		if err := os.Mkdir(path, 0o750); err != nil {
			return err
		}
	}
	return nil
}

// walkPackage calls fn for every file and directory under root that belongs
// to the package in root, by slash-separated relative path: the package's
// files and its subdirectories that hold no other package, such as testdata.
// fn sees a directory before the walk decides whether it holds another
// package, so it can skip one it does not know. A root that is a symbolic
// link is walked where it points.
func walkPackage(root string, fn func(rel string, d fs.DirEntry) error) error {
	dir, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	return filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == dir {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if err := fn(rel, d); err != nil || !d.IsDir() {
			return err
		}
		if gotool.ForeignDir(path, rel) {
			return filepath.SkipDir
		}
		return nil
	})
}

// changed reports whether the file at rel differs from e: a link that
// points elsewhere, or a file of another size, time or mode.
func (g *guard) changed(rel string, e entry, info fs.FileInfo) bool {
	if e.link != "" {
		target, err := os.Readlink(filepath.Join(g.root, filepath.FromSlash(rel)))
		return err != nil || target != e.link
	}
	return info.Size() != e.size || !info.ModTime().Equal(e.mod) || info.Mode() != e.mode
}

// copyFile copies from to the new file to, refusing a path that exists, a
// symbolic link included.
func copyFile(from, to string, perm fs.FileMode) error {
	in, err := os.Open(from) // #nosec G304 -- a file of the package gomagi runs, or gomagi's own copy of one.
	if err != nil {
		return err
	}
	defer in.Close()                                                     //nolint:errcheck // read only; the copy's own close is checked.
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, perm) // #nosec G304 -- see above; never through a link.
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		return errors.Join(err, out.Close())
	}
	return out.Close()
}
