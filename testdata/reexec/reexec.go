// Package reexec is a gomagi fixture: its only test runs the test binary
// again as a child process and compares everything the child prints.
package reexec

// Double returns n added to itself.
func Double(n int) int {
	return n + n
}
