package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/nao1215/gomagi/internal/gotool"
)

func TestTestInputsKeepWhatTheModuleHolds(t *testing.T) {
	t.Parallel()
	mod := t.TempDir()
	outside := t.TempDir()
	var in testInputs
	in.add(gotool.TestLog{
		Getenv: []string{"HOME", "TMPDIR", "HOME"},
		Open:   []string{filepath.Join(mod, "sub", "data.txt"), filepath.Join(outside, "x")},
		Stat:   []string{filepath.Join(mod, "go.mod")},
	}, mod)
	// A second run adds what only it read.
	in.add(gotool.TestLog{Getenv: []string{"ALLOW"}, Open: []string{filepath.Join(mod, "shared.txt")}}, mod)
	want := testInputs{Env: []string{"ALLOW", "HOME"}, Open: []string{"shared.txt", "sub/data.txt"}, Stat: []string{"go.mod"}}
	if !reflect.DeepEqual(in, want) {
		t.Errorf("inputs = %+v, want %+v", in, want)
	}
}

func TestTestInputsHashFollowsWhatTheTestsRead(t *testing.T) {
	mod := t.TempDir()
	if err := os.WriteFile(filepath.Join(mod, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	in := testInputs{Env: []string{"GOMAGI_TEST_INPUT"}, Open: []string{"a.txt", "."}, Stat: []string{"missing"}}
	t.Setenv("GOMAGI_TEST_INPUT", "1")
	base := in.hash(mod)
	if in.hash(mod) != base {
		t.Fatal("the hash of unchanged inputs changed")
	}
	changes := []struct {
		name string
		do   func() error
	}{
		{"a variable's value", func() error { t.Setenv("GOMAGI_TEST_INPUT", "2"); return nil }},
		{"an opened file's content", func() error { return os.WriteFile(filepath.Join(mod, "a.txt"), []byte("b"), 0o600) }},
		{"an opened directory's names", func() error { return os.WriteFile(filepath.Join(mod, "b.txt"), nil, 0o600) }},
		{"a statted path's existence", func() error { return os.WriteFile(filepath.Join(mod, "missing"), nil, 0o600) }},
	}
	prev := base
	for _, c := range changes {
		if err := c.do(); err != nil {
			t.Fatal(err)
		}
		if h := in.hash(mod); h == prev {
			t.Errorf("changing %s left the hash as it was", c.name)
		} else {
			prev = h
		}
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	root := filepath.Join(string(filepath.Separator)+"m", "mod")
	cases := []struct {
		name   string
		path   string
		rel    string
		inside bool
	}{
		{"a file inside", filepath.Join(root, "sub", "a.txt"), "sub/a.txt", true},
		{"the root itself", root, ".", true},
		{"the parent", filepath.Dir(root), "", false},
		{"a sibling", filepath.Join(filepath.Dir(root), "other", "a.txt"), "", false},
		{"a name that starts with dots", filepath.Join(root, "..a"), "..a", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if rel, inside := within(root, c.path); rel != c.rel || inside != c.inside {
				t.Errorf("within(%q) = %q, %t; want %q, %t", c.path, rel, inside, c.rel, c.inside)
			}
		})
	}
}

// TestTestInputsHashFollowsEveryStattedPath: a missing path does not stop
// the paths after it from counting.
func TestTestInputsHashFollowsEveryStattedPath(t *testing.T) {
	t.Parallel()
	mod := t.TempDir()
	write(t, filepath.Join(mod, "b.txt"), "b")
	in := testInputs{Stat: []string{"a.txt", "b.txt"}}
	before := in.hash(mod)
	write(t, filepath.Join(mod, "b.txt"), "bigger")
	if in.hash(mod) == before {
		t.Error("the size of the path after a missing one left the hash as it was")
	}
}
