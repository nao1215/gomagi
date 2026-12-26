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

// schedTimes reports false: elsewhere gomagi does not read how long a
// process ran on a processor or waited for one.
func schedTimes(int) (ran, waited time.Duration, ok bool) { return 0, 0, false }

// schedMark is what markSched keeps of a worker before a run.
type schedMark struct{}

// markSched keeps nothing, as schedTimes reads nothing.
func markSched(int) schedMark { return schedMark{} }

// schedSince reports false, as schedTimes does.
func schedSince(int, schedMark) (ran, waited time.Duration, ok bool) { return 0, 0, false }
