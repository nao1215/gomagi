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

// TestAB takes 200 ms, so the whole suite is clearly slower than the
// other tests and the choice between them does not follow timing noise.
func TestAB(t *testing.T) {
	time.Sleep(200 * time.Millisecond)
	if A(5) <= 0 || B(5) <= 0 || C(5) <= 0 || D(5) <= 0 {
		t.Error("A, B, C or D is not positive")
	}
}
