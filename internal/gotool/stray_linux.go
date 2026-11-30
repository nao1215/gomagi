package gotool

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"syscall"
)

// killStrays kills every process of this user whose environment holds the
// entry marker, such as the TMPDIR that only one run received. A test can
// start a child in a process group or session of its own, as a timeout
// command does, and a mutant can keep that child from ever ending; the
// environment still says which run it came from. Processes started again
// while the scan runs are caught by the next pass.
//
// Every process the test started got a pid after first, the test's own,
// unless the pids wrapped around since; only those are read then.
func killStrays(marker string, first int) error {
	want := []byte(marker)
	if wrapped(first) {
		first = 0
	}
	for range 3 {
		found, err := strays(want, first)
		if err != nil || len(found) == 0 {
			return err
		}
		for _, pid := range found {
			if err := syscall.Kill(pid, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
				return fmt.Errorf("kill process %d left by a test: %w", pid, err)
			}
		}
	}
	return nil
}

// wrapped reports whether the last pid the kernel handed out is below
// first, so pids started again from the bottom after first was given.
func wrapped(first int) bool {
	b, err := os.ReadFile("/proc/sys/kernel/ns_last_pid")
	if err != nil {
		return true
	}
	last, err := strconv.Atoi(string(bytes.TrimSpace(b)))
	return err != nil || last < first
}

// strays lists the processes from pid first on whose environment has the
// entry want.
func strays(want []byte, first int) ([]int, error) {
	names, err := processes()
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var found []int
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil || pid < first || pid == os.Getpid() {
			continue
		}
		// Another user's process, or one that just ended, cannot be read
		// and was not started by the run.
		env, err := os.ReadFile("/proc/" + name + "/environ") // #nosec G304 -- name is a pid listed in /proc.
		if err != nil {
			continue
		}
		for entry := range bytes.SplitSeq(env, []byte{0}) {
			if bytes.Equal(entry, want) {
				found = append(found, pid)
				break
			}
		}
	}
	return found, nil
}

// processes lists the entries of /proc, unsorted.
func processes() ([]string, error) {
	d, err := os.Open("/proc")
	if err != nil {
		return nil, err
	}
	names, err := d.Readdirnames(-1)
	return names, errors.Join(err, d.Close())
}
