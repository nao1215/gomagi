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
	"slices"

	"github.com/nao1215/gomagi/internal/gotool"
	"github.com/nao1215/gomagi/internal/load"
	"github.com/nao1215/gomagi/internal/mutant"
)

// cacheKey hashes what the outcome of a package's mutants is built from:
// gomagi itself, the options that change outcomes, the go command's build
// settings and workspace (see gotool.Env), go.mod and go.sum, the mutants
// selected, and every file of the package and of the packages its tests
// build from the module or from a module replaced by a local directory,
// testdata included, with where each symbolic link among them points. What
// the tests read at run time, environment variables and files elsewhere in
// the module, is checked when the result is read back (see testInputs).
// Files outside the module, modification times, and what a test reads
// before the test binary starts its log, in a package initializer, are in
// neither.
func (r *runner) cacheKey(ctx context.Context, p *load.Package, sites []mutant.Site) (string, error) {
	h := sha256.New()
	if err := r.keyBase(ctx, h, p.ModuleDir); err != nil {
		return "", err
	}
	for i := range sites {
		s := &sites[i]
		for _, m := range s.Mutants {
			keyLine(h, "mutant %d %s:%d:%d %s %s critical=%t\n", m.ID, relTo(p.ModuleDir, s.File), s.Line, s.Column, m.Kind, m.To, s.Critical)
			if m.Forced != "" {
				// Only a forcing mutant has it, so other keys stay as they were.
				keyLine(h, "forced %s\n", m.Forced)
			}
		}
	}
	dirs, files, err := gotool.LocalDeps(ctx, gotool.BuildOptions{ModuleDir: p.ModuleDir, ImportPath: p.ImportPath, Tags: r.opts.Tags})
	if err != nil {
		return "", err
	}
	if err := hashLocalDeps(h, p.ModuleDir, dirs, files, resolved(r.opts.Output), r.own); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// resolved returns the absolute path of the file at path with the links of
// its directory followed, as walkPackage names files, or "" for none. The
// file itself need not exist.
func resolved(path string) string {
	if path == "" {
		return ""
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return ""
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(abs))
	if err != nil {
		return ""
	}
	return filepath.Join(dir, filepath.Base(abs))
}

// openCache, for a run with a cache, identifies the gomagi executable and
// finds the directories that are no part of a package.
func (r *runner) openCache(ctx context.Context) error {
	if r.opts.CacheDir == "" {
		return nil
	}
	self, err := selfHash()
	if err != nil {
		return fmt.Errorf("identify gomagi for its cache: %w", err)
	}
	r.self, r.own = self, ownDirs(ctx, r.opts.CacheDir)
	return nil
}

// ownDirs creates the cache directory at path and returns it and the go
// command's build cache with their links resolved, as a walk of a package
// that holds one meets it. One that cannot be resolved is left out: storing
// a result reports a cache directory that cannot be made.
func ownDirs(ctx context.Context, path string) []string {
	var own []string
	if err := os.MkdirAll(path, 0o750); err == nil {
		own = append(own, path)
	}
	if dir, err := gotool.BuildCache(ctx); err == nil && filepath.IsAbs(dir) {
		own = append(own, dir)
	}
	var out []string
	for _, dir := range own {
		abs, err := filepath.Abs(dir)
		if err != nil {
			continue
		}
		if abs, err = filepath.EvalSymlinks(abs); err == nil {
			out = append(out, abs)
		}
	}
	return out
}

// foreignTo returns gotool.ForeignDir with the directories of own counted
// as foreign too. A cache inside a package holds the results of earlier
// runs and builds, which change with every run and which the tests do not
// read.
func foreignTo(own []string) func(path, rel string) bool {
	return func(path, rel string) bool {
		return slices.Contains(own, path) || gotool.ForeignDir(path, rel)
	}
}

// hashLocalDeps hashes package trees and any build inputs outside those
// trees, leaving out the file at skip, which is the report of the run, and
// the directories of own.
func hashLocalDeps(h hash.Hash, root string, dirs, files []string, skip string, own []string) error {
	hashed := make(map[string]bool)
	for _, dir := range dirs {
		err := walkPackage(dir, foreignTo(own), func(rel string, d fs.DirEntry) error {
			name := filepath.Join(relTo(root, dir), rel)
			switch {
			case skip != "" && filepath.Base(rel) == filepath.Base(skip) && resolved(filepath.Join(dir, rel)) == skip:
				return nil
			case d.Type()&fs.ModeSymlink != 0:
				// A test reads through the link, so where it points is
				// part of the code under test.
				target, err := os.Readlink(filepath.Join(root, name))
				if err != nil {
					return err
				}
				keyLine(h, "link %s %s\n", filepath.ToSlash(name), target)
				return nil
			case !d.Type().IsRegular():
				return nil
			}
			hashed[filepath.Join(dir, rel)] = true
			return hashFile(h, root, name)
		})
		if err != nil {
			return fmt.Errorf("hash the files of %s: %w", dir, err)
		}
	}
	// A package can embed a file below another package's directory, which
	// the walk skips. Hash every build input the walk did not read.
	for _, file := range files {
		if !hashed[file] {
			if err := hashFile(h, root, relTo(root, file)); err != nil {
				return err
			}
		}
	}
	return nil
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

// cacheEntry is a stored result with what the tests read when it was made.
type cacheEntry struct {
	Inputs testInputs
	// InputsHash is the digest of the inputs when the result was made.
	InputsHash string
	Result     Package
	// Again lists the mutants, by ID, whose outcome is not reused: a run
	// of theirs passed without its test log, so what they made the tests
	// read is unknown. A run the mutant made crash, as a panic does, is
	// not among them: it failed by the mutant's own behavior.
	Again []int `json:",omitempty"`
	// Reach is what the package's tests reached of the other packages they
	// link, for the survivors of those to run with.
	Reach *cachedReach `json:",omitempty"`
}

// loadCached returns the stored result for key, if there is one and every
// input the tests read is as it was then, with its paths placed under
// moduleDir.
func (r *runner) loadCached(key, moduleDir string) (cacheEntry, bool) {
	b, err := os.ReadFile(filepath.Join(r.opts.CacheDir, key+".json")) // #nosec G304 -- a file of gomagi's cache
	if err != nil {
		return cacheEntry{}, false
	}
	var e cacheEntry
	if err := json.Unmarshal(b, &e); err != nil || e.InputsHash == "" || e.Inputs.hash(moduleDir) != e.InputsHash {
		return cacheEntry{}, false
	}
	e.Result = relocate(e.Result, func(rel string) string { return filepath.Join(moduleDir, filepath.FromSlash(rel)) })
	return e, true
}

// relocate returns p with its directory and the file of each mutant passed
// through move. Results are stored relative to their module, since another
// checkout of the same code has the same key.
func relocate(p Package, move func(string) string) Package {
	p.Dir = move(p.Dir)
	moveMutants := func(ms []Mutant) []Mutant {
		ms = slices.Clone(ms)
		for i := range ms {
			ms[i].File = move(ms[i].File)
		}
		return ms
	}
	p.Mutants = moveMutants(p.Mutants)
	p.Hints = slices.Clone(p.Hints)
	for i := range p.Hints {
		p.Hints[i].Mutants = moveMutants(p.Hints[i].Mutants)
	}
	return p
}

// storeCached writes the result of a package under key, with its paths
// relative to moduleDir and what its tests read; a rename makes it appear
// whole or not at all.
func (r *runner) storeCached(key, moduleDir string, p Package, in testInputs, again []int, reach *cachedReach) (string, error) {
	digest := in.hash(moduleDir)
	return digest, r.writeCache(key, cacheEntry{
		Inputs: in, InputsHash: digest,
		Result: relocate(p, func(path string) string { return relTo(moduleDir, path) }),
		Again:  again, Reach: reach,
	})
}

// writeCache writes v as JSON to the file name.json of the cache
// directory; a rename makes it appear whole or not at all.
func (r *runner) writeCache(name string, v any) error {
	if err := os.MkdirAll(r.opts.CacheDir, 0o750); err != nil {
		return err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(r.opts.CacheDir, name+".*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(b)
	if err = errors.Join(err, tmp.Close()); err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(r.opts.CacheDir, name+".json"))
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

// keyBase writes to h what every result of a package in moduleDir depends
// on: the gomagi executable, the flags that change outcomes, the go
// command's settings and the module's go.mod and go.sum.
func (r *runner) keyBase(ctx context.Context, h hash.Hash, moduleDir string) error {
	keyLine(h, "gomagi %s\n", r.self)
	// The results that CacheMutants puts together are approximate, so a run
	// without it reads none of them.
	keyLine(h, "options tags=%q covering-only=%t whole-suite=%t matrix=%t verify=%d memory=%d by-mutant=%t\n",
		r.opts.Tags, r.opts.SkipSuite, r.opts.WholeSuite, r.opts.Matrix, r.opts.Verify, r.opts.MemoryLimit, r.opts.CacheMutants && r.opts.CacheDir != "")
	env, err := gotool.Env(ctx, moduleDir)
	if err != nil {
		return err
	}
	keyLine(h, "env\n%s", env)
	for _, name := range gotool.ModuleFiles {
		if err := hashFile(h, moduleDir, name); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	return nil
}

// keepKey records the cache key of the result of the package at path, and
// whether it was read back from the cache, for the runs of its survivors
// with the tests of other packages.
func (r *runner) keepKey(path, key string, reused bool, inputs string) {
	if key == "" {
		return
	}
	r.keysMu.Lock()
	defer r.keysMu.Unlock()
	if r.keys == nil {
		r.keys = map[string]resultKey{}
	}
	r.keys[path] = resultKey{key: key, reused: reused, inputs: inputs}
}

// elsewhereKey returns the cache key of running the survivors ids of the
// package at path with the tests of the package at tester, and whether a
// stored outcome of it may be read: only when both results were read back
// from the cache, so the code of both and every input their tests read are
// as they were. A tester with no mutants has no key, and its runs repeat.
// The third result digests what the tests of both read for their results,
// which a stored outcome must have been made with to be read.
func (r *runner) elsewhereKey(path, tester string, ids []int) (key string, readable bool, results string) {
	r.keysMu.Lock()
	p, okP := r.keys[path]
	t, okT := r.keys[tester]
	r.keysMu.Unlock()
	if !okP || !okT {
		return "", false, ""
	}
	h := sha256.New()
	keyLine(h, "elsewhere %s %s %v\n", p.key, t.key, ids)
	key = "elsewhere-" + hex.EncodeToString(h.Sum(nil))
	h.Reset()
	keyLine(h, "inputs %s %s\n", p.inputs, t.inputs)
	return key, p.reused && t.reused, hex.EncodeToString(h.Sum(nil))
}

// elsewhereEntry is the stored outcome of running a package's survivors
// with the tests of another package: the tests that killed each mutant it
// killed, by mutant ID, the mutants to run again, what those runs read,
// with its digest then, and the digest of what the tests of both packages
// read for their results then. An outcome kept from before those inputs
// changed, as one whose refresh failed, is not read: the tests that reach
// each survivor may differ.
type elsewhereEntry struct {
	Kills      map[int][]string
	Again      []int `json:",omitempty"`
	Inputs     testInputs
	InputsHash string
	Results    string
}

// readElsewhere returns the outcome stored under key when it may be read,
// it was made with the results whose inputs digest to results, and what its
// runs read is unchanged under moduleDir, nil otherwise.
func (r *runner) readElsewhere(key string, readable bool, results, moduleDir string) *elsewhereEntry {
	if !readable {
		return nil
	}
	b, err := os.ReadFile(filepath.Join(r.opts.CacheDir, key+".json")) // #nosec G304 -- a file of gomagi's cache
	var e elsewhereEntry
	if err != nil || json.Unmarshal(b, &e) != nil || e.Results != results || e.InputsHash == "" || e.Inputs.hash(moduleDir) != e.InputsHash {
		return nil
	}
	return &e
}

// cachedElsewhere runs the survivors of res, the result of p, with the
// tests of t as killElsewhere does, reading the outcome from the cache
// when it is stored there and what its runs read is unchanged, and storing
// one whose runs' reads are all known without an error. Only the mutants a
// stored outcome names to run again run again.
func (r *runner) cachedElsewhere(ctx context.Context, p *load.Package, res Package, t gotool.TestDeps, killed map[int]bool) (map[int][]string, error) {
	ids := survivors(res, p)
	key, readable, results := "", false, ""
	if len(ids) > 0 && r.opts.CacheDir != "" {
		key, readable, results = r.elsewhereKey(p.ImportPath, t.ImportPath, ids)
	}
	var only []int
	stored := r.readElsewhere(key, readable, results, p.ModuleDir)
	if stored != nil {
		if len(stored.Again) == 0 {
			return stored.Kills, nil
		}
		only = stored.Again
	}
	out, err := r.killElsewhere(ctx, p, res, t, only, killed)
	if stored != nil {
		if out.kills == nil {
			out.kills = map[int][]string{}
		}
		for id, tests := range stored.Kills {
			if !slices.Contains(only, id) {
				out.kills[id] = tests
			}
		}
		out.inputs.merge(stored.Inputs)
	}
	if key != "" && err == nil && ctx.Err() == nil && out.complete {
		e := elsewhereEntry{Kills: out.kills, Again: out.again, Inputs: out.inputs, InputsHash: out.inputs.hash(p.ModuleDir), Results: results}
		if werr := r.writeCache(key, e); werr != nil {
			r.opts.Observer.Note(fmt.Sprintf("%s: could not store in the cache the run of the survivors with the tests of %s: %v", p.ImportPath, t.ImportPath, werr))
		}
	}
	return out.kills, err
}
