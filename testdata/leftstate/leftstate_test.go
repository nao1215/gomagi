package leftstate

import "testing"

var seen []int

func TestBoth(t *testing.T) {
	n := len(seen)
	seen = append(seen, n)
	if got := Add(7, n); got != 7+n {
		t.Errorf("Add(7, %d) = %d, want %d", n, got, 7+n)
	}
	if got := Sub(7, n); got != 7-n {
		t.Errorf("Sub(7, %d) = %d, want %d", n, got, 7-n)
	}
}
