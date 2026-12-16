package goroot

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDouble(t *testing.T) {
	if got := Double(3); got != 6 {
		t.Fatalf("Double(3) = %d, want 6", got)
	}
}

// TestGoTool holds what go test gives a test: the bin of the Go that runs
// it leads PATH, and GOROOT, when set, names that Go.
func TestGoTool(t *testing.T) {
	out, err := exec.Command("go", "env", "GOROOT").Output()
	if err != nil {
		t.Fatal(err)
	}
	goroot := strings.TrimSpace(string(out))
	if first := filepath.SplitList(os.Getenv("PATH"))[0]; first != filepath.Join(goroot, "bin") {
		t.Fatalf("PATH starts with %s, not %s", first, filepath.Join(goroot, "bin"))
	}
	if env := os.Getenv("GOROOT"); env != "" && env != goroot {
		t.Fatalf("GOROOT is %s, not %s", env, goroot)
	}
}
