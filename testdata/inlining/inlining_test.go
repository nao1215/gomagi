package inlining

import (
	"os/exec"
	"regexp"
	"testing"
)

func TestMix(t *testing.T) {
	if Mix(1, 2) == Mix(2, 1) {
		t.Error("Mix(1, 2) == Mix(2, 1)")
	}
	if Mix(3, 4) != Mix(3, 4) {
		t.Error("Mix is not deterministic")
	}
}

// TestInlining fails when the compiler no longer inlines Mix, as a test of
// a hash function that must not cost a call may check.
func TestInlining(t *testing.T) {
	// Mix and count are both in the library. Ask the compiler about the
	// same sources and overlay without linking another copy of this test.
	out, err := exec.Command("go", "build", "-gcflags=-m", ".").CombinedOutput()
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	// The line ends after the name, so a closure in Mix, Mix.func1, is no match.
	if !regexp.MustCompile(`(?m)can inline Mix$`).Match(out) {
		t.Errorf("Mix is not inlined:\n%s", out)
	}
}
