// Package longloop is a gomagi fixture: one call loops three million times,
// so the condition and the post statement of its for loop run far more often
// than the statement that starts the loop.
package longloop

// Any returns 1 when n > 0, by looping n times.
func Any(n int) int {
	s := 0
	for i := 0; i < n; i++ {
		s |= 1
	}
	return s
}
