package dependent

import "testing"

func TestPrepare(t *testing.T) {
	Prepare()
	_ = Half(4)
}

// TestAfterPrepare relies on TestPrepare having run in the same process.
func TestAfterPrepare(t *testing.T) {
	if !Ready() {
		t.Error("Prepare did not run")
	}
}
