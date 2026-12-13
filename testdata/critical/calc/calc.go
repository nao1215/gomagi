// Package calc is the package of the --critical fixture that refuses no
// caller.
package calc

// Half returns n halved, or 0 for a negative n.
func Half(n int) int {
	if n < 0 {
		return 0
	}
	return n / 2
}
