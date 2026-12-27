// Package ownenv has a function whose mutant only a process started with
// an environment of its own tells apart.
package ownenv

// Double returns n twice.
func Double(n int) int {
	return n * 2
}
