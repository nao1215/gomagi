package grouped

import "testing"

func TestStore(t *testing.T) {
	Store(3)
}

func TestLoad(t *testing.T) {
	if Load() != 6 {
		t.Errorf("Load() = %d, want 6", Load())
	}
}

func TestAB(t *testing.T) {
	if A(5) <= 0 || B(5) <= 0 || C(5) <= 0 || D(5) <= 0 {
		t.Error("A, B, C or D is not positive")
	}
}
