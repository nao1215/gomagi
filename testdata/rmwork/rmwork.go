// Package rmwork is a gomagi fixture: one of its mutants makes the test
// remove a directory two levels above the one it made, which under gomagi is
// a directory gomagi made for the run.
package rmwork

import "path/filepath"

// Scratch returns the directory a test cleans up: dir itself, or its
// grandparent when n is not positive.
func Scratch(dir string, n int) string {
	if n > 0 {
		return dir
	}
	return filepath.Dir(filepath.Dir(dir))
}
