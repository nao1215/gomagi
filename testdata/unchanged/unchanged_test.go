package unchanged

import "testing"

func TestClamp(t *testing.T) {
	if Clamp(3) != 3 || Clamp(20) != 10 {
		t.Error("Clamp does not clamp")
	}
}

func TestStore(t *testing.T) {
	Store(3)
}

func TestLoad(t *testing.T) {
	if Load() != 6 {
		t.Errorf("Load() = %d, want 6", Load())
	}
}
