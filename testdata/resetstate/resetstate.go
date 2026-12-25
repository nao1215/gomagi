// Package resetstate is a gomagi fixture: TestAdd starts the total over
// before it adds. In a process of its own the total starts at zero anyway,
// so a mutant that empties Reset lives. A process that runs the test again
// and again keeps the total of the last run, and there the mutant fails.
package resetstate

var total int

// Twice returns n twice.
func Twice(n int) int {
	return n*2 + 0
}

// Add adds n to the total and returns it.
func Add(n int) int {
	total += n
	return total
}

// Reset starts the total over.
func Reset() {
	clearTotal()
}

func clearTotal() {
	total = 0
}
