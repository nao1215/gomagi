// Package limit is a gomagi fixture: its own test lets mutants live that
// the tests of the package importing it kill.
package limit

// Sum returns a added to b. Its own test adds zeros, which a subtraction
// gives too.
func Sum(a, b int) int {
	return a + b
}

// Floor returns n, or min when n is less. No test of this package reaches
// it.
func Floor(n, min int) int {
	if m := min; n < m {
		return m
	}
	return n
}
