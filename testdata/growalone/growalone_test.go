package growalone

import (
	"slices"
	"testing"
)

func TestEvens(t *testing.T) {
	if got := Evens(); !slices.Equal(got, []int{0, 2, 4, 6}) {
		t.Errorf("Evens() = %v", got)
	}
}
