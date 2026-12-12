package blocks

import "testing"

func TestSum(t *testing.T) {
	if got := Sum([]int{1, 2, 3}); got != 6 {
		t.Errorf("Sum = %d, want 6", got)
	}
}

func TestHalvings(t *testing.T) {
	if got := Halvings(8); got != 3 {
		t.Errorf("Halvings(8) = %d, want 3", got)
	}
}

// Only the flag is checked, and the fallback is set before the select, so
// emptying the default clause lives.
func TestPoll(t *testing.T) {
	ch := make(chan int, 1)
	if _, ok := Poll(ch, 7); ok {
		t.Error("Poll of an empty channel reported a value")
	}
	ch <- 4
	if v, ok := Poll(ch, 7); v != 4 || !ok {
		t.Errorf("Poll = %d, %v, want 4, true", v, ok)
	}
}
