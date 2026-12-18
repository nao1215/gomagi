// Package ops is a fixture for the kinds --operators all adds: logical,
// loop-control, assignment and bitwise operators.
package ops

// Flags is a bit set.
type Flags uint8

// The flags.
const (
	Read Flags = 1 << iota
	Write
	Exec
)

// Both reports whether a and b are true.
func Both(a, b bool) bool {
	return a && b
}

// Either reports whether a or b is true.
func Either(a, b bool) bool {
	return a || b
}

// FirstNegative returns the index of the first negative value, or -1.
func FirstNegative(values []int) int {
	found := -1
	for i, v := range values {
		if v < 0 {
			found = i
			break
		}
	}
	return found
}

// SumPositive adds the values above zero.
func SumPositive(values []int) int {
	total := 0
	for _, v := range values {
		if v <= 0 {
			continue
		}
		total += v
	}
	return total
}

// Scale multiplies v by factor and halves it.
func Scale(v, factor int) int {
	v *= factor
	v /= 2
	return v
}

// Join appends a suffix.
func Join(s, suffix string) string {
	s += suffix
	return s
}

// Grant adds and removes flags.
func Grant(f, add, drop Flags) Flags {
	f |= add
	f &^= drop
	return f
}

// Mask keeps the low n bits of v.
func Mask(v uint, n uint) uint {
	return v & (1<<n - 1)
}

// Shift moves v left by n bits.
func Shift(v uint64, n uint) uint64 {
	return v << n
}

// Number is any integer or floating-point type, as samber/lo's math
// functions take.
type Number interface {
	~int | ~int64 | ~float64
}

// Mean is the mean of a and b, of a type that may hold fractions, so % and
// the bitwise operators do not apply to it.
func Mean[T Number](a, b T) T {
	return (a + b) / 2
}

// Step adds by to v, of an integer type of a type parameter, which % and
// the bitwise operators apply to.
func Step[T ~int | ~uint](v, by T) T {
	return v + by
}
