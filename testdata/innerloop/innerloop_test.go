package innerloop

import "testing"

func TestBytes(t *testing.T) {
	if got := Bytes(8); got != 5 {
		t.Errorf("Bytes(8) = %d, want 5", got)
	}
}

func TestHalf(t *testing.T) {
	if got := Half(8); got != 4 {
		t.Errorf("Half(8) = %d, want 4", got)
	}
	if got := Half(-3); got != -3 {
		t.Errorf("Half(-3) = %d, want -3", got)
	}
}
