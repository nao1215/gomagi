// Package blocks is a gomagi fixture for REMOVE_BLOCKS: a block a test
// enters without checking what it does, and one no test enters.
package blocks

import "errors"

// Clamp limits n to the range from lo to hi.
func Clamp(n, lo, hi int) int {
	if n < lo {
		n = lo
	}
	if n > hi {
		n = hi
	}
	return n
}

// Positive returns n, or an error when n is negative.
func Positive(n int) (int, error) {
	if n < 0 {
		return 0, errors.New("negative")
	}
	return n, nil
}
