package flows

import (
	"errors"
	"slices"
	"testing"
)

func TestDefaults(t *testing.T) {
	// Retries is left unchecked on purpose.
	if got := Defaults(); got.Name != "main" {
		t.Errorf("Defaults().Name = %q", got.Name)
	}
}

func TestLookup(t *testing.T) {
	if i, err := Lookup([]string{"a", "b"}, "b"); err != nil || i != 1 {
		t.Errorf("Lookup(b) = %d, %v", i, err)
	}
	if _, err := Lookup([]string{"a"}, "z"); !errors.Is(err, ErrMissing) {
		t.Errorf("Lookup(z) = %v, want ErrMissing", err)
	}
}

func TestTotal(t *testing.T) {
	if got := Total([]int{1, 2, 3}); got != 6 {
		t.Errorf("Total = %d, want 6", got)
	}
}

func TestSafe(t *testing.T) {
	if got := Safe(func() { panic("boom") }); got != "boom" {
		t.Errorf("Safe = %v, want boom", got)
	}
}

func TestPoll(t *testing.T) {
	ch := make(chan int, 1)
	ch <- 7
	if got := Poll(ch); got != 7 {
		t.Errorf("Poll = %d, want 7", got)
	}
	if got := Poll(ch); got != -1 {
		t.Errorf("Poll on an empty channel = %d, want -1", got)
	}
}

func TestCountdown(t *testing.T) {
	if got := Countdown(3); !slices.Equal(got, []int{3, 2, 1}) {
		t.Errorf("Countdown(3) = %v", got)
	}
}

func TestRetrying(t *testing.T) {
	if !Retrying(Config{Retries: 1}) || Retrying(Config{Retries: 1, Off: true}) {
		t.Error("Retrying does not follow Off")
	}
}
