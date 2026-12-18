package ops

import "testing"

func TestBoth(t *testing.T) {
	t.Parallel()
	if !Both(true, true) || Both(true, false) {
		t.Error("Both is wrong")
	}
}

func TestEither(t *testing.T) {
	t.Parallel()
	if !Either(false, true) || Either(false, false) {
		t.Error("Either is wrong")
	}
}

func TestFirstNegative(t *testing.T) {
	t.Parallel()
	if got := FirstNegative([]int{3, -1, -2}); got != 1 {
		t.Errorf("FirstNegative = %d, want 1", got)
	}
}

func TestSumPositive(t *testing.T) {
	t.Parallel()
	if got := SumPositive([]int{2, -5, 3}); got != 5 {
		t.Errorf("SumPositive = %d, want 5", got)
	}
}

func TestScale(t *testing.T) {
	t.Parallel()
	if got := Scale(3, 4); got != 6 {
		t.Errorf("Scale = %d, want 6", got)
	}
}

func TestJoin(t *testing.T) {
	t.Parallel()
	if got := Join("go", "magi"); got != "gomagi" {
		t.Errorf("Join = %q", got)
	}
}

func TestGrant(t *testing.T) {
	t.Parallel()
	if got := Grant(Read|Exec, Write, Exec); got != Read|Write {
		t.Errorf("Grant = %b", got)
	}
}

func TestMask(t *testing.T) {
	t.Parallel()
	if got := Mask(0xff, 4); got != 0x0f {
		t.Errorf("Mask = %#x", got)
	}
}

func TestShift(t *testing.T) {
	t.Parallel()
	if got := Shift(1, 3); got != 8 {
		t.Errorf("Shift = %d", got)
	}
}

func TestMean(t *testing.T) {
	t.Parallel()
	if got := Mean(1.0, 2.0); got != 1.5 {
		t.Errorf("Mean(1, 2) = %v, want 1.5", got)
	}
	if got := Mean(3, 5); got != 4 {
		t.Errorf("Mean(3, 5) = %v, want 4", got)
	}
}

func TestStep(t *testing.T) {
	t.Parallel()
	if got := Step(6, 4); got != 10 {
		t.Errorf("Step(6, 4) = %d, want 10", got)
	}
}
