package subsetfail

import "testing"

func TestA(t *testing.T) {
	Mark(Same(1))
}

func TestB(t *testing.T) {
	Mark(2)
}

func TestC(t *testing.T) {
	if Marked() == 1 {
		t.Fatal("TestA ran without TestB after it")
	}
	if Same(3) != 3 {
		t.Error("Same(3) is not 3")
	}
}
