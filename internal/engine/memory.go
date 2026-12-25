package engine

import "github.com/nao1215/gomagi/internal/gotool"

const (
	// defaultMemory is the most a test process may hold unless the run
	// says otherwise, and leastMemory the least the default goes down to.
	defaultMemory = 4096 << 20
	leastMemory   = 512 << 20
)

// DefaultMemoryLimit returns the memory limit of a test process, in bytes,
// for a run with workers workers that names none: 4096 MiB, or less where
// the machine or the container cannot hold that much for every worker at
// once. A mutant compiled on its own has no count of its runs to stop it,
// so one that allocates without end grows to the limit. With the limit
// above what the container allows, the kernel killed a process of the run
// instead, gomagi itself or a build among them.
func DefaultMemoryLimit(workers int) uint64 {
	return memoryLimitFor(gotool.MemoryTotal(), workers)
}

func memoryLimitFor(total uint64, workers int) uint64 {
	if total == 0 {
		return defaultMemory
	}
	return min(defaultMemory, max(leastMemory, total/uint64(max(workers, 1))))
}
