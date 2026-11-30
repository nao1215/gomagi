// Package dependent is a gomagi fixture: TestAfterPrepare passes only after
// TestPrepare ran in the same process, and neither checks Half, so the
// mutant of Half lives against the whole suite.
package dependent

var ready bool

// Prepare marks the package ready.
func Prepare() { ready = true }

// Ready reports whether Prepare ran.
func Ready() bool { return ready }

// Half returns n divided by two.
func Half(n int) int { return n / 2 }
