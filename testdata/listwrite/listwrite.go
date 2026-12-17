// Package listwrite is a fixture whose test binary writes a Go file into
// the package directory and fails before it lists or runs a test.
package listwrite

// Double returns n times two.
func Double(n int) int {
	return n * 2
}
