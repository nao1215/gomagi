//go:build !linux

package gotool

import (
	"context"
	"os"
	"time"
)

// watchMemory does nothing where the resident memory of another process is
// not read; the time limit still ends a runaway mutant.
func watchMemory(context.Context, int, uint64, func()) {}

// cpuTime returns 0: elsewhere the time a process reports may leave out
// what its children used, which would make a busy test look idle.
func cpuTime(*os.ProcessState) time.Duration { return 0 }

// runDelay reports false: elsewhere gomagi does not read how long a
// process waited for a processor.
func runDelay(int) (time.Duration, bool) { return 0, false }
