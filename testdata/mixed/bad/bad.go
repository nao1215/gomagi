// Package bad has a test that fails without any mutant, so gomagi cannot
// tell a kill from the failure it already has.
package bad

// Half returns v divided by two.
func Half(v int) int {
	return v / 2
}
