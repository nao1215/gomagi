package effect

import "testing"

func TestClamp(t *testing.T) {
	if Clamp(3) != 3 || Clamp(20) != 10 {
		t.Error("Clamp does not clamp")
	}
}

func TestTally(t *testing.T) {
	Tally(2)
}
