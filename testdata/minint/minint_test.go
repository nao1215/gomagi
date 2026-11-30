package minint

import "testing"

func TestLow(t *testing.T) {
	if Low() >= 0 {
		t.Error("Low() is not negative")
	}
}
