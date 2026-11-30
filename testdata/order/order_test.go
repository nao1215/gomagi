package order

import (
	"testing"
	"time"
)

func TestSlow(t *testing.T) {
	time.Sleep(300 * time.Millisecond)
	if Double(3) != 6 {
		t.Error("Double(3) is not 6")
	}
}

func TestFast(t *testing.T) {
	if Double(2) != 4 {
		t.Error("Double(2) is not 4")
	}
}
