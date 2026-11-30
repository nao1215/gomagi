//go:build unix

package gotool

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestExecuteLeavesNoChildProcess(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		script  string
		timeout time.Duration
	}{
		{"after a normal exit", "sleep 60 & echo $! > pid; exit 0", 10 * time.Second},
		{"after a timeout", "sleep 60 & echo $! > pid; wait", 500 * time.Millisecond},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			if _, err := Execute(context.Background(), Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", c.script}, Timeout: c.timeout}); err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(filepath.Join(dir, "pid")) // #nosec G304 -- a file this test's script wrote.
			if err != nil {
				t.Fatal(err)
			}
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			// The child is killed; give the kernel a moment to reap it.
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				if err := syscall.Kill(pid, 0); errors.Is(err, syscall.ESRCH) {
					return
				}
				if zombie(pid) {
					return
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Errorf("child process %d still runs after Execute returned", pid)
		})
	}
}

// zombie reports whether pid has exited and only waits to be reaped by its
// new parent, which is outside this test's control.
func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	fields := strings.Fields(string(b))
	return len(fields) > 2 && fields[2] == "Z"
}
