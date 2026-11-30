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
func killStrays(marker string) error {
	want := []byte(marker)
	for range 3 {
		found, err := strays(want)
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

// strays lists the processes whose environment has the entry want.
func strays(want []byte) ([]int, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, fmt.Errorf("list processes: %w", err)
	}
	var found []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == os.Getpid() {
			continue
		}
		// Another user's process, or one that just ended, cannot be read
		// and was not started by the run.
		env, err := os.ReadFile("/proc/" + e.Name() + "/environ")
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
