package chain

import "testing"

func TestUpper(t *testing.T) {
	for s, want := range map[string]bool{"": false, "A": true, "a": false, "@": false, "[": false} {
		if got := Upper(s); got != want {
			t.Errorf("Upper(%q) = %t, want %t", s, got, want)
		}
	}
}

func TestAny(t *testing.T) {
	if Any(false, false, false) || !Any(false, false, true) {
		t.Error("Any is wrong")
	}
}

func TestMix(t *testing.T) {
	if Mix(2, 3, 4) != 12 {
		t.Error("Mix(2, 3, 4) is not 12")
	}
}

// TestAll lets the mutant (a || b) && c live, while a || (b && c), the
// grouping a bare token swap gives, fails it.
func TestAll(t *testing.T) {
	if !All(true, true, true) || All(true, false, false) {
		t.Error("All is wrong")
	}
}
