// Package latesuite is a gomagi fixture: no test checks a result, so both
// mutants live, and the one of Slow takes longer to decide.
package latesuite

// Quick returns n and one more.
func Quick(n int) int {
	return n + 1
}

// Slow returns n and two more.
func Slow(n int) int {
	return n + 2
}
