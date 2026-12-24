package desktop

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// battery asks macOS's own pmset. Its first line is: Now drawing from 'Battery Power'; the batteries are below.
func battery() (has, on bool) {
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	out, err := exec.CommandContext(ctx, "/usr/bin/pmset", "-g", "batt").Output()
	first, all, _ := strings.Cut(string(out), "\n")
	return err == nil && strings.Contains(all, "InternalBattery"), err == nil && strings.Contains(first, "'Battery Power'")
}
