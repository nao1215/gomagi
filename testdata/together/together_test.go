package together

import "testing"

func TestPrepare(t *testing.T) {
	Prepare()
	if Value(1) != 2 {
		t.Error("Value(1) is not 2")
	}
}

// TestAfterPrepare relies on TestPrepare having run in the same process.
func TestAfterPrepare(t *testing.T) {
	if Value(2) != 3 {
		t.Error("Value(2) is not 3")
	}
}
