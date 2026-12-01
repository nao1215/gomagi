//go:build unix

package gotool

import (
	"errors"
	"os/exec"
	"syscall"
)

// group holds the processes of one run: the test binary and the children it
// starts, in a process group of their own.
type group struct{ cmd *exec.Cmd }

// newGroup makes cmd start a process group of its own and makes
// cancellation kill the whole group, with every child process a test
// starts that does not leave it, as one with Setsid does. It is called
// before cmd starts.
func newGroup(cmd *exec.Cmd) *group {
	g := &group{cmd: cmd}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = g.kill
	return g
}

// started has nothing to do once the process runs: the group came with it.
func (*group) started() error { return nil }

// kill kills every process left in the group. A group that has already
// ended is not an error, and neither is one that holds nothing gomagi may
// signal: macOS answers EPERM for a group whose last members are exiting.
func (g *group) kill() error {
	if g.cmd.Process == nil {
		return nil
	}
	err := syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL)
	if err == nil || errors.Is(err, syscall.ESRCH) || errors.Is(err, syscall.EPERM) {
		return nil
	}
	return err
}

// close releases nothing: a process group needs no handle.
func (*group) close() {}
