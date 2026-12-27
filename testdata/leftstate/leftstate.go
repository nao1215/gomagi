// Package leftstate is a gomagi fixture: its test keeps in a package
// variable how many times it ran, and calls Add and Sub with that count. On
// its first run in a process the count is zero, where a + b and a - b are
// equal, so both mutants live under go test. A process that runs the test
// again and again reaches a count of one, and there both mutants fail.
package leftstate

// Add returns a plus b.
func Add(a, b int) int {
	return a + b
}

// Sub returns a minus b.
func Sub(a, b int) int {
	return a - b
}
