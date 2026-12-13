package calc

import "testing"

func TestHalf(t *testing.T) {
	if Half(4) != 2 || Half(-4) != 0 {
		t.Error("Half is wrong")
	}
}
