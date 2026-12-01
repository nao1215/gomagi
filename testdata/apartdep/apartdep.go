// Package apartdep is a gomagi fixture: TestOpen holds a lock file in the
// package directory, so it collides with copies of itself, and it cleans
// up what TestDirty leaves, which TestDouble needs. A suite without
// TestOpen fails though every test passes alone.
package apartdep

var dirty bool

// Dirty leaves the package in a state Double's test rejects.
func Dirty() { dirty = true }

// Clean undoes Dirty.
func Clean() { dirty = false }

// IsDirty reports whether Dirty ran since the last Clean.
func IsDirty() bool { return dirty }

// Double returns twice n.
func Double(n int) int {
	return n * 2
}
