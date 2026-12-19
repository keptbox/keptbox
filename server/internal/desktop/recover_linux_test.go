package desktop_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestRecoverOnlyOurDeadMount(t *testing.T) {
	w := newWorld(t)
	w.local = filepath.Join(t.TempDir(), "a folder")
	w.write("keep", "unsent")
	w.upload(w.synced, "online", "server")
	c := demandClient(t, w)
	c.WithoutMount(nil)
	root := strings.ReplaceAll(w.local, " ", "\\040")
	info := fmt.Sprintf("44 33 0:2 / %s rw - fuse.keptbox KeptBox rw,user_id=%d,group_id=1", root, os.Getuid())
	down := true
	calls := 0
	probe := func(p string) (os.FileInfo, error) {
		if down {
			return nil, &os.PathError{Path: p, Op: "stat", Err: syscall.ENOTCONN}
		}
		return os.Lstat(p)
	}
	detach := func(p string) error {
		calls++
		if p != w.local {
			t.Fatal(p)
		}
		down = false
		return nil
	}
	for _, bad := range []string{strings.Replace(info, "fuse.keptbox", "fuse.other", 1), strings.Replace(info, root, root+"2", 1), strings.Replace(info, "user_id=", "user_id=99", 1)} {
		c.SimulateMount(bad, probe, detach)
		c.Pass(w.ctx)
		if calls != 0 || c.Status().State != desktop.Trouble {
			t.Fatal(bad, c.Status())
		}
	}
	c.SimulateMount(info, os.Lstat, detach)
	c.Pass(w.ctx)
	if calls != 0 || c.Status().State != desktop.Trouble {
		t.Fatal("live mount disturbed")
	}
	c.SimulateMount(info, probe, func(string) error { return errors.New("busy") })
	c.Pass(w.ctx)
	if c.Status().State != desktop.Trouble || len(w.there()) != 1 {
		t.Fatal(c.Status())
	}
	c.SimulateMount(info, probe, detach)
	c.Pass(w.ctx)
	if calls != 1 || c.Status().State != desktop.Idle || w.here()["keep"] != "unsent" || w.there()["keep"] != "unsent" || c.Mark(filepath.Join(w.local, "online")) != desktop.MarkOnline {
		t.Fatal(c.Status(), w.here())
	}
}

// The child opens its own mount. SIGKILL leaves the kernel endpoint behind.
func TestKilledMountRestarts(t *testing.T) {
	if settings := os.Getenv("KEPT_MOUNT_CHILD"); settings != "" {
		c, err := desktop.Open(settings)
		if err != nil {
			t.Fatal(err)
		}
		c.Pass(t.Context())
		if c.Status().State != desktop.Idle {
			t.Fatal(c.Status())
		}
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
		return
	}
	dev, err := os.OpenFile("/dev/fuse", os.O_RDWR, 0)
	if err != nil {
		t.Skip(err)
	}
	dev.Close()
	if _, err := exec.LookPath("fusermount3"); err != nil {
		if _, err := exec.LookPath("fusermount"); err != nil {
			t.Skip("no fusermount3 or fusermount here: mounting needs one")
		}
	}
	w := newWorld(t)
	w.write("keep", "original")
	c := demandClient(t, w)
	// The in-memory test keyring does not cross a process boundary.
	settings := c.Settings()
	settings.InKeyring = false
	data, err := json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.SettingsFile(), data, 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestKilledMountRestarts$")
	child.Env = append(os.Environ(), "KEPT_MOUNT_CHILD="+c.SettingsFile())
	data, err = child.CombinedOutput()
	if err == nil || child.ProcessState == nil || child.ProcessState.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
		t.Fatalf("%s %v", data, err)
	}
	if _, err := os.Stat(w.local); !errors.Is(err, syscall.ENOTCONN) {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if c.Status().State != desktop.Idle || w.here()["keep"] != "original" {
		t.Fatal(c.Status())
	}
}
