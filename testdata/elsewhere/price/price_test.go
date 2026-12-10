package price

import (
	"os"
	"testing"
)

// TestAudit reaches no code of limit, yet fails whenever a mutant is
// switched on: it stands for a slow or flaky test that a survivor of limit
// should not run, since it cannot reach it.
func TestAudit(t *testing.T) {
	if os.Getenv("GOMAGI_ACTIVE") != "" {
		t.Error("a mutant is switched on")
	}
}

func TestDiscount(t *testing.T) {
	for _, c := range []struct{ price, off, want int }{{10, 3, 7}, {10, 10, 0}, {10, 15, 0}} {
		if got := Discount(c.price, c.off); got != c.want {
			t.Errorf("Discount(%d, %d) = %d, want %d", c.price, c.off, got, c.want)
		}
	}
}
