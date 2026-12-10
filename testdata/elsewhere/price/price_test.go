package price

import "testing"

func TestDiscount(t *testing.T) {
	for _, c := range []struct{ price, off, want int }{{10, 3, 7}, {10, 10, 0}, {10, 15, 0}} {
		if got := Discount(c.price, c.off); got != c.want {
			t.Errorf("Discount(%d, %d) = %d, want %d", c.price, c.off, got, c.want)
		}
	}
}
