// Package verifydiff is a gomagi fixture: its test fails whenever it runs
// from the directory of a worker, where gomagi puts the mutants it compiles
// one at a time, so --verify sees the shared binary and a separate build
// disagree on every mutant, as a rewriting bug would make them.
package verifydiff

// Half returns n divided by two.
func Half(n int) int {
	return n / 2
}
