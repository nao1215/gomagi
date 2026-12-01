// Package partcollide is a gomagi fixture: one of its tests holds a lock
// file in the package directory, as a test that listens on a fixed port
// holds the port, and the other test holds nothing, so only the runs that
// include the first one collide.
package partcollide

// Cap returns n, or 100 when n is above 100.
func Cap(n int) int {
	if n > 100 {
		return 100
	}
	return n
}

// Double returns twice n.
func Double(n int) int {
	return n * 2
}
