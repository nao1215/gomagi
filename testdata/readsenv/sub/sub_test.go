package sub

import (
	"os"
	"testing"
)

func TestDouble(t *testing.T) {
	_ = os.Getenv("READSENV_MODE")
	_ = os.TempDir()
	if _, err := os.ReadFile("../shared.txt"); err != nil {
		t.Fatal(err)
	}
	if Double(2) != 4 {
		t.Error("Double(2) is not 4")
	}
}
