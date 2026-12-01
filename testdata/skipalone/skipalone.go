// Package skipalone is a gomagi fixture: TestUse skips unless TestPrepare
// ran before it in the same process, so run alone it reaches nothing,
// though the whole suite runs and checks Triple.
package skipalone

var ready bool

// Prepare marks the package ready.
func Prepare() { ready = true }

// Ready reports whether Prepare ran.
func Ready() bool { return ready }

// Triple returns three times n.
func Triple(n int) int {
	return n * 3
}
