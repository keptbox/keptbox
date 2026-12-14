package machine

import (
	"os"
	"path/filepath"
	"testing"
)

// The memory is the machine's, or a container's limit when that is less; "max" is no limit.
func TestMemoryReadsTheMachineAndTheContainersLimit(t *testing.T) {
	dir := t.TempDir()
	meminfo := filepath.Join(dir, "meminfo")
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(meminfo, "MemFree:  100 kB\nMemTotal:       16303428 kB\nMemAvailable: 1 kB\n")
	limit := filepath.Join(dir, "memory.max")
	if got := memoryFrom(meminfo, []string{limit}); got != 16303428<<10 {
		t.Errorf("without a limit: %d", got)
	}
	write(limit, "max\n")
	if got := memoryFrom(meminfo, []string{limit}); got != 16303428<<10 {
		t.Errorf("limit max: %d", got)
	}
	write(limit, "2147483648\n")
	if got := memoryFrom(meminfo, []string{limit}); got != 2<<30 {
		t.Errorf("a 2 GB container: %d", got)
	}
	write(limit, "9223372036854771712\n") // cgroup v1 with no limit
	if got := memoryFrom(meminfo, []string{limit}); got != 16303428<<10 {
		t.Errorf("cgroup v1 unlimited: %d", got)
	}
	if got := memoryFrom(filepath.Join(dir, "none"), nil); got != 0 {
		t.Errorf("nothing to read: %d", got)
	}
}

func TestMemoryIsReadOnLinux(t *testing.T) {
	if _, err := os.Stat("/proc/meminfo"); err != nil {
		t.Skip("no /proc/meminfo here")
	}
	if got := Memory(); got < 64<<20 {
		t.Fatalf("memory %d", got)
	}
}
