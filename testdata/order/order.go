// Package order is a gomagi fixture: a slow test and a fast test both kill
// the one mutant of Double, and the slow test is declared first.
package order

// Double returns n added to itself.
func Double(n int) int {
	return n + n
}
