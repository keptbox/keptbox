package desktop

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

func recoverMount(root string) error {
	info, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	return checkMount(root, string(info), os.Lstat, func(p string) error {
		bin, err := exec.LookPath("fusermount3")
		if err != nil {
			bin, err = exec.LookPath("fusermount")
		}
		if err != nil {
			return err
		}
		out, err := exec.Command(bin, "-uz", "--", p).CombinedOutput()
		if err != nil {
			return fmt.Errorf("cannot detach the disconnected view at %s: %w. %s", p, err, strings.TrimSpace(string(out)))
		}
		return nil
	})
}

// A dead mount hides the directory. Only detach our own disconnected
// view at this exact path. Never remove or recreate the directory.
func checkMount(root, info string, stat func(string) (os.FileInfo, error), detach func(string) error) error {
	escaped := strings.NewReplacer("\\", "\\134", " ", "\\040", "\t", "\\011", "\n", "\\012").Replace(root)
	owner := "user_id=" + strconv.Itoa(os.Getuid())
	found, ours := false, false
	for line := range strings.SplitSeq(info, "\n") {
		left, right, ok := strings.Cut(line, " - ")
		fields := strings.Fields(left)
		if !ok || len(fields) < 6 || fields[4] != escaped {
			continue
		}
		if found {
			return errors.New("Several file systems are mounted here. Check the folder.")
		}
		found = true
		fs := strings.Fields(right)
		ours = fields[3] == "/" && len(fs) >= 3 && fs[0] == "fuse.keptbox" && fs[1] == "KeptBox" && strings.Contains(","+fs[2]+",", ","+owner+",")
	}
	_, err := stat(root)
	if !ours {
		return err
	}
	if err == nil {
		return errors.New("KeptBox is already mounted here. Close the other copy first.")
	}
	if !errors.Is(err, syscall.ENOTCONN) {
		return err
	}
	if err := detach(root); err != nil {
		return err
	}
	fi, err := stat(root)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return ErrNoFolder
	}
	return nil
}
