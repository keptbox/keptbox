// Package machine says what the computer, or the container on it, has to give.
package machine

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

// Memory is how much memory KeptBox may use here, in bytes: the machine's, or less when a container's limit
// says so; 0 when neither can be read (not Linux).
func Memory() int64 {
	return memoryFrom("/proc/meminfo", []string{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory/memory.limit_in_bytes"})
}

func memoryFrom(meminfo string, limits []string) int64 {
	total := int64(0)
	if f, err := os.Open(meminfo); err == nil {
		s := bufio.NewScanner(f)
		for s.Scan() {
			fields := strings.Fields(s.Text())
			if len(fields) >= 2 && fields[0] == "MemTotal:" {
				if kb, err := strconv.ParseInt(fields[1], 10, 64); err == nil && kb > 0 {
					total = kb << 10
				}
				break
			}
		}
		f.Close()
	}
	for _, p := range limits {
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		// "max" or cgroup v1's near 2^63 when there is no limit.
		if n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64); err == nil && n > 0 && (total == 0 || n < total) {
			total = n
		}
	}
	return total
}
