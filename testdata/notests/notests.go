// Package notests is a gomagi fixture: a package with mutants and no test
// files.
package notests

// Double returns n added to itself.
func Double(n int) int {
	return n + n
}
