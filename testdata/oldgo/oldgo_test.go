package oldgo

import "testing"

func TestMax(t *testing.T) {
	if Max(3, 1) != 3 || Max(1, 3) != 3 {
		t.Error("Max is wrong")
	}
}
