package secondcall

import "testing"

func TestA(t *testing.T) {
	if Value() != 3 {
		t.Fail()
	}
}

func TestB(t *testing.T) {
	if Value() != 3 {
		t.Fail()
	}
}
