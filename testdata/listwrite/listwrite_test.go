package listwrite

import (
	"os"
	"testing"
)

// TestMain writes a Go file into the package directory and fails, so the
// test binary fails before gomagi learns its tests.
func TestMain(m *testing.M) {
	_ = os.WriteFile("written.go", []byte("package listwrite\n"), 0o600)
	os.Exit(1)
}

func TestDouble(t *testing.T) {
	if Double(3) != 6 {
		t.Fatal("Double(3) != 6")
	}
}
