package leftover

import (
	"os"
	"testing"
)

func TestDouble(t *testing.T) {
	if err := os.WriteFile("saved", []byte("saved"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Double(3); got != 6 {
		t.Errorf("Double(3) = %d, want 6", got)
	}
}
