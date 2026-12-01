package gate

import "testing"

func TestAllowed(t *testing.T) {
	if !Allowed(1) {
		t.Error("Allowed(1) is false")
	}
}
