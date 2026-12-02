package straygo

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDir(t *testing.T) {
	path := filepath.Join(Dir(1), "zz_other.go")
	if err := os.WriteFile(path, []byte("package other\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if Dir(1) != "." {
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
	}
}

func TestArith(t *testing.T) {
	if Add(2, 3) != 5 || Sub(5, 3) != 2 {
		t.Fatal("arithmetic")
	}
}
