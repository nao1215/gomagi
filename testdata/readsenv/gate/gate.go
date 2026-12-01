// Package gate is a gomagi fixture: Allowed reads READSENV_ALLOW only for a
// number that is not positive, which its test never passes, so only the
// negated mutant of n > 0 reads the variable.
package gate

import "os"

// Allowed reports whether n is positive, or else whether READSENV_ALLOW is 1.
func Allowed(n int) bool {
	if n > 0 {
		return true
	}
	return os.Getenv("READSENV_ALLOW") == "1"
}
