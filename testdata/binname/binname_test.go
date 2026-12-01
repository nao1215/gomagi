package binname

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInc(t *testing.T) {
	if name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe"); name != "binname.test" {
		t.Fatalf("the test binary is %s, not binname.test", name)
	}
	if Inc(1) != 2 {
		t.Error("Inc(1) is not 2")
	}
}
