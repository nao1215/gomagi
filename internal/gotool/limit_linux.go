//go:build linux

package gotool

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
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
	return schedSince(pgid, schedMark{})
}

// schedMark is what markSched keeps of a worker before a run.
type schedMark struct {
	// ran and waited are the times of the worker's own threads.
	ran, waited time.Duration
	// ticks is the time since the machine started, in the hundredths of
	// a second the start of a process is told in. 0 is no mark at all,
	// and less a mark that could not be taken.
	ticks int64
	ok    bool
}

// procScans counts the times schedSince read the list of processes, for
// the tests.
var procScans atomic.Int64

// markSched notes the scheduler times of the worker pid, the leader of its
// process group, before a run. It reads the threads of that one process:
// a worker is marked before every run it serves, and going through every
// process of the machine took longer than a fast test does.
func markSched(pid int) schedMark {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return schedMark{ticks: -1}
	}
	up, _, _ := strings.Cut(string(b), " ")
	seconds, hundredths, _ := strings.Cut(up, ".")
	s, errS := strconv.ParseInt(seconds, 10, 64)
	h, errH := strconv.ParseInt(hundredths, 10, 64)
	if errS != nil || errH != nil || len(hundredths) != 2 {
		return schedMark{ticks: -1}
	}
	m := schedMark{ticks: s*100 + h}
	m.ran, m.waited, m.ok = taskTimes(strconv.Itoa(pid))
	return m
}

// schedSince returns how long the threads of the processes in the group
// pgid ran and waited since mark was taken of its leader: what the leader
// added to the mark, and all of each process that started since. It
// reports false when the group holds another process older than the mark,
// one an earlier run left, whose times before the mark nobody read. The
// zero mark gives the times since each process started.
func schedSince(pgid int, mark schedMark) (ran, waited time.Duration, ok bool) {
	if mark.ticks < 0 || (mark.ticks != 0 && !mark.ok) {
		return 0, 0, false
	}
	procScans.Add(1)
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return 0, 0, false
	}
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !inGroup(pid, pgid) {
			continue
		}
		if mark.ticks != 0 && pid != pgid && startedBefore(e.Name(), mark.ticks) {
			return 0, 0, false
		}
		r, w, known := taskTimes(e.Name())
		ran, waited, ok = ran+r, waited+w, ok || known
	}
	return ran - mark.ran, waited - mark.waited, ok
}

// startedBefore reports whether the process pid started before ticks, or
// does not tell.
func startedBefore(pid string, ticks int64) bool {
	b, err := os.ReadFile("/proc/" + pid + "/stat") // #nosec G304 -- a file of /proc.
	return olderThan(b, err, ticks)
}

// olderThan reports whether b, the stat file of a process that was read
// with err, gives a start before ticks or does not tell.
func olderThan(b []byte, err error, ticks int64) bool {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		// It ended, and its times went with it.
		return false
	}
	if err != nil {
		return true
	}
	// The start is the twentieth field after the command name.
	fields := strings.Fields(string(b[bytes.LastIndexByte(b, ')')+1:]))
	if len(fields) < 20 {
		return true
	}
	start, err := strconv.ParseInt(fields[19], 10, 64)
	return err != nil || start < ticks
}

// taskTimes returns how long the threads of the process pid ran on a
// processor and waited for one.
func taskTimes(pid string) (ran, waited time.Duration, ok bool) {
	tasks, err := os.ReadDir("/proc/" + pid + "/task")
	if err != nil {
		return 0, 0, false
	}
	for _, t := range tasks {
		b, err := os.ReadFile("/proc/" + pid + "/task/" + t.Name() + "/schedstat") // #nosec G304 -- a file of /proc.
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
	return ran, waited, ok
}

// inGroup reports whether the process pid is in the process group pgid.
// schedTimes asks it of every process of the machine before each run a
// worker serves, so it asks the kernel, which takes a tenth of the time
// reading the process's stat file does.
func inGroup(pid, pgid int) bool {
	got, err := syscall.Getpgid(pid)
	if err == nil {
		return got == pgid
	}
	if errors.Is(err, syscall.ESRCH) {
		return false
	}
	return statGroup(pid, pgid)
}

// statReads counts the stat files statGroup read, for the tests.
var statReads atomic.Int64

// statGroup reports what inGroup does from the stat file of the process,
// for a kernel that does not tell the group of a process of another user.
func statGroup(pid, pgid int) bool {
	statReads.Add(1)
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
