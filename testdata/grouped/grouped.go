// Package grouped is a gomagi fixture: the mutants of Store live through
// the test that covers them and die in a later test that reads what Store
// left, while the mutants of A, B, C and D live through every test, so a
// group of all five fails the whole suite and splits, and whichever half
// leaves Store out passes.
package grouped

var last int

// Store keeps twice n for Load.
func Store(n int) { last = n * 2 }

// Load returns what Store kept.
func Load() int { return last }

// A returns n plus one.
func A(n int) int { return n + 1 }

// B returns n minus one.
func B(n int) int { return n - 1 }

// C returns n plus two.
func C(n int) int { return n + 2 }

// D returns n minus two.
func D(n int) int { return n - 2 }
