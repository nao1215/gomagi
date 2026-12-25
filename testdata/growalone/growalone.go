// Package growalone is a gomagi fixture: step is a constant expression, so
// its mutant is compiled on its own, and with 1 - 1 the loop of Evens
// appends without end.
package growalone

const step = 1 + 1

// Evens returns the even numbers below 8.
func Evens() []int {
	var out []int
	for i := 0; i != 8; i += step {
		out = append(out, i)
	}
	return out
}
