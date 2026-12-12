package assignments

import "testing"

// The total and the number of resets are never read, so removing their
// assignments lives.
func TestCounter(t *testing.T) {
	c := NewCounter()
	c.Hit("a")
	c.Hit("a")
	if got := c.Hits("a"); got != 2 {
		t.Errorf("Hits = %d, want 2", got)
	}
	c.Reset()
	if got := c.Hits("a"); got != 0 {
		t.Errorf("Hits after Reset = %d, want 0", got)
	}
}

func TestCountdown(t *testing.T) {
	if got := Countdown(3); got != 3 {
		t.Errorf("Countdown(3) = %d, want 3", got)
	}
}
