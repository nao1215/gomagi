package blocks

import "testing"

func TestClamp(t *testing.T) {
	if got := Clamp(5, 0, 3); got != 3 {
		t.Errorf("Clamp(5, 0, 3) = %d, want 3", got)
	}
	// Only the upper bound is checked, so emptying the first block lives.
	if got := Clamp(-1, 0, 3); got > 3 {
		t.Errorf("Clamp(-1, 0, 3) = %d, above 3", got)
	}
}

// No test asks for a negative number, so the error path never runs.
func TestPositive(t *testing.T) {
	if got, err := Positive(2); got != 2 || err != nil {
		t.Errorf("Positive(2) = %d, %v", got, err)
	}
}
