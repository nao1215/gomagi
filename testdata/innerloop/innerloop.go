// Package innerloop is a gomagi fixture: a mutant of the outer loop makes
// the inner loop endless.
package innerloop

// Bytes counts the whole bytes that n groups of five bits fill.
func Bytes(n int) int {
	var b uint
	full := 0
	for i := 0; i < n; i++ {
		b += 5
		for b >= 8 {
			b -= 8
			full++
		}
	}
	return full
}

// Half halves n by counting down, and jumps past the loop for a negative
// n: the counter of the switched copy's loop must not come into scope at
// the label.
func Half(n int) int {
	if n < 0 {
		goto done
	}
	for i := 0; i < n; i++ {
		n--
	}
done:
	return n
}
