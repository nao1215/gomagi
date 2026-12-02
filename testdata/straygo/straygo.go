// Package straygo is a gomagi fixture: one of its mutants makes the test
// write another package's Go file into the package directory, which breaks
// every later build of the package unless gomagi moves it away.
package straygo

import "os"

// Dir returns where a test writes: the temporary directory, or the current
// directory when n is not positive.
func Dir(n int) string {
	if n > 0 {
		return os.TempDir()
	}
	return "."
}

// Add returns a plus b.
func Add(a, b int) int { return a + b }

// Sub returns a minus b.
func Sub(a, b int) int { return a - b }
