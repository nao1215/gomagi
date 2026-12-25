// Package apartsuite is a gomagi fixture: one of its tests holds a lock
// file, so its runs go one at a time, and the other test writes down each
// mutant it runs with.
package apartsuite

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
