//go:build windows

package cli

import (
	"os"

	"golang.org/x/sys/windows"
)

// escapes reports whether the console f writes to shows escape sequences
// as colors, asking it to when it does not yet: the console of Windows 10
// and later can, but only a program that asks gets them.
func escapes(f *os.File) bool {
	h := windows.Handle(f.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(h, &mode); err != nil {
		return false
	}
	// The console reads escape sequences only with processed output on as
	// well, which a parent process can turn off.
	const both = windows.ENABLE_PROCESSED_OUTPUT | windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING
	if mode&both == both {
		return true
	}
	return windows.SetConsoleMode(h, mode|both) == nil
}
