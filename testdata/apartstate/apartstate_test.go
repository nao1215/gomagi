package apartstate

import (
	"os"
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	Keep(Zero(1))
}

func TestOpen(t *testing.T) {
	f, err := os.OpenFile("lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("another process holds the lock: %v", err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("lock")
	})
	time.Sleep(200 * time.Millisecond)
	if Kept() != 0 {
		t.Errorf("Kept() = %d, want 0", Kept())
	}
}
