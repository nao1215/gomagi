package litter

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	if err := os.WriteFile(filepath.Join(Dir(1), "gomagi-litter.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Dir(1) == "." {
		t.Error("Dir(1) is the current directory")
	}
}
