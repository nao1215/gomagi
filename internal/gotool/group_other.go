//go:build !unix && !windows

package gotool

import "os/exec"

// group is the test process alone where neither process groups nor job
// objects exist.
type group struct{ cmd *exec.Cmd }

func newGroup(cmd *exec.Cmd) *group { return &group{cmd: cmd} }

func (*group) started() error { return nil }

func (g *group) kill() error {
	if g.cmd.Process == nil {
		return nil
	}
	return g.cmd.Process.Kill()
}

func (*group) close() {}
