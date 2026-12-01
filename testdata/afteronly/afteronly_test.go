package afteronly

import "testing"

func TestOpen(t *testing.T) {
	Open()
}

func TestHalf(t *testing.T) {
	if !Ready() {
		t.Fatal("TestOpen did not run first")
	}
	if Half(8) != 4 {
		t.Errorf("Half(8) = %d, want 4", Half(8))
	}
}
