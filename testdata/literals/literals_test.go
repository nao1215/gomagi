package literals

import "testing"

// No name is near the limit of 8 bytes.
func TestValid(t *testing.T) {
	if !Valid("ann") {
		t.Error(`Valid("ann") = false`)
	}
	if Valid("") {
		t.Error(`Valid("") = true`)
	}
}

func TestFee(t *testing.T) {
	if got := Fee(10000); got != 330 {
		t.Errorf("Fee(10000) = %d, want 330", got)
	}
}
