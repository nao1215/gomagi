// Package apartstate is a gomagi fixture: TestStore keeps what Zero
// returns, and TestOpen, which holds a lock file in the package directory
// and so collides with copies of itself, checks what was kept. Only a run
// that has both tests in one process sees a mutant of Zero.
package apartstate

var kept int

// Zero returns zero.
func Zero(n int) int {
	return n - n
}

// Keep stores v.
func Keep(v int) { kept = v }

// Kept returns what Keep stored last.
func Kept() int { return kept }
