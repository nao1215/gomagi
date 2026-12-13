package noisy

import (
	"fmt"
	"strings"
	"testing"
)

func TestAdd(t *testing.T) {
	fmt.Print(strings.Repeat("noise\n", 2<<20/6))
	if Add(2, 3) != 5 {
		t.Error("Add is wrong")
	}
}
