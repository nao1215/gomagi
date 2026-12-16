// Package inlining has a function its tests require the compiler to inline.
package inlining

var calls int

func count() { calls++ }

// Mix mixes two numbers; it must stay small enough to inline.
func Mix(a, b uint64) uint64 {
	count()
	x := a*31 + b
	x ^= x >> 7
	x *= 0x9e3779b97f4a7c15
	x ^= x >> 13
	return x + a - b
}
