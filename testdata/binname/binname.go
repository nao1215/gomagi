// Package binname is a gomagi fixture: its test reads the name of the test
// binary, as spf13/cobra does to tell whether it runs under go test, and
// fails unless the binary carries the name go test gives it.
package binname

// Inc returns n plus one.
func Inc(n int) int { return n + 1 }
