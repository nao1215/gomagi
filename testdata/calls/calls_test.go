package calls

import (
	"context"
	"errors"
	"testing"
)

func TestSign(t *testing.T) {
	if Sign(-1) != "negative" || Sign(1) != "positive" {
		t.Error("Sign")
	}
}

func TestEven(t *testing.T) {
	if !Even(2) || Even(3) {
		t.Error("Even")
	}
}

func TestCheck(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Check(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Check = %v, want context.Canceled", err)
	}
}

func TestSumUntilZero(t *testing.T) {
	if got := SumUntilZero([]int{1, 0, 5}); got != 1 {
		t.Errorf("SumUntilZero(1, 0, 5) = %d, want 1", got)
	}
	if got := SumUntilZero([]int{1, -2, 3}); got != 4 {
		t.Errorf("SumUntilZero(1, -2, 3) = %d, want 4", got)
	}
}

func TestCap(t *testing.T) {
	if Cap(5, 3) != 3 || Cap(1, 3) != 1 {
		t.Error("Cap")
	}
}

func TestNonNegative(t *testing.T) {
	if NonNegative(-1) != 0 || NonNegative(2) != 2 {
		t.Error("NonNegative")
	}
}

func TestIsGo(t *testing.T) {
	if !IsGo("main.go") || IsGo("main.go.txt") {
		t.Error("IsGo")
	}
}

func TestDown(t *testing.T) {
	if Down(1.5) != 1 {
		t.Error("Down")
	}
}

func TestSent(t *testing.T) {
	if Sent() {
		t.Error("Sent with no receiver")
	}
}

func TestEvens(t *testing.T) {
	if got := Evens([]int{1, 3}); got != nil {
		t.Errorf("Evens(1, 3) = %#v, want nil", got)
	}
	if got := Evens([]int{1, 2}); len(got) != 1 || got[0] != 2 {
		t.Errorf("Evens(1, 2) = %v", got)
	}
}

func TestBytes(t *testing.T) {
	if got := Bytes(addr{1}); len(got) != 1 {
		t.Errorf("Bytes = %v", got)
	}
}

func TestContexts(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	got := Contexts(ctx)
	if len(got) != 1 || got[0].Err() == nil {
		t.Errorf("Contexts = %v, want the canceled context", got)
	}
}

func TestLowest(t *testing.T) {
	if got := Lowest(); got != 1 {
		t.Errorf("Lowest = %d, want 1", got)
	}
}

func TestCheckInner(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := CheckInner(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("CheckInner = %v, want context.Canceled", err)
	}
}
