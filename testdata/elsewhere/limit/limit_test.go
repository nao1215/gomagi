package limit

import "testing"

func TestSum(t *testing.T) {
	if got := Sum(0, 0); got != 0 {
		t.Errorf("Sum(0, 0) = %d, want 0", got)
	}
}
