//go:build linux

package gotool

import (
	"context"
	"testing"
	"time"
)

// TestExecuteMeasuresTheProcessorTimeOfChildren: a test that waits takes
// little processor time and one that has a child compute takes the
// child's, so gomagi can tell them apart when it shares the workers.
func TestExecuteMeasuresTheProcessorTimeOfChildren(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		script string
		busy   bool
	}{
		{"a process that sleeps", "sleep 0.3", false},
		{"a child that computes", "sh -c 'i=0; while [ $i -lt 200000 ]; do i=$((i+1)); done'", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			res, err := Execute(context.Background(), Run{Bin: "/bin/sh", Args: []string{"-c", c.script}, Dir: t.TempDir(), Timeout: time.Minute})
			if err != nil || !res.Passed {
				t.Fatalf("passed %t, err %v", res.Passed, err)
			}
			// The loop takes tens of milliseconds of processor time however
			// busy the machine is; sleep takes about none.
			if busy := res.CPU >= 20*time.Millisecond; busy != c.busy {
				t.Errorf("processor time %v of %v elapsed; busy %t, want %t", res.CPU, res.Elapsed, busy, c.busy)
			}
		})
	}
}
