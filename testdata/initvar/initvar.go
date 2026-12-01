// Package initvar is a gomagi fixture: its package variables are computed
// when the package initializes, which a coverage profile does not record.
package initvar

// Total is computed once, before any test runs.
var Total = 1 + 2

// Double is a function value; its body runs only when it is called.
var Double = func(n int) int { return n * 2 }
