package gotool

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// TestStraysListsTheMarkedProcessesFromFirstOn: a process whose
// environment holds the marker twice is listed once, and one started
// before first is not read.
func TestStraysListsTheMarkedProcessesFromFirstOn(t *testing.T) {
	t.Parallel()
	marker := "GOMAGI_STRAY_TEST=" + t.Name() + strconv.Itoa(os.Getpid())
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("sleep is not installed")
	}
	// os.StartProcess keeps a repeated entry, which exec.Cmd would drop.
	p, err := os.StartProcess(sleep, []string{"sleep", "60"}, &os.ProcAttr{Env: []string{marker, marker}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Kill(); err != nil {
			t.Error(err)
		}
		if _, err := p.Wait(); err != nil {
			t.Error(err)
		}
	})
	// The parent may go on before the new program's environment is in
	// place, and /proc then shows it empty.
	for deadline := time.Now().Add(5 * time.Second); ; {
		env, err := os.ReadFile("/proc/" + strconv.Itoa(p.Pid) + "/environ")
		if err == nil && strings.Contains(string(env), marker) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the environment of %d never showed the marker: %q, %v", p.Pid, env, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	cases := []struct {
		name  string
		first int
		want  []int
	}{
		{"from pid 0", 0, []int{p.Pid}},
		{"from the process's pid", p.Pid, []int{p.Pid}},
		{"from the pid after it", p.Pid + 1, nil},
	}
	for _, c := range cases {
		got, err := strays([]byte(marker), c.first)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: strays = %v, want %v", c.name, got, c.want)
		}
	}
}
