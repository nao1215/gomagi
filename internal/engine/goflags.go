package engine

import (
	"fmt"
	"os"

	"github.com/nao1215/gomagi/internal/gotool"
)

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
	if err := os.Setenv("GOFLAGS", kept); err != nil {
		return fmt.Errorf("set GOFLAGS: %w", err)
	}
	return nil
}
