//go:build !unix

package gotool

import "os/exec"

// ownGroup leaves cmd as it is where process groups do not exist;
// cancellation kills the test process only.
func ownGroup(*exec.Cmd) {}

// killGroup has nothing to kill beyond the process itself.
func killGroup(*exec.Cmd) error { return nil }
