// Package calc lives in a module nested in the outer one, with its own
// go.mod.
package calc

// Add returns a + b.
func Add(a, b int) int { return a + b }
