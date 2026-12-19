//go:build !windows

package cli

import "os"

// escapes reports whether the terminal f writes to shows escape sequences
// as colors, as terminals outside Windows do.
func escapes(*os.File) bool { return true }
