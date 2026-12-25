package gotoloop

import "testing"

func TestSumOdd(t *testing.T) {
	for n, want := range map[int]int{0: 0, 1: 0, 2: 1, 6: 9} {
		if got := SumOdd(n); got != want {
			t.Errorf("SumOdd(%d) = %d, want %d", n, got, want)
		}
	}
}

func TestSteps(t *testing.T) {
	if got := Steps(3_000_000); got != 3_000_000 {
		t.Errorf("Steps = %d", got)
	}
}

// TestLabelsRunOften comes to both labels two million times, more than the
// lowest count that stops a loop as endless.
func TestLabelsRunOften(t *testing.T) {
	sum := 0
	for range 2_000_000 {
		Add(0)
		sum += Half(1)
	}
	if total != 0 || sum != 2_000_000 {
		t.Errorf("total = %d, sum = %d", total, sum)
	}
}
