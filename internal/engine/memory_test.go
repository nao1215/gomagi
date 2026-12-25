package engine

import "testing"

// TestMemoryLimitFor: the default limit of a test process is 4096 MiB where
// every worker can hold that much at once, and the memory of the machine
// or of the container split among the workers where they cannot, with a
// floor that a test suite of ordinary size fits.
func TestMemoryLimitFor(t *testing.T) {
	t.Parallel()
	const mib = 1 << 20
	cases := []struct {
		total   uint64
		workers int
		want    uint64
	}{
		{0, 4, 4096 * mib},
		{64 << 30, 4, 4096 * mib},
		{16 << 30, 4, 4096 * mib},
		{7 << 30, 2, 3584 * mib},
		{3 << 30, 4, 768 * mib},
		{1 << 30, 8, 512 * mib},
		{3 << 30, 0, 3072 * mib},
	}
	for _, c := range cases {
		if got := memoryLimitFor(c.total, c.workers); got != c.want {
			t.Errorf("memoryLimitFor(%d, %d) = %d MiB, want %d MiB", c.total, c.workers, got/mib, c.want/mib)
		}
	}
}
