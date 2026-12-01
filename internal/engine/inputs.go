package engine

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// testInputs is what the tests of a package read while they ran without a
// mutant: environment variables, and files and directories inside the
// module, by slash-separated path relative to it. The test binary logs
// them itself under -test.testlogfile, as it does for go test's cache. A
// cached result is reused only while every one of them is as it was.
type testInputs struct {
	Env  []string `json:"env"`
	Open []string `json:"open"`
	Stat []string `json:"stat"`
}

// testLogHeader starts the log a test binary writes.
const testLogHeader = "# test log\n"

// runEnv are the environment variables gomagi sets for each test process,
// with values of its own, such as a new temporary directory per run. Their
// values say nothing about the user's environment.
var runEnv = []string{"TMPDIR", "TMP", "TEMP", "PWD", "GOCOVERDIR", "GOFLAGS", "GOMAGI_ACTIVE", "GOMAGI_HIT_LIMIT", "GOMAGI_MEMORY_LIMIT"}

// readTestLog reads the log at path that a test binary run in dir wrote,
// keeping the paths inside moduleDir. Paths outside it, such as the
// temporary directory, are left out, as go test leaves them out.
func readTestLog(path, dir, moduleDir string) (testInputs, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- the log is in gomagi's work directory.
	if err != nil {
		return testInputs{}, err
	}
	if !bytes.HasPrefix(b, []byte(testLogHeader)) {
		return testInputs{}, fmt.Errorf("%s is not a test log", path)
	}
	var in testInputs
	pwd := dir
	sc := bufio.NewScanner(bytes.NewReader(b[len(testLogHeader):]))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		if err := in.add(sc.Text(), &pwd, moduleDir); err != nil {
			return testInputs{}, err
		}
	}
	if err := sc.Err(); err != nil {
		return testInputs{}, err
	}
	for _, list := range []*[]string{&in.Env, &in.Open, &in.Stat} {
		slices.Sort(*list)
		*list = slices.Compact(*list)
	}
	return in, nil
}

// add records one line of a test log; pwd follows the chdir lines, against
// which relative paths resolve.
func (in *testInputs) add(line string, pwd *string, moduleDir string) error {
	op, name, ok := strings.Cut(line, " ")
	if !ok {
		return fmt.Errorf("malformed test log line %q", line)
	}
	switch op {
	case "getenv":
		if !slices.Contains(runEnv, name) {
			in.Env = append(in.Env, name)
		}
	case "chdir":
		*pwd = name
	case "open", "stat":
		if !filepath.IsAbs(name) {
			name = filepath.Join(*pwd, name)
		}
		rel, inside := within(moduleDir, name)
		switch {
		case !inside:
		case op == "open":
			in.Open = append(in.Open, rel)
		default:
			in.Stat = append(in.Stat, rel)
		}
	default:
		return fmt.Errorf("unknown test log action %q", op)
	}
	return nil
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
				keyLine(h, " %s", e.Name())
			}
			keyLine(h, "\n")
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
