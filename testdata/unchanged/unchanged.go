// Package unchanged is a gomagi fixture: no test calls Clamp with 10, so
// the boundary mutant of its comparison never gives another value and
// lives without a run of the whole suite, while the mutant of Store gives
// another value, lives through the test that covers it and dies in the
// whole suite, in a later test that reads what Store left.
package unchanged

// Clamp returns n, or 10 for a greater n.
func Clamp(n int) int {
	if n > 10 {
		return 10
	}
	return n
}

var last int

// Store keeps twice n for Load.
func Store(n int) { last = n * 2 }

// Load returns what Store kept.
func Load() int { return last }
