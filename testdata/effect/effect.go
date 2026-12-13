// Package effect is a gomagi fixture with two survivors that live for
// different reasons: no test calls Clamp with 10, so the boundary mutant
// of its comparison never gives another value, and no test checks what
// Tally counts, so its mutant gives another value that nothing reads.
package effect

// Clamp returns n, or 10 for a greater n.
func Clamp(n int) int {
	if n > 10 {
		return 10
	}
	return n
}

var count int

// Tally adds n to a count no test reads.
func Tally(n int) { count = count + n }
