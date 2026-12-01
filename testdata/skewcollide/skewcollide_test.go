package skewcollide

import (
	"os"
	"testing"
	"time"
)

func TestServe(t *testing.T) {
	// The error is ignored on purpose: a copy that starts second uses the
	// server of the first.
	if f, err := os.OpenFile("lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600); err == nil {
		t.Cleanup(func() {
			_ = f.Close()
			_ = os.Remove("lock")
		})
	}
	time.Sleep(100 * time.Millisecond)
	if _, err := os.Stat("lock"); err != nil {
		t.Fatalf("the server is gone: %v", err)
	}
	if Half(8) != 4 {
		t.Error("Half is wrong")
	}
}

func TestTriple(t *testing.T) {
	if Triple(2) != 6 {
		t.Error("Triple is wrong")
	}
}
