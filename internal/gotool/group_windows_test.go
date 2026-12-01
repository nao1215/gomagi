//go:build windows

package gotool

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// TestExecuteLeavesNoChildProcessOnWindows: Windows has no process groups,
// and a child a test started used to run on after the test ended.
func TestExecuteLeavesNoChildProcessOnWindows(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	script := "$p = Start-Process -PassThru -WindowStyle Hidden -FilePath ping.exe -ArgumentList '-n','600','127.0.0.1'; [IO.File]::WriteAllText('pid', [string]$p.Id)"
	if _, err := Execute(context.Background(), Run{Bin: "powershell.exe", Dir: dir, Args: []string{"-NoProfile", "-Command", script}, Timeout: time.Minute}); err != nil {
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
		if !running(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	if p, err := os.FindProcess(pid); err == nil {
		if err := p.Kill(); err != nil {
			t.Logf("kill %d: %v", pid, err)
		}
	}
	t.Errorf("the child %d still runs after Execute returned", pid)
}

func running(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid)) // #nosec G115 -- a process id fits in 32 bits.
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h) //nolint:errcheck // a query handle.
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return false
	}
	const stillActive = 259
	return code == stillActive
}
