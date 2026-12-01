package c

import (
	"os"
	"testing"
	"time"
)

// TestHalf cannot tell n/2 from n*2, so that mutant lives unless a run
// beside the test of package a takes the lock first.
func TestHalf(t *testing.T) {
	f, err := os.OpenFile("../lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("another process holds the lock: %v", err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("../lock")
	})
	time.Sleep(100 * time.Millisecond)
	if Half(0) != 0 {
		t.Error("Half(0) is not 0")
	}
}
