package gotool

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestReadTestLog(t *testing.T) {
	t.Parallel()
	dir, other := t.TempDir(), t.TempDir()
	log := testLogHeader +
		"getenv HOME\n" +
		"open data.txt\n" +
		"stat " + filepath.Join(other, "go.mod") + "\n" +
		"chdir " + other + "\n" +
		"open shared.txt\n" +
		"open half-writ"
	path := filepath.Join(t.TempDir(), "testlog")
	if err := os.WriteFile(path, []byte(log), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadTestLog(path, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := TestLog{
		Getenv: []string{"HOME"},
		Open:   []string{filepath.Join(dir, "data.txt"), filepath.Join(other, "shared.txt")},
		Stat:   []string{filepath.Join(other, "go.mod")},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ReadTestLog = %+v, want %+v", got, want)
	}
	for _, bad := range []string{"no header\n", testLogHeader + "nonsense\n", testLogHeader + "write x\n"} {
		if err := os.WriteFile(path, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadTestLog(path, dir); err == nil {
			t.Errorf("ReadTestLog(%q) returned no error", bad)
		}
	}
	if _, err := ReadTestLog(filepath.Join(dir, "missing"), dir); err == nil {
		t.Error("a missing log returned no error")
	}
}
