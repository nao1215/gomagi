package skipalone

import "testing"

func TestPrepare(t *testing.T) {
	Prepare()
}

func TestUse(t *testing.T) {
	if !Ready() {
		t.Skip("TestPrepare did not run")
	}
	if Triple(2) != 6 {
		t.Error("Triple(2) is not 6")
	}
}
