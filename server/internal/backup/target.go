// Package backup keeps an encrypted copy of a user's files somewhere else: a
// second disk, or any cloud rclone can reach (ADR 0019). Whoever holds the target
// sees only random names and random bytes.
package backup

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/keptbox/keptbox/server/internal/ids"
)

// A Target stores objects by name. Names are made here, from a narrow alphabet.
type Target interface {
	// List returns the names below prefix with their sizes.
	List(ctx context.Context, prefix string) (map[string]int64, error)
	// Put stores an object. If r fails, nothing must appear under that name.
	Put(ctx context.Context, name string, r io.Reader) error
	Get(ctx context.Context, name string) (io.ReadCloser, error)
	Delete(ctx context.Context, name string) error
}

var safeName = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._/-]*$`)

func checkName(name string) error {
	if !safeName.MatchString(name) || strings.Contains(name, "..") {
		return fmt.Errorf("invalid object name %q", name)
	}
	return nil
}

// Open returns the target for a spec from the server's settings: a folder
// ("/mnt/e/backup"), or "rclone:<remote>:<path>".
func Open(spec string) (Target, error) {
	if remote, ok := strings.CutPrefix(spec, "rclone:"); ok {
		if !strings.Contains(remote, ":") {
			return nil, fmt.Errorf("invalid rclone target %q: want rclone:remote:path", spec)
		}
		return &Rclone{Remote: strings.TrimRight(remote, "/")}, nil
	}
	if !filepath.IsAbs(spec) {
		return nil, fmt.Errorf("invalid backup target %q: want an absolute path or rclone:remote:path", spec)
	}
	return &Folder{Dir: filepath.Clean(spec)}, nil
}

// Folder is a target on a mounted disk. Somebody else may be able to write there, so no link in it leads out of it.
type Folder struct{ Dir string }

func (f *Folder) List(ctx context.Context, prefix string) (map[string]int64, error) {
	out := map[string]int64{}
	base := filepath.Join(f.Dir, filepath.FromSlash(prefix))
	err := filepath.WalkDir(base, func(p string, de os.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if de.Type().IsRegular() && !strings.HasPrefix(de.Name(), ".tmp-") {
			fi, err := de.Info()
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(f.Dir, p)
			if err != nil {
				return err
			}
			out[filepath.ToSlash(rel)] = fi.Size()
		}
		return nil
	})
	return out, err
}

func (f *Folder) Put(ctx context.Context, name string, r io.Reader) error {
	if err := checkName(name); err != nil {
		return err
	}
	if err := os.MkdirAll(f.Dir, 0o750); err != nil {
		return err
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	p := filepath.FromSlash(name)
	if err := root.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	part := filepath.Join(filepath.Dir(p), ".tmp-"+ids.New())
	tmp, err := root.OpenFile(part, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer root.Remove(part)
	_, err = io.Copy(tmp, r)
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return root.Rename(part, p)
}

func (f *Folder) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return root.Open(filepath.FromSlash(name))
}

func (f *Folder) Delete(ctx context.Context, name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(filepath.FromSlash(name))
}

// Rclone is a target reached through the rclone program, which follows the
// providers' APIs so that KeptBox does not have to (ADR 0005). The remote comes
// from the server's settings, object names from here, and no shell is involved.
type Rclone struct {
	Remote string
	Binary string // "rclone" if empty
	// Staging is a folder for sending objects in batches; empty sends them one by one.
	Staging string
}

// polite keeps to what providers allow. Each rclone starts from nothing, so these only hold within
// one run of it: the reason for sending in batches.
var polite = []string{"--tpslimit", "6", "--tpslimit-burst", "6", "--low-level-retries", "20", "--retries", "5", "--retries-sleep", "20s"}

func (c *Rclone) command(ctx context.Context, args ...string) *exec.Cmd {
	bin := c.Binary
	if bin == "" {
		bin = "rclone"
	}
	return exec.CommandContext(ctx, bin, args...)
}

func (c *Rclone) path(name string) string { return c.Remote + "/" + name }

func (c *Rclone) List(ctx context.Context, prefix string) (map[string]int64, error) {
	var stderr bytes.Buffer
	cmd := c.command(ctx, "lsf", "--recursive", "--files-only", "--format", "sp", "--separator", "\t", c.path(prefix))
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	out := map[string]int64{}
	lines := bufio.NewScanner(stdout)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	for lines.Scan() {
		size, name, ok := strings.Cut(lines.Text(), "\t")
		if !ok {
			continue
		}
		n, err := strconv.ParseInt(size, 10, 64)
		if err != nil {
			continue
		}
		out[strings.TrimRight(prefix, "/")+"/"+name] = n
	}
	if err := cmd.Wait(); err != nil {
		if strings.Contains(stderr.String(), "directory not found") {
			return map[string]int64{}, nil // nothing stored yet
		}
		return nil, fmt.Errorf("rclone lsf: %w: %s", err, tail(stderr.String()))
	}
	return out, lines.Err()
}

// Put sends r to rclone. If r fails, rclone is killed rather than told the
// stream has ended, which would store what it got so far as the whole object.
func (c *Rclone) Put(ctx context.Context, name string, r io.Reader) error {
	if err := checkName(name); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var stderr bytes.Buffer
	cmd := c.command(ctx, append([]string{"rcat", c.path(name)}, polite...)...)
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if _, err := io.Copy(stdin, r); err != nil {
		cancel()
		cmd.Wait()
		c.Delete(context.WithoutCancel(ctx), name) // in case a part of it was stored
		return err
	}
	if err := stdin.Close(); err != nil {
		cmd.Wait()
		return err
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("rclone rcat: %w: %s", err, tail(stderr.String()))
	}
	return nil
}

type waitCloser struct {
	io.Reader
	cmd    *exec.Cmd
	cancel context.CancelFunc
}

func (w waitCloser) Close() error {
	w.cancel()
	w.cmd.Wait()
	return nil
}

func (c *Rclone) Get(ctx context.Context, name string) (io.ReadCloser, error) {
	if err := checkName(name); err != nil {
		return nil, err
	}
	if c.Staging != "" {
		if f, err := os.Open(filepath.Join(c.Staging, filepath.FromSlash(name))); err == nil {
			return f, nil // brought down by Fetch
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	cmd := c.command(ctx, "cat", c.path(name))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		cancel()
		return nil, err
	}
	return waitCloser{stdout, cmd, cancel}, nil
}

func (c *Rclone) Delete(ctx context.Context, name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	if out, err := c.command(ctx, "deletefile", c.path(name)).CombinedOutput(); err != nil {
		return fmt.Errorf("rclone deletefile: %w: %s", err, tail(string(out)))
	}
	return nil
}

// A Stager collects objects and sends them together. One rclone per object knows nothing of the
// one before it: it finds its way through the folders again, with its own requests and no pacing,
// and a provider like Google stops that soon. One rclone for many objects does not have that problem.
type Stager interface {
	CanStage() bool
	Stage(ctx context.Context, name string, r io.Reader) error
	// Flush sends what is staged, and tells how many bytes went so far. It can be called again.
	Flush(ctx context.Context, sent func(bytes int64)) error
	// Drop throws away what is staged.
	Drop()
}

func (c *Rclone) CanStage() bool { return c.Staging != "" }

func (c *Rclone) Stage(ctx context.Context, name string, r io.Reader) error {
	if err := checkName(name); err != nil {
		return err
	}
	p := filepath.Join(c.Staging, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	tmp := p + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o640)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp, p)
	}
	if err != nil {
		os.Remove(tmp) // a part must never go up as the object
	}
	return err
}

func (c *Rclone) Flush(ctx context.Context, sent func(int64)) error {
	args := append([]string{"copy", c.Staging, c.Remote, "--transfers", "4", "--checkers", "4", "--no-traverse",
		"--exclude", "*.part", "--use-json-log", "--stats", "3s", "--stats-log-level", "NOTICE"}, polite...)
	cmd := c.command(ctx, args...)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var last string
	lines := bufio.NewScanner(stderr)
	lines.Buffer(make([]byte, 64<<10), 1<<20)
	for lines.Scan() {
		var line struct {
			Msg   string `json:"msg"`
			Level string `json:"level"`
			Stats *struct {
				Bytes int64 `json:"bytes"`
			} `json:"stats"`
		}
		if json.Unmarshal(lines.Bytes(), &line) != nil {
			last = lines.Text()
			continue
		}
		if line.Stats != nil && sent != nil {
			sent(line.Stats.Bytes)
		}
		if line.Level == "error" {
			last = line.Msg
		}
	}
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("rclone copy: %w: %s", err, tail(last))
	}
	c.Drop()
	return nil
}

func (c *Rclone) Drop() {
	os.RemoveAll(c.Staging)
}

// A Fetcher brings objects down together, so that Get then finds them here.
type Fetcher interface {
	CanStage() bool
	Fetch(ctx context.Context, names []string) error
	Drop()
}

func (c *Rclone) Fetch(ctx context.Context, names []string) error {
	if err := os.MkdirAll(c.Staging, 0o750); err != nil {
		return err
	}
	list := filepath.Join(c.Staging, ".wanted")
	if err := os.WriteFile(list, []byte(strings.Join(names, "\n")+"\n"), 0o640); err != nil {
		return err
	}
	defer os.Remove(list)
	args := append([]string{"copy", c.Remote, c.Staging, "--files-from", list, "--transfers", "4", "--no-traverse"}, polite...)
	if out, err := c.command(ctx, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("rclone copy: %w: %s", err, tail(string(out)))
	}
	return nil
}

// A Spaced target can say how much room it has. Not every provider can.
type Spaced interface {
	Space(ctx context.Context) (free, total int64, ok bool)
}

func (c *Rclone) Space(ctx context.Context) (free, total int64, ok bool) {
	// The remote is what comes before the path: "gdrive:" of gdrive:KeptBox, ":local:" of :local:/x.
	from := 0
	if strings.HasPrefix(c.Remote, ":") {
		from = 1
	}
	cut := strings.Index(c.Remote[from:], ":")
	if cut < 0 {
		return 0, 0, false
	}
	out, err := c.command(ctx, "about", "--json", c.Remote[:from+cut+1]).Output()
	if err != nil {
		return 0, 0, false
	}
	var about struct {
		Total *int64 `json:"total"`
		Free  *int64 `json:"free"`
	}
	if json.Unmarshal(out, &about) != nil || about.Free == nil {
		return 0, 0, false
	}
	if about.Total != nil {
		total = *about.Total
	}
	return *about.Free, total, true
}

func (f *Folder) Space(context.Context) (free, total int64, ok bool) {
	free, ok = freeSpace(f.Dir)
	if ok {
		total = totalSpace(f.Dir)
	}
	return free, total, ok
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	if len(s) > 300 {
		s = s[len(s)-300:]
	}
	return s
}
