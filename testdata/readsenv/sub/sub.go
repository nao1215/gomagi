// Package sub is a gomagi fixture: its test reads an environment variable
// and a file at the module root, outside the package, which a cached result
// depends on as much as on the code.
package sub

// Double returns n added to itself.
func Double(n int) int {
	return n + n
}
