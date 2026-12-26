package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestGoflagsValueKeepsTheOverride: an empty GOFLAGS would bring back the
// flags that go env -w stored.
func TestGoflagsValueKeepsTheOverride(t *testing.T) {
	t.Parallel()
	if got := goflagsValue(""); got != " " {
		t.Errorf("goflagsValue of no flags = %q, want a space", got)
	}
	if got := goflagsValue("-tags=a"); got != "-tags=a" {
		t.Errorf("goflagsValue = %q", got)
	}
}

// TestDropCoverFlagsTakesTheFlagsGoEnvStored: with no GOFLAGS in the
// environment the go command takes the flags that go env -w stored. gomagi
// read the variable alone, so it asked for -covermode=count under a stored
// -race, which the go command refuses, and the GOFLAGS it sets for the go
// commands a test starts left the stored flags out.
func TestDropCoverFlagsTakesTheFlagsGoEnvStored(t *testing.T) {
	cases := []struct{ name, stored, set, want string }{
		{"stored flags are taken", "-race -tags=slow", "", "-race -tags=slow"},
		{"stored coverage is dropped", "-cover -tags=slow", "", "-tags=slow"},
		{"only coverage stored", "-cover", "", " "},
		{"the variable wins", "-race", "-tags=fast", "-tags=fast"},
		{"nothing stored", "", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "env")
			if err := os.WriteFile(file, []byte("GOFLAGS="+c.stored+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("GOENV", file)
			t.Setenv("GOFLAGS", c.set)
			if err := DropCoverFlags(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv("GOFLAGS"); got != c.want {
				t.Errorf("GOFLAGS = %q, want %q", got, c.want)
			}
		})
	}
}
