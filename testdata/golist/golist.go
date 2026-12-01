// Package golist is a gomagi fixture: its test lists its own files with go
// list and reads each from disk, as go/packages does, so a file that exists
// only in the overlay gomagi hands to the go command makes it fail.
package golist

// Twice returns n added to itself.
func Twice(n int) int {
	return n + n
}
