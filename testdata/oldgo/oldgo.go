// +build !gomagi_never

// Package oldgo is a gomagi fixture: its go.mod declares go 1.16, before
// generics, and its source still carries an old +build line, which the
// rewritten file must keep.
package oldgo

// Max returns the larger of a and b.
func Max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
