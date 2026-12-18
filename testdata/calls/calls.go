// Package calls is a gomagi fixture with a site of each kind that negates a
// condition, forces a returned boolean, detaches a context, removes a break
// or a continue, swaps min and max or a call of the standard library,
// buffers a channel or empties a returned slice or map. Its tests kill every
// mutant of those kinds.
package calls

import (
	"context"
	"math"
	"strings"

	"example.com/calls/inner"
)

// Sign names the sign of n.
func Sign(n int) string {
	if n < 0 {
		return "negative"
	}
	return "positive"
}

// Even reports whether n is even.
func Even(n int) bool {
	return n%2 == 0
}

// Check returns why ctx ended, if it did.
func Check(ctx context.Context) error {
	return status(ctx)
}

func status(ctx context.Context) error {
	return ctx.Err()
}

// SumUntilZero adds the positive numbers of xs up to the first zero.
func SumUntilZero(xs []int) int {
	sum := 0
	for _, x := range xs {
		if x == 0 {
			break
		}
		if x < 0 {
			continue
		}
		sum += x
	}
	return sum
}

// Cap is n, or limit if n is larger.
func Cap(n, limit int) int {
	return min(n, limit)
}

// NonNegative is x, or 0 if x is negative.
func NonNegative(x float64) float64 {
	return math.Max(x, 0)
}

// IsGo reports whether name ends in .go.
func IsGo(name string) bool {
	return strings.HasSuffix(name, ".go")
}

// Down rounds x down.
func Down(x float64) float64 {
	return math.Floor(x)
}

// Sent reports whether a value went into a new channel that nothing
// receives from.
func Sent() bool {
	ch := make(chan int)
	select {
	case ch <- 1:
		return true
	default:
		return false
	}
}

// Evens returns the even numbers of xs, nil when there are none.
func Evens(xs []int) []int {
	var out []int
	for _, x := range xs {
		if Even(x) {
			out = append(out, x)
		}
	}
	return out
}

type addr []byte

// Bytes returns a as the bytes it is made of, a value of a named type
// returned as its underlying type.
func Bytes(a addr) []byte {
	return a
}

// Contexts returns ctx in a slice that append makes.
func Contexts(ctx context.Context) []context.Context {
	return append([]context.Context(nil), ctx)
}

// Lowest is the lower level of inner.Pair, which min takes of a type inner
// does not export.
func Lowest() int {
	a, b := inner.Pair()
	return int(min(a, b))
}

// CheckInner returns why c, a context.Context spelled inner.Context, ended,
// if it did.
func CheckInner(c inner.Context) error {
	return status(c)
}
