// Package warm has a function whose first call differs from the others.
package warm

var warm bool

// F doubles x on its first call and adds one to it afterwards.
func F(x int) int {
	if warm {
		return x + 1
	}
	warm = true
	return x * 2
}
