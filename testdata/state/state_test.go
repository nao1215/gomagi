package state

import "testing"

func TestSet(t *testing.T) {
	Set()
}

func TestRead(t *testing.T) {
	if v := Value(); v != 0 && v != 3 {
		t.Errorf("Value() = %d, want 0 or 3", v)
	}
}
