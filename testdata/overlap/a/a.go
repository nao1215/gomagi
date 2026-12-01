// Package a doubles. Its test and the test of package c take the same lock
// file, so their runs collide across packages.
package a

// Double returns n times two.
func Double(n int) int {
	return n * 2
}
