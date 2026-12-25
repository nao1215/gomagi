// Package selfcollide is a gomagi fixture: its only test holds a lock file
// in the package directory, as a test that listens on a fixed port holds the
// port, so two processes of that same test collide while each passes alone.
package selfcollide

// Cap returns n, or 100 when n is above 100.
func Cap(n int) int {
	if n > 100 {
		return 100
	}
	return n
}

// Same returns n through operators whose mutants change nothing for the
// value the test passes, so they live.
func Same(n int) int {
	return n*one + zero - zero
}

// one and zero are variables, so that no mutant of Same is the same
// program for every value they may hold, and gomagi makes each.
var one, zero = 1, 0
