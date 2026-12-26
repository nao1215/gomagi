package calc

import (
	"slices"
	"testing"
	"time"
)

func TestClamp(t *testing.T) {
	t.Parallel()
	// The boundary mutant of v < lo lives whatever the cases with lo below
	// hi: at v == lo Clamp returns lo, which is v. gomagi makes none at hi.
	cases := []struct{ v, want int }{{-5, 0}, {5, 5}, {50, 10}}
	for _, c := range cases {
		if got := Clamp(c.v, 0, 10); got != c.want {
			t.Errorf("Clamp(%d) = %d, want %d", c.v, got, c.want)
		}
	}
}

func TestSum(t *testing.T) {
	t.Parallel()
	if got := Sum([]int{1, 2, 3}); got != 6 {
		t.Errorf("Sum = %d, want 6", got)
	}
}

func TestMean(t *testing.T) {
	t.Parallel()
	if got := Mean([]float64{2, 4}); got != 3 {
		t.Errorf("Mean = %v, want 3", got)
	}
	if got := Mean(nil); got != 0 {
		t.Errorf("Mean(nil) = %v, want 0", got)
	}
}

func TestSign(t *testing.T) {
	t.Parallel()
	for v, want := range map[int]int{-3: -1, 0: 0, 3: 1} {
		if got := Sign(v); got != want {
			t.Errorf("Sign(%d) = %d, want %d", v, got, want)
		}
	}
}

func TestTimeout(t *testing.T) {
	t.Parallel()
	if got := Timeout(3); got != 6*time.Second {
		t.Errorf("Timeout(3) = %v, want 6s", got)
	}
}

func TestOdd(t *testing.T) {
	t.Parallel()
	if !Odd(3) || Odd(4) {
		t.Error("Odd is wrong")
	}
}

func TestNegate(t *testing.T) {
	t.Parallel()
	if got := Negate(2); got != -2 {
		t.Errorf("Negate(2) = %d, want -2", got)
	}
}

func TestCountdown(t *testing.T) {
	t.Parallel()
	if got := Countdown(3); !slices.Equal(got, []int{3, 2, 1}) {
		t.Errorf("Countdown(3) = %v", got)
	}
}

func TestLimit(t *testing.T) {
	t.Parallel()
	if Limit != 100 {
		t.Errorf("Limit = %d, want 100", Limit)
	}
}
