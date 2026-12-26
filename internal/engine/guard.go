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
	"sync"
	"time"

	"github.com/nao1215/gomagi/internal/gotool"
)

// Test binaries run in the package directory, so a mutant can write there:
// a man page generated into "" instead of a temporary directory, a rapid
// failure file, a fixture rewritten in place. A guard remembers the files of
// a package directory before its mutants run and puts them back afterwards.
// It covers the package directory and its non-package subdirectories, such
// as testdata, not other packages, nested modules or .git.
//
// A new Go file is moved out of the module rather than removed, as it may be
// the user's own. One in the package directory itself would break every
// later build of the package, so evict moves it before each build.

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
	// foreign records the directory boundaries before the tests can change them.
	foreign map[string]bool
	// moveTo is where new Go files go, at their path within root.
	moveTo string
	// mu guards moved, which evict and undo append to.
	mu    sync.Mutex
	moved []string
}

// undone lists, by slash-separated path within the package directory, what
// undo removed, what it restored and what changed but was left as it is: a
// Go source file, which the user may be editing, or a file too large to copy.
// Moved lists the new Go files it moved to the guard's moveTo.
type undone struct {
	Removed  []string
	Restored []string
	Kept     []string
	Moved    []string
	// modes lists the directories whose recorded permissions keep their
	// owner from writing in them, which get those last.
	modes []string
}

// snapshot records the files under root and copies the small ones into
// backup, a directory of gomagi's own. New Go files will go to moveTo. The
// directories of own are caches, which another package writes to while the
// tests of this one run, and are left as they are.
func snapshot(root, backup, moveTo string, own []string) (*guard, error) {
	g := &guard{root: root, entries: map[string]entry{}, foreign: map[string]bool{}, moveTo: moveTo}
	var total int64
	foreign := foreignTo(own)
	skip := func(path, rel string) bool {
		if foreign(path, rel) {
			g.foreign[rel] = true
			return true
		}
		return false
	}
	err := walkPackage(g.root, skip, func(rel string, d fs.DirEntry) error {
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

// chmodBits are the bits of a mode that os.Chmod sets: the permissions and
// the setuid, setgid and sticky bits, which a shared directory carries.
const chmodBits = fs.ModePerm | fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky

// ownerAll lets the owner of a directory list it, enter it and write in it.
const ownerAll fs.FileMode = 0o700

// sameAgain restores rel, which is still a directory or still none as e
// records it, when it changed: the contents of a file, and the permissions
// of a directory, which a test that checks a directory it cannot read
// changes.
func (g *guard) sameAgain(rel string, e entry, d fs.DirEntry, u *undone) error {
	info, err := d.Info()
	if err != nil {
		return nil //nolint:nilerr // gone since the walk listed it; there is nothing to compare.
	}
	switch {
	case e.dir && g.foreign[rel]:
		// The directory of another package or module, whose own run puts
		// it back: its tests may be running now.
	case e.dir && info.Mode()&chmodBits != e.mode&chmodBits:
		// The owner can write in it until what is in it is put back and
		// what appeared in it is removed.
		u.Restored = append(u.Restored, rel)
		if e.mode&ownerAll != ownerAll {
			u.modes = append(u.modes, rel)
		}
		return os.Chmod(filepath.Join(g.root, filepath.FromSlash(rel)), e.mode&chmodBits|ownerAll)
	case !e.dir && g.changed(rel, e, info):
		return g.put(rel, e, u)
	}
	return nil
}

// undo removes what appeared under root since the snapshot and restores
// what changed or disappeared, except Go source files.
func (g *guard) undo() (undone, error) {
	var u undone
	var errs []error
	seen := map[string]bool{}
	var added []string
	skip := func(_, rel string) bool { return g.foreign[rel] }
	err := walkPackage(g.root, skip, func(rel string, d fs.DirEntry) error {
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
		if d.IsDir() && !e.dir {
			errs = append(errs, g.restoreOverDir(rel, e, &u))
			return filepath.SkipDir
		}
		errs = append(errs, g.sameAgain(rel, e, d, &u))
		return nil
	})
	errs = append(errs, err)
	for _, rel := range added {
		errs = append(errs, g.removeNew(rel, &u))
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
	// A directory goes before the one that holds it, which may not let
	// its owner enter once it has its permissions back.
	slices.Sort(u.modes)
	for _, rel := range slices.Backward(u.modes) {
		errs = append(errs, os.Chmod(filepath.Join(g.root, filepath.FromSlash(rel)), g.entries[rel].mode&chmodBits))
	}
	slices.Sort(u.Removed)
	slices.Sort(u.Restored)
	slices.Sort(u.Kept)
	u.Moved = slices.Compact(slices.Sorted(slices.Values(g.moved)))
	if err := errors.Join(errs...); err != nil {
		return u, fmt.Errorf("undo what the mutants wrote in %s: %w", g.root, err)
	}
	return u, nil
}

// restoreOverDir moves any Go files out before restoring an original file
// over a directory. A changed path without a restorable copy stays as it is.
func (g *guard) restoreOverDir(rel string, e entry, u *undone) error {
	if e.restorable(rel) {
		if err := g.moveSources(rel); err != nil {
			return err
		}
	}
	return g.put(rel, e, u)
}

// removeNew clears a new path once its Go sources are safely moved.
func (g *guard) removeNew(rel string, u *undone) error {
	if gotool.IsSource(rel) {
		return g.move(rel)
	}
	if err := g.moveSources(rel); err != nil {
		return err
	}
	if err := gotool.RemoveAll(filepath.Join(g.root, filepath.FromSlash(rel))); err != nil {
		return err
	}
	u.Removed = append(u.Removed, rel)
	return nil
}

// evict moves the Go files that appeared in the package directory itself
// since the snapshot, which a build of the package would compile.
func (g *guard) evict() error {
	files, err := os.ReadDir(g.root)
	if err != nil {
		return fmt.Errorf("list %s: %w", g.root, err)
	}
	var errs []error
	for _, f := range files {
		if _, known := g.entries[f.Name()]; !known && !f.IsDir() && gotool.IsSource(f.Name()) {
			errs = append(errs, g.move(f.Name()))
		}
	}
	return errors.Join(errs...)
}

// moveSources moves the Go files under rel, a new directory, before it is
// removed.
func (g *guard) moveSources(rel string) error {
	var sources []string
	err := filepath.WalkDir(filepath.Join(g.root, filepath.FromSlash(rel)), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		// A link to a Go file is a source too; it moves as a link, and
		// WalkDir does not follow a link to a directory.
		if (d.Type().IsRegular() || d.Type()&fs.ModeSymlink != 0) && gotool.IsSource(path) {
			r, err := filepath.Rel(g.root, path)
			if err != nil {
				return err
			}
			sources = append(sources, filepath.ToSlash(r))
		}
		return nil
	})
	errs := []error{err}
	for _, src := range sources {
		errs = append(errs, g.move(src))
	}
	return errors.Join(errs...)
}

// move moves rel to the same path under moveTo, copying it when a rename
// cannot cross to there, and records it. When a file of that name was moved
// before, the new one gets a numbered suffix.
func (g *guard) move(rel string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	src := filepath.Join(g.root, filepath.FromSlash(rel))
	if _, err := os.Lstat(src); errors.Is(err, fs.ErrNotExist) {
		// Another build moved it first.
		return nil
	}
	dst := filepath.Join(g.moveTo, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(dst), 0o750); err != nil {
		return fmt.Errorf("move %s: %w", rel, err)
	}
	// A file of the same name moved earlier stays: it may be the user's.
	for n := 1; ; n++ {
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		}
		dst = filepath.Join(g.moveTo, filepath.FromSlash(rel)) + "." + strconv.Itoa(n)
	}
	if err := os.Rename(src, dst); err != nil {
		if err := copyFile(src, dst, 0o600); err != nil {
			return fmt.Errorf("move %s: %w", rel, err)
		}
		if err := os.Remove(src); err != nil {
			return fmt.Errorf("move %s: %w", rel, err)
		}
	}
	g.moved = append(g.moved, rel)
	return nil
}

func (e entry) restorable(rel string) bool {
	return (e.saved != "" || e.link != "") && !gotool.IsSource(rel)
}

// put writes the saved copy of rel back, or the link it was, or records it
// as kept.
func (g *guard) put(rel string, e entry, u *undone) error {
	if !e.restorable(rel) {
		u.Kept = append(u.Kept, rel)
		return nil
	}
	path := filepath.Join(g.root, filepath.FromSlash(rel))
	if dir := filepath.ToSlash(filepath.Dir(filepath.FromSlash(rel))); dir != "." {
		if err := g.dirAgain(dir); err != nil {
			return err
		}
	}
	// Without its copy the file there now is the only one left.
	if e.link == "" {
		if _, err := os.Stat(e.saved); err != nil {
			return fmt.Errorf("restore %s: the copy is gone, so the file stays as it is: %w", rel, err)
		}
	}
	// Whatever is there now goes first: writing to it would follow a
	// symbolic link a mutant left out of the package.
	if err := gotool.RemoveAll(path); err != nil {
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
func walkPackage(root string, skip func(path, rel string) bool, fn func(rel string, d fs.DirEntry) error) error {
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
		if skip(path, rel) {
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
