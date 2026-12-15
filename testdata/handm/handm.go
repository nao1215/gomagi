// Package handm is a gomagi fixture: its TestMain hands m to a function of
// the tests that takes *testing.M, which the value gomagi puts in place of m
// to serve runs is not.
package handm

// Positive reports whether n is above zero.
func Positive(n int) bool {
	return n > 0
}
