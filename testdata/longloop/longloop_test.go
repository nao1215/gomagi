package longloop

import "testing"

func TestAny(t *testing.T) {
	if got := Any(3_000_000); got != 1 {
		t.Fatalf("Any(3000000) = %d, want 1", got)
	}
}
