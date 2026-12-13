// Package initserve computes a value while it initializes with the method
// its test calls again: with the mutant of that method active from the
// start, both give the same value, and the mutant lives.
package initserve

// Adder adds two numbers.
type Adder interface{ Add(a, b int) int }

// Plain is the Adder the package uses.
type Plain struct{}

// Add returns a plus b.
func (Plain) Add(a, b int) int { return a + b }

var via Adder = Plain{}

// Sum is computed as the package initializes.
var Sum = via.Add(2, 3)
