package golist

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestFilesExist(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{join .GoFiles "\n"}}`, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range strings.Fields(string(out)) {
		if _, err := os.Stat(filepath.Join(".", name)); err != nil {
			t.Errorf("go list names %s, which is not on disk: %v", name, err)
		}
	}
}

func TestTwice(t *testing.T) {
	if Twice(2) != 4 {
		t.Error("Twice(2) is not 4")
	}
}
