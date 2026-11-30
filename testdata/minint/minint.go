// Package minint is a gomagi fixture: the only mutant of the negated
// minimum int64 overflows and does not compile.
package minint

var low int64 = -9223372036854775808

// Low returns the smallest int64.
func Low() int64 { return low }
