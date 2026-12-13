package initserve

import "testing"

func TestSumAgreesWithAdd(t *testing.T) {
	if got := via.Add(2, 3); Sum != got {
		t.Fatalf("Sum = %d, Add = %d", Sum, got)
	}
}
