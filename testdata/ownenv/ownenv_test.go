package ownenv

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// TestMain prints Double(21) and ends when the test below started the
// process. It fails when a variable of gomagi is in the environment, which
// the test made from nothing.
func TestMain(m *testing.M) {
	if os.Getenv("OWNENV_HELPER") != "1" {
		os.Exit(m.Run())
	}
	for _, kv := range os.Environ() {
		if strings.HasPrefix(kv, "GOMAGI_") {
			fmt.Println("in the environment:", kv)
			os.Exit(1)
		}
	}
	fmt.Printf("got=%d\n", Double(21))
}

// TestZero runs the line and cannot tell its mutant apart.
func TestZero(t *testing.T) {
	if Double(0) != 0 {
		t.Fatal("Double(0) is not 0")
	}
}

// TestThroughHelper starts the test binary again with an environment that
// holds one variable.
func TestThroughHelper(t *testing.T) {
	cmd := exec.Command(os.Args[0])
	cmd.Env = []string{"OWNENV_HELPER=1"}
	out, err := cmd.CombinedOutput()
	if err != nil || !strings.Contains(string(out), "got=42") {
		t.Fatalf("helper: %v %s", err, out)
	}
}
