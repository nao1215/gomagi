package warm

import (
	"testing"
	"time"
)

func TestA(t *testing.T) { F(0) }

// TestB is the slow test of the suite and the only one that checks the
// first call, which in the suite TestA has already made.
func TestB(t *testing.T) {
	time.Sleep(300 * time.Millisecond)
	if F(1) != 2 {
		t.Fail()
	}
}
