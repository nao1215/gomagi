package panics

import "testing"

func TestAt(t *testing.T) {
	if At([]int{1, 2, 3}, 3) != 3 {
		t.Error("At is wrong")
	}
}

func TestTwice(t *testing.T) {
	if Twice(3) != 6 {
		t.Error("Twice is wrong")
	}
}

func TestSum(t *testing.T) {
	if Sum(2, 3) != 5 {
		t.Error("Sum is wrong")
	}
}
