package a

import (
	"os"
	"testing"
	"time"
)

// TestDouble cannot tell n*2 from n/2, so that mutant lives unless a run
// beside the test of package c takes the lock first.
func TestDouble(t *testing.T) {
	f, err := os.OpenFile("../lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("another process holds the lock: %v", err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("../lock")
	})
	time.Sleep(100 * time.Millisecond)
	if Double(0) != 0 {
		t.Error("Double(0) is not 0")
	}
}
