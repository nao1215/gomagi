package initorder

import "testing"

func TestSum(t *testing.T) {
	if Sum != 5 {
		t.Fatalf("Sum = %d, want 5", Sum)
	}
}
