package partcollide

import (
	"os"
	"testing"
	"time"
)

func TestCap(t *testing.T) {
	f, err := os.OpenFile("lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatalf("another process holds the lock: %v", err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("lock")
	})
	time.Sleep(200 * time.Millisecond)
	if Cap(5) != 5 || Cap(500) != 100 {
		t.Error("Cap is wrong")
	}
}

func TestDouble(t *testing.T) {
	if Double(3) != 6 {
		t.Error("Double is wrong")
	}
}
