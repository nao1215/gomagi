package latesuite

import (
	"testing"
	"time"
)

func TestQuick(t *testing.T) {
	Quick(1)
}

// TestSlow covers Slow alone, so its mutant waits for this test before the
// whole suite runs for it.
func TestSlow(t *testing.T) {
	time.Sleep(600 * time.Millisecond)
	Slow(1)
}

// TestIdle makes the suite take more than twice as long as TestSlow, so
// gomagi runs TestSlow before the suite and not as a part of it.
func TestIdle(t *testing.T) {
	time.Sleep(900 * time.Millisecond)
}
