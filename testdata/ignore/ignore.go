// Package ignore is a gomagi fixture: one line and one function carry the
// //gomagi:ignore directive, so only Add is mutated.
package ignore

// Add returns a + b.
func Add(a, b int) int { return a + b }

// Sub returns a - b.
func Sub(a, b int) int {
	return a - b //gomagi:ignore
}

// Debug is left out whole; it only formats a message.
//
//gomagi:ignore
func Debug(n int) bool { return n > 0 && n < 10 }
