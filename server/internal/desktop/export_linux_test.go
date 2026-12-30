package desktop

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
)

func (e *Engine) Keep(ctx context.Context, p string, on bool) error {
	return e.availability(ctx, p, on)
}

func (e *Engine) Fetch(ctx context.Context, p string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fetch(ctx, p)
}

// Exercise the kernel callbacks without needing a mount in the test runner.
func (e *Engine) View() fuse.RawFileSystem {
	return e.ViewWithLink(os.Link)
}
func (e *Engine) ViewWithLink(link func(string, string) error) fuse.RawFileSystem {
	return fs.NewNodeFS(&diskNode{e: e, link: link, changed: func() {}, dev: device(e.F.Local)}, &fs.Options{})
}

func (c *Client) WithoutMount(fail error) {
	c.mountView = func(e *Engine) error {
		if fail != nil {
			return fail
		}
		dir, err := e.backingDir()
		if err != nil {
			return err
		}
		e.unmount = dir.Close
		return nil
	}
}

func (e *Engine) Space(free, total int64) {
	e.space = func(string) (int64, int64, error) { return free, total, nil }
}

type fullDisk struct{ *os.File }

func (w fullDisk) Write(b []byte) (int, error) {
	n, _ := w.File.Write(b[:len(b)/2])
	return n, syscall.ENOSPC
}
func (e *Engine) FillDisk(state bool) {
	e.tempWriter = func(f *os.File) io.Writer {
		if strings.HasPrefix(filepath.Base(f.Name()), ".state-") == state {
			return fullDisk{f}
		}
		return f
	}
}

func (c *Client) SimulateMount(info string, probe func(string) (os.FileInfo, error), detach func(string) error) {
	c.recoverView = func(p string) error { return checkMount(p, info, probe, detach) }
}

var BatteryIn = batteryIn

var SystemFolders = systemFolders
