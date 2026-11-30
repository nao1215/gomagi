//go:build !linux

package gotool

// killStrays does nothing where the environment of another process is not
// readable; the process group kill still stops children that stay in the
// group.
func killStrays(string, int) error { return nil }
