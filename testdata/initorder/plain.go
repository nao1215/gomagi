package initorder

// Adder adds two numbers.
type Adder interface{ Add(a, b int) int }

// Plain is the Adder the package uses.
type Plain struct{}

// Add returns a plus b.
func (Plain) Add(a, b int) int { return a + b }

var via Adder = Plain{}
