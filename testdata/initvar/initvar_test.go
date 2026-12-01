package initvar

import "testing"

func TestTotal(t *testing.T) {
	if Total != 3 {
		t.Errorf("Total = %d, want 3", Total)
	}
}

func TestDouble(t *testing.T) {
	if Double(3) != 6 {
		t.Error("Double(3) is not 6")
	}
}
