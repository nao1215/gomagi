// Package litter is a gomagi fixture: one of its mutants makes the test
// write a file into the package directory instead of the temporary one.
package litter

import "os"

// Dir returns where a test writes: the temporary directory, or the current
// directory when n is not positive.
func Dir(n int) string {
	if n > 0 {
		return os.TempDir()
	}
	return "."
}
