//go:build windows

package gotool

import (
	"fmt"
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
// a test binary starts none that early.
func (g *group) started() error {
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
		if g.cmd.Process == nil {
			return nil
		}
		return g.cmd.Process.Kill()
	}
	return windows.TerminateJobObject(g.job, 1)
}

// close closes the job, which kills whatever is still in it.
func (g *group) close() {
	if g.job != 0 {
		_ = windows.CloseHandle(g.job)
		g.job = 0
	}
}

func errorsJoinClose(err error, job windows.Handle) error {
	if cerr := windows.CloseHandle(job); cerr != nil {
		return fmt.Errorf("%w; close the job object: %v", err, cerr)
	}
	return err
}
