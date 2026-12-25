package gotool

import (
	"os"
	"path"
	"strconv"
	"strings"
)

// MemoryTotal returns how many bytes of memory this process and its
// children may hold together: the smallest limit of the control groups it
// is in, as a container or a systemd unit sets one, or else the memory of
// the machine. It returns 0 where neither can be read, as off Linux.
func MemoryTotal() uint64 {
	return memoryTotal(os.ReadFile)
}

func memoryTotal(read func(string) ([]byte, error)) uint64 {
	total := machineMemory(read)
	for _, file := range limitFiles(read) {
		b, err := read(file)
		if err != nil {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(string(b)), 10, 64)
		if err == nil && n > 0 && (total == 0 || n < total) {
			total = n
		}
	}
	return total
}

// machineMemory returns MemTotal of /proc/meminfo in bytes, or 0.
func machineMemory(read func(string) ([]byte, error)) uint64 {
	b, err := read("/proc/meminfo")
	if err != nil {
		return 0
	}
	for line := range strings.Lines(string(b)) {
		rest, ok := strings.CutPrefix(line, "MemTotal:")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(rest), "kB")), 10, 64)
		if err != nil {
			return 0
		}
		return n << 10
	}
	return 0
}

// limitFiles returns the files that hold the memory limits of the control
// groups of this process: memory.max of its group and of every group above
// it with cgroup v2, and memory.limit_in_bytes of the same groups under the
// memory controller with v1.
func limitFiles(read func(string) ([]byte, error)) []string {
	b, err := read("/proc/self/cgroup")
	if err != nil {
		return nil
	}
	var files []string
	for line := range strings.Lines(string(b)) {
		parts := strings.SplitN(strings.TrimSpace(line), ":", 3)
		if len(parts) != 3 {
			continue
		}
		switch {
		case parts[0] == "0" && parts[1] == "":
			for dir := path.Join("/sys/fs/cgroup", parts[2]); strings.HasPrefix(dir, "/sys/fs/cgroup"); dir = path.Dir(dir) {
				files = append(files, path.Join(dir, "memory.max"))
			}
		case strings.Contains(","+parts[1]+",", ",memory,"):
			// A group above can hold the limit, and a container sees its
			// own group at the root of the mount.
			const root = "/sys/fs/cgroup/memory"
			for dir := path.Join(root, parts[2]); strings.HasPrefix(dir, root); dir = path.Dir(dir) {
				files = append(files, path.Join(dir, "memory.limit_in_bytes"))
			}
		}
	}
	return files
}
