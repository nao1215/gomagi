// Package calc is a fixture for gomagi's tests: every operator gomagi mutates
// appears here, and calc_test.go kills some mutants and lets others live on
// purpose.
package calc

import "time"

// Limit is a constant expression; its mutants must be compiled one at a time.
const Limit = 4 * 25

// Clamp returns v limited to [lo, hi].
func Clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Sum adds the values.
func Sum(values []int) int {
	total := 0
	for i := 0; i < len(values); i++ {
		total += values[i]
	}
	return total
}

// Mean returns the average of values, or 0 for none.
func Mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range values {
		s = s + v
	}
	return s / float64(len(values))
}

// Sign returns -1, 0 or 1.
func Sign(v int) int {
	switch {
	case v < 0:
		return -1
	case v == 0:
		return 0
	}
	return 1
}

// Timeout scales a base duration; the constant operand needs its type spelled.
func Timeout(n int) time.Duration {
	return time.Duration(n) * (2 * time.Second)
}

// Odd reports whether v is odd.
func Odd(v int) bool {
	return v%2 != 0
}

// Negate returns -v.
func Negate(v int) int {
	return -v
}

// Countdown counts n down to zero.
func Countdown(n int) []int {
	var out []int
	for n > 0 {
		out = append(out, n)
		n--
	}
	return out
}

// Untested has no test, so its mutants are not covered.
func Untested(a, b int) int {
	return a*b + Limit
}
