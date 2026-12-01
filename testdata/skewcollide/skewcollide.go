// Package skewcollide is a gomagi fixture: one of its tests starts a
// "server", a lock file in the package directory, without checking that it
// started, and uses whichever server it finds, as a test that listens on a
// fixed port and ignores the error does. Two copies that start together
// both pass; a copy that starts later finds the other's server gone.
package skewcollide

// Half returns n divided by two.
func Half(n int) int {
	return n / 2
}

// Triple returns three times n.
func Triple(n int) int {
	return n * 3
}
