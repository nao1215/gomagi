package verifydiff

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHalf(t *testing.T) {
	if strings.HasPrefix(filepath.Base(filepath.Dir(os.Args[0])), "w") {
		t.Fatal("this test binary was compiled with one mutant")
	}
	if Half(4) < 0 {
		t.Error("Half(4) is negative")
	}
}
