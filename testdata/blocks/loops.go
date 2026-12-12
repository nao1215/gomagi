package blocks

// Sum adds up xs. The loop body is one statement that gomagi also
// rewrites, so the block around it must hold it whole.
func Sum(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}

// Halvings counts how often n halves before it reaches 1. Emptying the
// body leaves a loop that never ends.
func Halvings(n int) int {
	steps := 0
	for n > 1 {
		n /= 2
		steps++
	}
	return steps
}

// Poll returns the value waiting in ch, or fallback when none is.
func Poll(ch chan int, fallback int) (int, bool) {
	v, ok := fallback, false
	select {
	case got := <-ch:
		v, ok = got, true
	default:
		v = fallback
	}
	return v, ok
}
