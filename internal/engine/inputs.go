package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/nao1215/gomagi/internal/gotool"
)

// testInputs is what the tests of a package read while they ran:
// environment variables, and files and directories inside the module, by
// slash-separated path relative to it. The test binary logs them itself
// under -test.testlogfile, as it does for go test's cache, and every run
// adds what it logged, so a branch only a mutant takes counts too. A cached
// result is reused only while every one of them is as it was.
type testInputs struct {
	Env  []string `json:"env"`
	Open []string `json:"open"`
	Stat []string `json:"stat"`
}

// runEnv are the environment variables gomagi sets for each test process,
// with values of its own, such as a new temporary directory per run. Their
// values say nothing about the user's environment.
var runEnv = []string{"TMPDIR", "TMP", "TEMP", "PWD", "GOCOVERDIR", "GOFLAGS", "GOMAGI_ACTIVE", "GOMAGI_HIT_LIMIT", "GOMAGI_MEMORY_LIMIT", "GOMAGI_CHILDLOG", gotool.EnvParent}

// add records what log names, keeping the paths inside moduleDir: paths
// outside it, such as the temporary directory, are left out, as go test
// leaves them out.
func (in *testInputs) add(log gotool.TestLog, moduleDir string) {
	for _, name := range log.Getenv {
		if !slices.Contains(runEnv, name) {
			in.Env = append(in.Env, name)
		}
	}
	for _, p := range []struct {
		from []string
		to   *[]string
	}{{log.Open, &in.Open}, {log.Stat, &in.Stat}} {
		for _, name := range p.from {
			if rel, inside := within(moduleDir, name); inside {
				*p.to = append(*p.to, rel)
			}
		}
	}
	for _, list := range []*[]string{&in.Env, &in.Open, &in.Stat} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
}

// merge adds what o holds to in.
func (in *testInputs) merge(o testInputs) {
	for _, p := range []struct{ to, from *[]string }{{&in.Env, &o.Env}, {&in.Open, &o.Open}, {&in.Stat, &o.Stat}} {
		*p.to = append(*p.to, *p.from...)
		slices.Sort(*p.to)
		*p.to = slices.Compact(*p.to)
	}
}

// within returns path relative to root, slash-separated, and whether path
// lies inside root.
func within(root, path string) (string, bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// hash returns the digest of the current value of every input under
// moduleDir: each variable's value or absence, each opened file's content
// or each opened directory's names, and each statted path's kind and size.
// Modification times are left out: a checkout sets them all anew.
func (in testInputs) hash(moduleDir string) string {
	h := sha256.New()
	// The runtime reads GODEBUG without logging it.
	for _, name := range append([]string{"GODEBUG"}, in.Env...) {
		v, ok := os.LookupEnv(name)
		keyLine(h, "env %s %t %q\n", name, ok, v)
	}
	for _, rel := range in.Open {
		path := filepath.Join(moduleDir, filepath.FromSlash(rel))
		keyLine(h, "open %s ", rel)
		info, err := os.Stat(path)
		switch {
		case err != nil:
			keyLine(h, "missing\n")
		case info.IsDir():
			entries, err := os.ReadDir(path)
			keyLine(h, "dir %t", err == nil)
			for _, e := range entries {
				keyLine(h, " %s %t", e.Name(), e.IsDir())
			}
			keyLine(h, "\n")
		case !info.Mode().IsRegular():
			// A named pipe or a device could block a read, and its content
			// is not the file's anyway.
			keyLine(h, "special %v\n", info.Mode().Type())
		default:
			keyLine(h, "file %s\n", fileDigest(path))
		}
	}
	for _, rel := range in.Stat {
		info, err := os.Stat(filepath.Join(moduleDir, filepath.FromSlash(rel)))
		if err != nil {
			keyLine(h, "stat %s missing\n", rel)
			continue
		}
		keyLine(h, "stat %s %t %d %v\n", rel, info.IsDir(), info.Size(), info.Mode())
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fileDigest returns the SHA-256 of the file at path, or a marker that it
// could not be read.
func fileDigest(path string) string {
	f, err := os.Open(path) // #nosec G304 -- a file inside the module the tests read.
	if err != nil {
		return "unreadable"
	}
	defer f.Close() //nolint:errcheck // read only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "unreadable"
	}
	return hex.EncodeToString(h.Sum(nil))
}
