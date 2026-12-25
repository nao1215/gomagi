package engine

import (
	"fmt"
	"os"

	"github.com/nao1215/gomagi/internal/gotool"
)

// goflagsValue returns the value to set GOFLAGS to for the flags kept: a
// space when none is left, as the go command reads an empty GOFLAGS as
// unset and takes the flags that go env -w stored, which the variable of
// the user had overridden.
func goflagsValue(kept string) string {
	if kept == "" {
		return " "
	}
	return kept
}

// DropCoverFlags takes the flags that ask for coverage, such as -cover,
// out of this process's GOFLAGS, for the go commands it starts and the
// tests they run. gomagi measures coverage itself, in one build of each
// package. With -cover in GOFLAGS every other build was instrumented too,
// and the packages were loaded from instrumented sources, in which no
// mutant was found.
func DropCoverFlags() error {
	flags, ok := os.LookupEnv("GOFLAGS")
	if !ok {
		return nil
	}
	kept := gotool.WithoutCover(flags)
	if kept == flags {
		return nil
	}
	if err := os.Setenv("GOFLAGS", goflagsValue(kept)); err != nil {
		return fmt.Errorf("set GOFLAGS: %w", err)
	}
	return nil
}
