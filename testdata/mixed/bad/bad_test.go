package bad

import "testing"

func TestHalf(t *testing.T) {
	if Half(3) != 2 {
		t.Fatal("Half(3) != 2")
	}
}
