// Package afteronly is a gomagi fixture: Half runs only in TestHalf, which
// fails when run alone because it needs what TestOpen sets up first.
package afteronly

var open bool

// Open makes the package ready.
func Open() { open = true }

// Ready reports whether Open ran.
func Ready() bool { return open }

// Half returns n divided by two.
func Half(n int) int {
	return n / 2
}
