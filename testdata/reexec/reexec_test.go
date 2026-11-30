package reexec

import (
	"fmt"
	"os"
	"os/exec"
	"testing"
)

func TestMain(m *testing.M) {
	if os.Getenv("REEXEC_CHILD") == "1" {
		fmt.Print(Double(2))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// TestChild fails on any output of the child beyond what it prints itself,
// such as the warning a coverage-instrumented binary prints when GOCOVERDIR
// is not set.
func TestChild(t *testing.T) {
	if Double(2) != 4 {
		t.Error("Double(2) is not 4")
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "REEXEC_CHILD=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != "4" {
		t.Errorf("the child printed %q, want %q", out, "4")
	}
}
