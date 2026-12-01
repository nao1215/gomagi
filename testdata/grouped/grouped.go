// Package grouped is a gomagi fixture: the mutants of Store live through
// the test that covers them and die in a later test that reads what Store
// left, while the mutants of A and B live through every test, so a group of
// all three fails the whole suite and splits.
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
