//go:build linux

package gotool

import (
	"bytes"
	"context"
	"os"
	"strconv"
	"strings"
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

// schedTimes returns how long the threads of the processes in the process
// group pgid ran on a processor and how long they waited for one, all told,
// since each started: a run that a busy machine slowed down waits long, one
// that blocked hardly at all, and one that spun ran the whole time. It
// reports false when /proc does not tell.
func schedTimes(pgid int) (ran, waited time.Duration, ok bool) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, 0, false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !inGroup(pid, pgid) {
			continue
		}
		tasks, err := os.ReadDir("/proc/" + e.Name() + "/task")
		if err != nil {
			continue
		}
		for _, t := range tasks {
			b, err := os.ReadFile("/proc/" + e.Name() + "/task/" + t.Name() + "/schedstat") // #nosec G304 -- a file of /proc.
			if err != nil {
				continue
			}
			// The fields are the time on a processor, the time waiting for
			// one and the number of slices, the times in nanoseconds.
			fields := strings.Fields(string(b))
			if len(fields) < 2 {
				continue
			}
			r, errR := strconv.ParseInt(fields[0], 10, 64)
			w, errW := strconv.ParseInt(fields[1], 10, 64)
			if errR == nil && errW == nil {
				ran += time.Duration(r)
				waited += time.Duration(w)
				ok = true
			}
		}
	}
	return ran, waited, ok
}

// inGroup reports whether the process pid is in the process group pgid.
func inGroup(pid, pgid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat") // #nosec G304 -- a file of /proc.
	if err != nil {
		return false
	}
	// The command name, in parentheses, may hold spaces; the process
	// group is the third field after it.
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return false
	}
	fields := strings.Fields(string(b[i+1:]))
	return len(fields) > 2 && fields[2] == strconv.Itoa(pgid)
}
