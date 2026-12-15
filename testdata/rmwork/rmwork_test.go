package rmwork

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScratch(t *testing.T) {
	dir, err := os.MkdirTemp("", "rmwork-")
	if err != nil {
		t.Fatal(err)
	}
	got := Scratch(dir, 1)
	// Remove only what the test made or a directory gomagi made, never
	// anything else of the machine.
	if got != dir && !strings.HasPrefix(filepath.Base(got), "gomagi-") {
		t.Fatalf("Scratch(%q, 1) = %q", dir, got)
	}
	if err := os.RemoveAll(got); err != nil {
		t.Fatal(err)
	}
	if got != dir {
		t.Errorf("Scratch(%q, 1) = %q", dir, got)
	}
}
