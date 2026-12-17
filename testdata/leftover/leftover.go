// Package leftover is a gomagi fixture: its test saves a file into the
// package directory and leaves it there, as a test of an upload handler
// that saves into the current directory does.
package leftover

// Double returns n twice.
func Double(n int) int {
	return n * 2
}
