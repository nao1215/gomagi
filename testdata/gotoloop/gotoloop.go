// Package gotoloop loops with a label and goto, where no for statement
// counts the iterations.
package gotoloop

// SumOdd adds the odd numbers below n.
func SumOdd(n int) int {
	i, sum, step := 0, 0, 1
loop:
	if i >= n {
		return sum
	}
	if i%2 == 1 {
		sum += i
	}
	i += step
	goto loop
}

// Steps counts up to n, coming back to its label three million times in
// the test: far past the lowest count that stops a loop as endless.
func Steps(n int) int {
	i := 0
next:
	if i < n {
		i++
		goto next
	}
	return i
}

var total int

// Add adds n to the total unless it is negative, leaving through a label
// that has no statement.
func Add(n int) {
	if n < 0 {
		goto done
	}
	total += n
done:
}

// Half halves n, leaving early through a label with a statement.
func Half(n int) int {
	if n%2 == 1 {
		goto odd
	}
	return n / 2
odd:
	return (n + 1) / 2
}
