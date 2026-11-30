package gotool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// A test can start a child in a session of its own, as a timeout command
// does; the child then escapes the process group gomagi kills.
func TestExecuteKillsAChildThatLeftTheGroup(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid is not installed")
	}
	dir := t.TempDir()
	// The child writes its pid once it runs in the new session, and the
	// script waits for that, so the group kill cannot reach it first.
	script := `setsid sh -c 'echo $$ > pid; trap "" TERM; while :; do sleep 1; done' </dev/null >/dev/null 2>&1 & while [ ! -s pid ]; do sleep 0.05; done; exit 0`
	if _, err := Execute(context.Background(), Run{Bin: "/bin/sh", Dir: dir, Args: []string{"-c", script}, Timeout: 10 * time.Second, TempRoot: t.TempDir()}); err != nil {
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
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if err := syscall.Kill(pid, 0); err != nil || zombie(pid) {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Logf("kill %d: %v", pid, err)
	}
	t.Errorf("the child %d in its own session still runs after Execute returned", pid)
}

func TestWrappedComparesWithTheLastPid(t *testing.T) {
	t.Parallel()
	if wrapped(os.Getpid()) {
		t.Error("wrapped(this process) = true; the last pid cannot be below it unless pids wrapped")
	}
	if !wrapped(1 << 30) {
		t.Error("wrapped(a pid above the maximum) = false")
	}
}
