//go:build linux

package gotool

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"time"
)

// pollInterval is how often the resident memory of a test process is read.
const pollInterval = 50 * time.Millisecond

// watchMemory calls exceeded once when the resident memory of process pid
// grows past limit bytes, and returns when ctx ends. It measures memory in
// use rather than capping the address space, because a Go program reserves
// far more address space than it touches, so an address-space cap would
// fail healthy test processes.
func watchMemory(ctx context.Context, pid int, limit uint64, exceeded func()) {
	if limit == 0 {
		return
	}
	path := "/proc/" + strconv.Itoa(pid) + "/statm"
	page := uint64(os.Getpagesize()) // #nosec G115 -- the page size is positive.
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		b, err := os.ReadFile(path) // #nosec G304 -- a /proc file of a process gomagi started.
		if err != nil {
			return
		}
		fields := bytes.Fields(b)
		if len(fields) < 2 {
			return
		}
		pages, err := strconv.ParseUint(string(fields[1]), 10, 64)
		if err != nil {
			return
		}
		if pages*page > limit {
			exceeded()
			return
		}
	}
}

// cpuTime returns the processor time a finished process used, including
// the descendants it waited for, which wait4 adds to its own on Linux.
func cpuTime(ps *os.ProcessState) time.Duration {
	if ps == nil {
		return 0
	}
	return ps.UserTime() + ps.SystemTime()
}
