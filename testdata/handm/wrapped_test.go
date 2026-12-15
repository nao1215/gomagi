//go:build wrapped

package handm

import "testing"

// runTests runs the tests the way a package that needs a loop of its own
// around them does, such as one that opens a window first.
func runTests(m *testing.M) int {
	done := make(chan int)
	go func() { done <- m.Run() }()
	return <-done
}
