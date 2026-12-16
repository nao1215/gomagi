package conditions

import "testing"

// No case locks the item, so the check of locked is never tested.
func TestAllowed(t *testing.T) {
	cases := []struct {
		admin, owner, locked, want bool
	}{
		{admin: true, want: true},
		{owner: true, want: true},
		{want: false},
	}
	for _, c := range cases {
		if got := Allowed(c.admin, c.owner, c.locked); got != c.want {
			t.Errorf("Allowed(%v, %v, %v) = %v, want %v", c.admin, c.owner, c.locked, got, c.want)
		}
	}
}

func TestPositive(t *testing.T) {
	if got := Positive([]int{3, 0, 2}); got != 2 {
		t.Errorf("Positive = %d, want 2", got)
	}
}
