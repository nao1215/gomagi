package engine

import "testing"

// TestGoflagsValueKeepsTheOverride: an empty GOFLAGS would bring back the
// flags that go env -w stored.
func TestGoflagsValueKeepsTheOverride(t *testing.T) {
	t.Parallel()
	if got := goflagsValue(""); got != " " {
		t.Errorf("goflagsValue of no flags = %q, want a space", got)
	}
	if got := goflagsValue("-tags=a"); got != "-tags=a" {
		t.Errorf("goflagsValue = %q", got)
	}
}
