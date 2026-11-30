package ignore

import "testing"

func TestAll(t *testing.T) {
	if Add(2, 3) != 5 || Sub(5, 3) != 2 || !Debug(1) {
		t.Error("wrong result")
	}
}
