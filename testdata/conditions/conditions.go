// Package conditions decides by conditions whose tests leave one case out.
package conditions

// Allowed reports whether a user may edit an item: an admin may, and the
// owner may while the item is not locked.
func Allowed(admin, owner, locked bool) bool {
	if admin {
		return true
	}
	return owner && !locked
}

// Positive counts the positive numbers of xs.
func Positive(xs []int) int {
	n := 0
	for i := 0; i < len(xs); i++ {
		if xs[i] > 0 {
			n++
		}
	}
	return n
}
