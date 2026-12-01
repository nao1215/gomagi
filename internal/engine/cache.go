package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

// cacheKey hashes everything that can change the outcome of a package's
// mutants: gomagi itself, the options that change outcomes, the go command's
// settings, go.mod and go.sum, the mutants selected, and every file of the
// package and of the packages its tests build from the module or from a
// module replaced by a local directory, testdata included.
// A run with the same key would run the same tests against the same code.
func (r *runner) cacheKey(ctx context.Context, p *load.Package, sites []mutant.Site) (string, error) {
	h := sha256.New()
	keyLine(h, "gomagi %s\n", r.self)
	keyLine(h, "options tags=%q covering-only=%t matrix=%t verify=%d memory=%d\n",
		r.opts.Tags, r.opts.SkipSuite, r.opts.Matrix, r.opts.Verify, r.opts.MemoryLimit)
	env, err := gotool.Env(ctx, p.ModuleDir)
	if err != nil {
		return "", err
	}
	keyLine(h, "env\n%s", env)
	for _, name := range gotool.ModuleFiles {
		if err := hashFile(h, p.ModuleDir, name); err != nil && !os.IsNotExist(err) {
			return "", err
		}
	}
	for i := range sites {
		s := &sites[i]
		for _, m := range s.Mutants {
			keyLine(h, "mutant %d %s:%d:%d %s %s\n", m.ID, relTo(p.ModuleDir, s.File), s.Line, s.Column, m.Kind, m.To)
		}
	}
	dirs, err := gotool.LocalDeps(ctx, gotool.BuildOptions{ModuleDir: p.ModuleDir, ImportPath: p.ImportPath, Tags: r.opts.Tags})
	if err != nil {
		return "", err
	}
	for _, dir := range dirs {
		err := walkPackage(dir, func(rel string, d fs.DirEntry) error {
			if !d.Type().IsRegular() {
				return nil
			}
			return hashFile(h, p.ModuleDir, filepath.Join(relTo(p.ModuleDir, dir), rel))
		})
		if err != nil {
			return "", fmt.Errorf("hash the files of %s: %w", dir, err)
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// hashFile writes the name of the file rel under root and its content to h.
func hashFile(h hash.Hash, root, rel string) error {
	f, err := os.Open(filepath.Join(root, rel)) // #nosec G304 -- a file of the module gomagi runs on
	if err != nil {
		return err
	}
	defer f.Close() //nolint:errcheck // read only
	keyLine(h, "file %s\n", filepath.ToSlash(rel))
	_, err = io.Copy(h, f)
	return err
}

// keyLine formats one entry of a cache key into h; a hash never returns a
// write error.
func keyLine(h hash.Hash, format string, args ...any) {
	h.Write(fmt.Appendf(nil, format, args...))
}

func relTo(root, path string) string {
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return path
	}
	return filepath.ToSlash(rel)
}

// loadCached returns the stored result for key, if there is one.
func (r *runner) loadCached(key string) (Package, bool) {
	b, err := os.ReadFile(filepath.Join(r.opts.CacheDir, key+".json")) // #nosec G304 -- a file of gomagi's cache
	if err != nil {
		return Package{}, false
	}
	var p Package
	if err := json.Unmarshal(b, &p); err != nil {
		return Package{}, false
	}
	return p, true
}

// storeCached writes the result of a package under key; a rename makes it
// appear whole or not at all.
func (r *runner) storeCached(key string, p Package) error {
	if err := os.MkdirAll(r.opts.CacheDir, 0o750); err != nil {
		return err
	}
	b, err := json.Marshal(p)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(r.opts.CacheDir, key+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(r.opts.CacheDir, key+".json"))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return nil
}

// selfHash identifies the running gomagi by the content of its executable,
// so a build of other code, even one that still says devel, starts with an
// empty cache.
func selfHash() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	f, err := os.Open(exe) // #nosec G304 -- gomagi's own executable
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
