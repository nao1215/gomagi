// Package state is a gomagi fixture: TestRead passes alone and after
// TestSet, but fails when TestSet leaves a wrong value, so only a whole-suite
// run in order detects a mutant of Set.
package state

var value int

// Set stores three.
func Set() { value = 2 + 1 }

// Value returns what Set stored, 0 before.
func Value() int { return value }
