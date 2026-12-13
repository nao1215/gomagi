// Package noisy has a test that prints more than a megabyte before it
// checks anything, so the line that names it as failing comes after the
// part of the output gomagi keeps.
package noisy

// Add returns a plus b.
func Add(a, b int) int {
	return a + b
}
