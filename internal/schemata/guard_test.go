package schemata

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestWithGuardStopsAProcessThatHoldsTooMuch: the program appends until it
// holds 64 MiB and then ends. Under a limit of 16 MiB the guard stops it
// first; under a limit above what it holds, or none, it ends on its own.
func TestWithGuardStopsAProcessThatHoldsTooMuch(t *testing.T) {
	t.Parallel()
	const src = `package main

var kept [][]byte

func main() {
	for range 64 {
		kept = append(kept, make([]byte, 1<<20))
		for i := range kept[len(kept)-1] {
			kept[len(kept)-1][i] = 1
		}
	}
	println("ended with", len(kept))
}
`
	guard, err := WithGuard([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	// Every line stays where it was, so a failure names the line it did.
	lines, guarded := strings.Split(src, "\n"), strings.Split(string(guard), "\n")
	if !strings.HasPrefix(guarded[0], lines[0]) || !slices.Equal(guarded[1:len(lines)-1], lines[1:len(lines)-1]) {
		t.Errorf("the guard moved the lines of the source:\n%s", guard)
	}
	dir := t.TempDir()
	files := map[string][]byte{"go.mod": []byte("module example.com/p\n\ngo 1.22\n"), "main.go": guard}
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "p.exe")
	build := exec.CommandContext(context.Background(), "go", "build", "-buildvcs=false", "-o", bin, ".") // #nosec G204 -- bin is inside this test's temporary directory.
	build.Dir = dir
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("the program with the guard does not build: %v\n%s\n%s", err, out, guard)
	}
	cases := []struct {
		name  string
		limit string
		code  int
		want  string
	}{
		{"under the limit it stops", "16777216", ExitMemory, "gomagi: the mutant holds more than 16777216 bytes; stopping it"},
		{"above what it holds it ends", "1073741824", 0, "ended with 64"},
		{"a limit of 0 is none", "0", 0, "ended with 64"},
		{"no limit", "", 0, "ended with 64"},
		{"a limit that is no number is none", "lots", 0, "ended with 64"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			cmd := exec.CommandContext(context.Background(), bin) // #nosec G204 -- built above.
			cmd.Env = append(os.Environ(), EnvMemoryLimit+"="+c.limit)
			out, err := cmd.CombinedOutput()
			code := 0
			if exit, ok := errors.AsType[*exec.ExitError](err); ok {
				code = exit.ExitCode()
			} else if err != nil {
				t.Fatal(err)
			}
			if code != c.code || !strings.Contains(string(out), c.want) {
				t.Errorf("exit %d, output %q, want exit %d and %q", code, out, c.code, c.want)
			}
		})
	}
}

func TestWithGuardRejectsWhatHasNoPackageClause(t *testing.T) {
	t.Parallel()
	if _, err := WithGuard([]byte("func main() {}")); err == nil {
		t.Error("no error for a file without a package clause")
	}
}
