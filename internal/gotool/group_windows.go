//go:build windows

package gotool

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"unsafe"

	"golang.org/x/sys/windows"
)

// group holds the processes of one run in a job object: the test binary and
// every child it starts, which inherit the job.
type group struct {
	cmd *exec.Cmd
	job windows.Handle
}

// newGroup makes cancellation kill the whole job. It is called before cmd
// starts; the job is made once the process exists.
func newGroup(cmd *exec.Cmd) *group {
	g := &group{cmd: cmd}
	cmd.Cancel = g.kill
	return g
}

// started puts the new process in a job that kills every process in it when
// it is closed. A child the test starts before this runs could escape, but
// a test binary starts none that early. A process that ended first cannot
// join a job and has no children to keep: it stays without one, and kill
// stops it alone, as on a system without jobs.
func (g *group) started() error {
	if err := g.join(); err != nil && !g.ended() {
		return err
	}
	return nil
}

// endGrace is how long ended waits for a process that is being ended. A
// process whose time limit passed as it started is killed at once, and
// for a moment it refuses a job while it still reports no exit code.
const endGrace = 2000

// ended reports whether the test process has already exited, or exits
// within endGrace milliseconds.
func (g *group) ended() bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE, false, uint32(g.cmd.Process.Pid)) // #nosec G115 -- a process id fits in 32 bits.
	if err != nil {
		return true
	}
	defer windows.CloseHandle(h) //nolint:errcheck // a query handle.
	if event, err := windows.WaitForSingleObject(h, endGrace); err == nil && event == windows.WAIT_OBJECT_0 {
		return true
	}
	var code uint32
	const stillActive = 259
	return windows.GetExitCodeProcess(h, &code) != nil || code != stillActive
}

// join makes the job and puts the test process in it.
func (g *group) join() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return fmt.Errorf("create a job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { // #nosec G103 -- the Windows API takes the structure by address.
		return errorsJoinClose(fmt.Errorf("configure the job object: %w", err), job)
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(g.cmd.Process.Pid)) // #nosec G115 -- a process id fits in 32 bits.
	if err != nil {
		return errorsJoinClose(fmt.Errorf("open the test process: %w", err), job)
	}
	defer windows.CloseHandle(process) //nolint:errcheck // the handle was only needed to assign the process.
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		return errorsJoinClose(fmt.Errorf("put the test process in a job object: %w", err), job)
	}
	g.job = job
	return nil
}

// kill ends every process in the job. Before the job exists it kills the
// test process alone.
func (g *group) kill() error {
	if g.job == 0 {
		// A process already waited for has nothing left to kill.
		if g.cmd.Process == nil || g.cmd.ProcessState != nil {
			return nil
		}
		if err := g.cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			return err
		}
		return nil
	}
	return windows.TerminateJobObject(g.job, 1)
}

// close closes the job, which kills whatever is still in it. Closing a
// handle gomagi opened fails only for an invalid one, which leaks nothing.
func (g *group) close() {
	if g.job != 0 {
		_ = windows.CloseHandle(g.job) //nolint:errcheck // see above.
		g.job = 0
	}
}

func errorsJoinClose(err error, job windows.Handle) error {
	return errors.Join(err, windows.CloseHandle(job))
}
