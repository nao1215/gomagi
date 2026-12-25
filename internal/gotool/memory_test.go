package gotool

import (
	"errors"
	"testing"
)

// TestMemoryTotal: the memory a process may use is the smallest limit of
// its control groups, up to the root, and the machine's when none sets one.
func TestMemoryTotal(t *testing.T) {
	t.Parallel()
	const meminfo = "MemTotal:       16000000 kB\nMemFree:        1000 kB\n"
	cases := []struct {
		name  string
		files map[string]string
		want  uint64
	}{
		{"no limit", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/user.slice/a.scope\n", "/sys/fs/cgroup/user.slice/a.scope/memory.max": "max\n", "/sys/fs/cgroup/user.slice/memory.max": "max\n"}, 16000000 << 10},
		{"limit of the scope", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/user.slice/a.scope\n", "/sys/fs/cgroup/user.slice/a.scope/memory.max": "3221225472\n", "/sys/fs/cgroup/user.slice/memory.max": "max\n"}, 3 << 30},
		{"limit of a parent", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/user.slice/a.scope\n", "/sys/fs/cgroup/user.slice/a.scope/memory.max": "max\n", "/sys/fs/cgroup/user.slice/memory.max": "2147483648\n"}, 2 << 30},
		{"a container sees its group as the root", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/\n", "/sys/fs/cgroup/memory.max": "1073741824\n"}, 1 << 30},
		{"cgroup v1", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "5:memory:/docker/x\n", "/sys/fs/cgroup/memory/memory.limit_in_bytes": "536870912\n"}, 512 << 20},
		{"cgroup v1 limit of a parent", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "5:cpu,memory:/parent/child\n", "/sys/fs/cgroup/memory/parent/child/memory.limit_in_bytes": "9223372036854771712\n", "/sys/fs/cgroup/memory/parent/memory.limit_in_bytes": "1073741824\n", "/sys/fs/cgroup/memory/memory.limit_in_bytes": "9223372036854771712\n"}, 1 << 30},
		{"a limit above the machine", map[string]string{"/proc/meminfo": meminfo, "/proc/self/cgroup": "0::/\n", "/sys/fs/cgroup/memory.max": "9223372036854771712\n"}, 16000000 << 10},
		{"nothing to read", nil, 0},
	}
	for _, c := range cases {
		read := func(path string) ([]byte, error) {
			s, ok := c.files[path]
			if !ok {
				return nil, errors.New("no such file")
			}
			return []byte(s), nil
		}
		if got := memoryTotal(read); got != c.want {
			t.Errorf("%s: memoryTotal = %d, want %d", c.name, got, c.want)
		}
	}
}
