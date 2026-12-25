// Package subsetfail is a gomagi fixture: TestA and TestC fail together
// without any mutant, though each passes alone and the whole suite passes,
// since TestB sets the state TestC needs between them. A run of only the
// tests that cover Same must not take that failure for a kill.
package subsetfail

var mark int

// zero is a variable, so that gomagi makes the mutant of Same.
var zero int

// Same returns n; its mutant, n - zero, changes nothing.
func Same(n int) int {
	return n + zero
}

// Mark stores m.
func Mark(m int) { mark = m }

// Marked returns what Mark stored last.
func Marked() int { return mark }
