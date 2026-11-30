// Package collide is a gomagi fixture: its tests hold a file in the package
// directory while they run, so two test processes of the package collide
// the way tests that start one Tor instance or write one fixed path do.
package collide

// Clamp returns n, or 10 when n is larger.
func Clamp(n int) int {
	if n > 10 {
		return 10
	}
	return n
}
