// Package subsetfail is a gomagi fixture: TestA and TestC fail together
// without any mutant, though each passes alone and the whole suite passes,
// since TestB sets the state TestC needs between them. A run of only the
// tests that cover Same must not take that failure for a kill.
package subsetfail

var mark int

// Same returns n; its mutant, n - 0, is equivalent.
func Same(n int) int {
	return n + 0
}

// Mark stores m.
func Mark(m int) { mark = m }

// Marked returns what Mark stored last.
func Marked() int { return mark }
