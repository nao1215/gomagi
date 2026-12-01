package b

import "testing"

func TestClamp(t *testing.T) {
	if Clamp(-1, 0, 9) != 0 || Clamp(10, 0, 9) != 9 || Clamp(5, 0, 9) != 5 {
		t.Error("Clamp is wrong")
	}
}

func TestSum(t *testing.T) {
	if Sum([]int{1, 2, 3}) != 6 {
		t.Error("Sum is wrong")
	}
}
