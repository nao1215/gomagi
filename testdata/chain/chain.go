// Package chain is a gomagi fixture: chains of operators whose mutants a
// bare token swap would parse with another grouping.
package chain

// Upper reports whether s starts with an ASCII capital letter.
func Upper(s string) bool {
	return len(s) > 0 && s[0] >= 'A' && s[0] <= 'Z'
}

// Any reports whether any of a, b or c holds.
func Any(a, b, c bool) bool {
	return a || b || c
}

// Mix returns x + y*z - x.
func Mix(x, y, z int) int {
	return x + y*z - x
}

// All reports whether a, b and c all hold.
func All(a, b, c bool) bool {
	return a && b && c
}
