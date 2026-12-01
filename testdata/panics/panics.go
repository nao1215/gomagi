// Package panics has a mutant that makes its test panic: i-1 turned into
// i+1 indexes past the end of the slice.
package panics

// At returns the i-th element of xs, counting from 1.
func At(xs []int, i int) int {
	return xs[i-1]
}

// Twice returns n doubled.
func Twice(n int) int {
	return n * 2
}

// Sum returns a plus b.
func Sum(a, b int) int {
	return a + b
}
