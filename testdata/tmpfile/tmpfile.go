// Package tmpfile is a gomagi fixture: its tests write one fixed name under
// os.TempDir, which two test processes sharing a temporary directory would
// both write.
package tmpfile

// Clamp returns n, or 10 when n is larger.
func Clamp(n int) int {
	if n > 10 {
		return 10
	}
	return n
}
