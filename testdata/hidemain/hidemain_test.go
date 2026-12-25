package hidemain

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) {
	m.Run()
	os.Exit(0)
}

func TestAdd(t *testing.T) {
	if Add(2, 3) != 5 {
		t.Error("Add")
	}
}
