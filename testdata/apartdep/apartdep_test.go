package apartdep

import (
	"os"
	"testing"
	"time"
)

func TestDirty(t *testing.T) {
	Dirty()
}

func TestOpen(t *testing.T) {
	Clean()
	f, err := os.OpenFile("lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("another process holds the lock: %v", err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("lock")
	})
	time.Sleep(200 * time.Millisecond)
}

// TestDouble cannot tell n*2 from n/2, so the mutant of Double lives.
func TestDouble(t *testing.T) {
	if IsDirty() {
		t.Fatal("TestOpen did not clean up after TestDirty")
	}
	if Double(0) != 0 {
		t.Error("Double(0) is not 0")
	}
}
