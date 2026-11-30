// Package together is a gomagi fixture: one of its tests passes only after
// another test of the package has run.
package together

var ready bool

// Prepare must run before Value.
func Prepare() { ready = true }

// Value returns n + 1 once Prepare ran, and 0 before.
func Value(n int) int {
	if !ready {
		return 0
	}
	return n + 1
}
