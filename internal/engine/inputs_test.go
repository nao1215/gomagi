package engine

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadTestLog(t *testing.T) {
	t.Parallel()
	mod := t.TempDir()
	pkg := filepath.Join(mod, "sub")
	outside := t.TempDir()
	log := testLogHeader +
		"getenv HOME\n" +
		"getenv TMPDIR\n" +
		"getenv HOME\n" +
		"open data.txt\n" +
		"stat " + filepath.Join(mod, "go.mod") + "\n" +
		"open " + filepath.Join(outside, "x") + "\n" +
		"chdir " + mod + "\n" +
		"open shared.txt\n"
	path := filepath.Join(t.TempDir(), "testlog")
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readTestLog(path, pkg, mod)
	if err != nil {
		t.Fatal(err)
	}
	want := testInputs{Env: []string{"HOME"}, Open: []string{"shared.txt", "sub/data.txt"}, Stat: []string{"go.mod"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("readTestLog = %+v, want %+v", got, want)
	}
	for _, bad := range []string{"no header\n", testLogHeader + "nonsense\n", testLogHeader + "write x\n"} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := readTestLog(path, pkg, mod); err == nil {
			t.Errorf("readTestLog(%q) returned no error", bad)
		}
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
