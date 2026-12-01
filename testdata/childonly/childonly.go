// Package childonly is a gomagi fixture: Triple runs only in a child process
// the test starts from its own binary, so the coverage of the test process
// alone never shows it.
package childonly

// Triple returns three times n.
func Triple(n int) int {
	return n * 3
}
