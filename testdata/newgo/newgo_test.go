package newgo

import (
	"strconv"
	"testing"
)

func TestMap(t *testing.T) {
	if got := (Box{n: 3}).Map[string](strconv.Itoa); got != "6" {
		t.Fatalf("Map = %q, want 6", got)
	}
}
