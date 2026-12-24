//go:build !windows

package desktop

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
)

// onItsOwn has a program go on when the one that started it, or its terminal, ends.
func onItsOwn(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

// keepOpenFiles has what was open when this program started stay with it, and not go on to the programs it starts.
func keepOpenFiles() {
	open, _ := os.ReadDir("/dev/fd")
	for _, f := range open {
		if fd, err := strconv.Atoi(f.Name()); err == nil && fd > 2 {
			syscall.CloseOnExec(fd)
		}
	}
}
