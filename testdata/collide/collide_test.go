package collide

import (
	"errors"
	"io/fs"
	"os"
	"testing"
	"time"
)

// hold creates the lock file and keeps it while the process sleeps. It
// reports false when another test process already holds it.
func hold(t *testing.T) bool {
	t.Helper()
	f, err := os.OpenFile("lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return false
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove("lock")
	})
	time.Sleep(200 * time.Millisecond)
	return true
}

// TestBelow fails beside another test process.
func TestBelow(t *testing.T) {
	if !hold(t) {
		t.Fatal("another test process holds the lock")
	}
	if Clamp(5) != 5 {
		t.Error("Clamp(5) is not 5")
	}
}

// TestAbove skips beside another test process, as a test does when the
// service it starts is not available.
func TestAbove(t *testing.T) {
	if !hold(t) {
		t.Skip("another test process holds the lock")
	}
	if Clamp(20) != 10 {
		t.Error("Clamp(20) is not 10")
	}
}
