// Package odd holds code written in ways that are rare but legal: names
// that hide predeclared ones, a boolean type of its own, a type parameter
// that allows strings, and a select whose case computes what it sends.
package odd

import "errors"

// Level is a boolean type of its own, which && and || keep.
type Level bool

// Allowed reports whether an owner that is not locked, or an admin, may go on.
func Allowed(owner, locked, admin Level) Level {
	if owner && !locked {
		return true
	}
	return admin || owner && locked != admin
}

// Within reports, as a Level, whether n lies between lo and hi.
func Within(n, lo, hi int) Level {
	var in Level = n >= lo && n <= hi
	return in
}

// Hidden has parameters that hide int, bool and the constants true and
// false; the code gomagi writes must not name them.
func Hidden(int, bool, true, false uint8) uint8 {
	if int > 3 || int < bool {
		return int*bool + true
	}
	if true != false && bool > 2 {
		return false - int
	}
	return int + bool
}

// Join adds b to a, both of a type parameter that allows strings, on which
// only + is defined.
func Join[T ~int | ~string](a, b T) T {
	if a < b {
		return a + b
	}
	return b + a
}

// Offer sends v+1 on ch when it has room, and reports whether it did.
func Offer(ch chan<- int, v int) bool {
	select {
	case ch <- v + 1:
		return true
	default:
		return false
	}
}

// Counter counts up.
type Counter struct{ n int }

// Next adds one to the counter and returns it.
func (c *Counter) Next() int {
	c.n++
	return c.n
}

// Ahead reads the counter in the same expression that moves it. The
// compiler calls Next before it reads c.n, and the tests pass on that.
func Ahead(c *Counter) int {
	return c.n*2 + c.Next()
}

// Tally adds up xs and counts them in a variable nothing reads, so
// seen = 1 in place of seen += 1 would leave it unused.
func Tally(xs []int) int {
	sum, seen := 0, 0
	for _, x := range xs {
		sum += x
		seen += 1
	}
	return sum
}

// Positive returns an error for a number below one, held in a variable
// that only the return reads: a bare return nil would leave it unused.
func Positive(n int) error {
	err := positive(n)
	return err
}

func positive(n int) error {
	if n < 1 {
		return errNotPositive
	}
	return nil
}

var errNotPositive = errors.New("not positive")
