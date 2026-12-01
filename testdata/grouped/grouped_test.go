package grouped

import (
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	Store(3)
}

func TestLoad(t *testing.T) {
	if Load() != 6 {
		t.Errorf("Load() = %d, want 6", Load())
	}
}

// TestAB takes a second, so the whole suite is slow enough for mutants to
// run it in groups.
func TestAB(t *testing.T) {
	time.Sleep(time.Second)
	if A(5) <= 0 || B(5) <= 0 || C(5) <= 0 || D(5) <= 0 {
		t.Error("A, B, C or D is not positive")
	}
}
