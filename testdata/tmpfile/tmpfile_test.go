package tmpfile

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// hold creates a fixed name under os.TempDir and keeps it for a while; it
// fails when another test process created it first.
func hold(t *testing.T) {
	t.Helper()
	path := filepath.Join(os.TempDir(), "gomagi-tmpfile-fixture")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = f.Close()
		_ = os.Remove(path)
	})
	time.Sleep(200 * time.Millisecond)
}

func TestBelow(t *testing.T) {
	hold(t)
	if Clamp(5) != 5 {
		t.Error("Clamp(5) is not 5")
	}
}

func TestAbove(t *testing.T) {
	hold(t)
	if Clamp(20) != 10 {
		t.Error("Clamp(20) is not 10")
	}
}
