//go:build !linux

package gotool

import "context"

// watchMemory does nothing where the resident memory of another process is
// not read; the time limit still ends a runaway mutant.
func watchMemory(context.Context, int, uint64, func()) {}
