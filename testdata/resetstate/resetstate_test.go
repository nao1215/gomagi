package resetstate

import "testing"

func TestTwice(t *testing.T) {
	if got := Twice(2); got != 4 {
		t.Errorf("Twice(2) = %d, want 4", got)
	}
}

func TestAdd(t *testing.T) {
	Reset()
	if got := Add(3); got != 3 {
		t.Errorf("Add(3) = %d, want 3", got)
	}
}
