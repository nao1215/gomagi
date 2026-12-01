package cancel

import (
	"testing"
	"time"
)

func TestStore(t *testing.T) {
	Store(5)
}

// TestLoad passes alone, before any Store, as long as Load reads last as
// one apart; after TestStore it needs the 5 that TestStore kept.
func TestLoad(t *testing.T) {
	if v := Load(); v != -1 && v != 1 && v != 5 {
		t.Errorf("Load() = %d, want 5", v)
	}
}

// TestSlow takes a second, so the whole suite is slow enough for mutants to
// run it in groups.
func TestSlow(t *testing.T) {
	time.Sleep(time.Second)
}
