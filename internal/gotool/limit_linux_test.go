//go:build linux

package gotool

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestExecuteMeasuresTheProcessorTimeOfChildren: a test that waits takes
// little processor time and one that has a child compute takes the
// child's, so gomagi can tell them apart when it shares the workers.
func TestExecuteMeasuresTheProcessorTimeOfChildren(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		script string
		busy   bool
	}{
		{"a process that sleeps", "sleep 0.3", false},
		{"a child that computes", "sh -c 'i=0; while [ $i -lt 200000 ]; do i=$((i+1)); done'", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res, err := Execute(context.Background(), Run{Bin: "/bin/sh", Args: []string{"-c", c.script}, Dir: t.TempDir(), Timeout: time.Minute})
			if err != nil || !res.Passed {
				t.Fatalf("passed %t, err %v", res.Passed, err)
			}
			// The loop takes tens of milliseconds of processor time however
			// busy the machine is; sleep takes about none.
			if busy := res.CPU >= 20*time.Millisecond; busy != c.busy {
				t.Errorf("processor time %v of %v elapsed; busy %t, want %t", res.CPU, res.Elapsed, busy, c.busy)
			}
		})
	}
}

// residentBytes returns the resident memory of process pid once it holds
// still between two reads, so the process has finished starting.
func residentBytes(t *testing.T, pid int) uint64 {
	t.Helper()
	read := func() uint64 {
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/statm") // #nosec G304 -- the statm file of a process this test started.
		if err != nil {
			t.Fatal(err)
		}
		pages, err := strconv.ParseUint(strings.Fields(string(b))[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return pages * uint64(os.Getpagesize()) // #nosec G115 -- the page size is positive.
	}
	last := read()
	for range 50 {
		time.Sleep(100 * time.Millisecond)
		now := read()
		if now == last {
			return now
		}
		last = now
	}
	t.Fatalf("the resident memory of %d kept changing", pid)
	return 0
}

func TestWatchMemory(t *testing.T) {
	t.Parallel()
	cmd := exec.CommandContext(context.Background(), "sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := cmd.Process.Kill(); err != nil {
			t.Log(err)
		}
		// Wait reports the kill; only a process never reaped is a problem.
		if err := cmd.Wait(); err != nil && cmd.ProcessState == nil {
			t.Error(err)
		}
	})
	rss := residentBytes(t, cmd.Process.Pid)
	cases := []struct {
		name  string
		limit uint64
		want  bool
	}{
		{"no limit", 0, false},
		{"far above the memory in use", 1 << 40, false},
		{"exactly the memory in use", rss, false},
		{"a byte below the memory in use", rss - 1, true},
		{"one byte", 1, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithTimeout(context.Background(), 5*pollInterval)
			defer cancel()
			calls := 0
			watchMemory(ctx, cmd.Process.Pid, c.limit, func() { calls++ })
			if got := calls > 0; got != c.want || calls > 1 {
				t.Errorf("exceeded called %d times, want %t", calls, c.want)
			}
		})
	}
}

// TestCPUTimeAddsTheSystemTime: a process that makes many system calls
// spends much of its processor time in the kernel.
func TestCPUTimeAddsTheSystemTime(t *testing.T) {
	t.Parallel()
	if cpuTime(nil) != 0 {
		t.Error("cpuTime(nil) != 0")
	}
	cmd := exec.CommandContext(context.Background(), "dd", "if=/dev/zero", "of=/dev/null", "bs=1", "count=1000000")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	ps := cmd.ProcessState
	if ps.SystemTime() == 0 {
		t.Skip("the kernel accounted no system time")
	}
	if got := cpuTime(ps); got < ps.UserTime() || got < ps.SystemTime() {
		t.Errorf("cpuTime = %v, below the user time %v or the system time %v", got, ps.UserTime(), ps.SystemTime())
	}
}

func TestSchedTimesOfABlockedRunAreSmall(t *testing.T) {
	t.Parallel()
	res, err := Execute(t.Context(), Run{Bin: "/bin/sh", Args: []string{"-c", "exec sleep 5"}, Timeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || !res.WaitedKnown {
		t.Fatalf("timed out %t, waited known %t; want both", res.TimedOut, res.WaitedKnown)
	}
	if res.Waited > 100*time.Millisecond || res.Ran > 100*time.Millisecond {
		t.Errorf("a sleeping process ran %v and waited %v for a processor", res.Ran, res.Waited)
	}
}

func TestSchedTimesOfASpinningRunCoverTheLimit(t *testing.T) {
	t.Parallel()
	res, err := Execute(t.Context(), Run{Bin: "/bin/sh", Args: []string{"-c", "while :; do :; done"}, Timeout: 300 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if !res.TimedOut || !res.WaitedKnown {
		t.Fatalf("timed out %t, waited known %t; want both", res.TimedOut, res.WaitedKnown)
	}
	// A spinning process is always ready to run: on a busy runner it waits
	// for what it does not run.
	if res.Ran+res.Waited < 200*time.Millisecond {
		t.Errorf("a spinning process ran %v and waited %v of its 300ms", res.Ran, res.Waited)
	}
}

// TestInGroupAgreesWithProcStat: inGroup asks the kernel for the group of
// a process, which costs a tenth of reading its stat file. It must say what
// the file says of every process, and must not read the file to do so.
func TestInGroupAgreesWithProcStat(t *testing.T) {
	cmd := exec.CommandContext(t.Context(), "sleep", "30")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	defer func() {
		if err := cmd.Process.Kill(); err != nil {
			t.Log(err)
		}
		// The error is that of the kill.
		t.Log(cmd.Wait())
	}()
	child := cmd.Process.Pid
	own, err := syscall.Getpgid(os.Getpid())
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		t.Skip(err)
	}
	before := statReads.Load()
	checked := 0
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		for _, group := range []int{own, child} {
			fast := inGroup(pid, group)
			if _, err := os.Stat("/proc/" + e.Name()); err != nil {
				continue // the process ended meanwhile
			}
			if slow := statGroup(pid, group); fast != slow {
				t.Errorf("inGroup(%d, %d) = %t, the stat file says %t", pid, group, fast, slow)
			}
			checked++
		}
	}
	if !inGroup(child, child) || inGroup(child, own) {
		t.Errorf("the child %d is in group %d only", child, child)
	}
	// statGroup ran once for each comparison above and never for inGroup.
	if got := statReads.Load() - before; got != int64(checked) {
		t.Errorf("the stat files were read %d times, want %d", got, checked)
	}
}

// startGroup starts a shell in a process group of its own that runs script
// once a line arrives on the returned pipe.
func startGroup(t *testing.T, script string) (*exec.Cmd, func()) {
	t.Helper()
	cmd := exec.CommandContext(context.Background(), "sh", "-c", "read x; "+script) // #nosec G204 -- the script is the test's own.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	t.Cleanup(func() {
		if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL); err != nil {
			t.Log(err)
		}
		// The error is that of the kill.
		t.Log(cmd.Wait())
	})
	return cmd, func() {
		if _, err := in.Write([]byte("\n")); err != nil {
			t.Fatal(err)
		}
	}
}

// TestSchedSinceAgreesWithTwoScans: a worker marks its group before every
// run it serves, which used to read the whole of /proc. The mark now reads
// the worker's own threads, and schedSince adds the processes the run
// started. It must tell what two whole scans tell, and the mark must not
// scan.
func TestSchedSinceAgreesWithTwoScans(t *testing.T) {
	cmd, release := startGroup(t, "while :; do :; done & wait")
	pid := cmd.Process.Pid
	// The spinner must start in a later clock tick than the mark.
	time.Sleep(30 * time.Millisecond)
	scans := procScans.Load()
	ranBefore, waitedBefore, ok := schedTimes(pid)
	if !ok {
		t.Skip("/proc does not tell the scheduler times")
	}
	mark := markSched(pid)
	if got := procScans.Load() - scans; got != 1 {
		t.Fatalf("/proc was scanned %d times before the mark was taken, want once, by schedTimes", got)
	}
	release()
	time.Sleep(200 * time.Millisecond)
	ran, waited, ok := schedSince(pid, mark)
	ranAfter, waitedAfter, _ := schedTimes(pid)
	if !ok {
		t.Fatal("schedSince does not tell, with no process older than the mark but the worker")
	}
	// The second scan came a moment later, so it may hold a little more.
	slack := 50 * time.Millisecond
	if slow := ranAfter - ranBefore; ran > slow || slow-ran > slack || ran < 50*time.Millisecond {
		t.Errorf("ran = %v, two scans say %v", ran, slow)
	}
	if slow := waitedAfter - waitedBefore; waited > slow || slow-waited > slack {
		t.Errorf("waited = %v, two scans say %v", waited, slow)
	}
}

// TestSchedSinceDoesNotGuessAnOlderProcess: a process an earlier run left
// in the group ran before the mark, which holds nothing of it.
func TestSchedSinceDoesNotGuessAnOlderProcess(t *testing.T) {
	cmd, release := startGroup(t, "while :; do :; done & wait")
	pid := cmd.Process.Pid
	release()
	time.Sleep(100 * time.Millisecond)
	if _, _, ok := schedTimes(pid); !ok {
		t.Skip("/proc does not tell the scheduler times")
	}
	mark := markSched(pid)
	time.Sleep(50 * time.Millisecond)
	if _, _, ok := schedSince(pid, mark); ok {
		t.Error("schedSince tells the times of a group that held a process older than the mark")
	}
}
