package desktop

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"syscall"
	"time"
)

// The file manager asks this program what each file is on a socket of the person's own (K1815, ADR 0046).
// One JSON object a line, both ways:
//
//	→ {"op":"folders","folders":["/home/ada/KeptBox"]}   sent first, and again when the kept folders change
//	← {"op":"mark","path":"/home/ada/KeptBox/a.txt"}
//	→ {"op":"mark","path":"/home/ada/KeptBox/a.txt","mark":"kept"}
//	→ {"op":"changed","path":"/home/ada/KeptBox"}        marks in it may have changed: ask again
//
//	← {"op":"show"}                                      the window brought up (a second KeptBox started)
//	→ {"op":"ok"}
//	← {"op":"open","path":"/home/ada/KeptBox/a.txt","see":"share"}   the web app opened there (K1817):
//	→ {"op":"ok"}                                                    "web", "share" or "versions"
//	← {"op":"sync"}                                      a pass now
//	→ {"op":"ok"}
//
// A mark with on_demand allows "keep" and "free" with the same path.
// Marks are the Mark* constants. Anything else asked is answered {"op":"error","error":"..."}.
type message struct {
	OnDemand bool     `json:"on_demand,omitempty"`
	Op       string   `json:"op"`
	Path     string   `json:"path,omitempty"`
	Mark     *string  `json:"mark,omitempty"`
	Folders  []string `json:"folders,omitempty"`
	See      string   `json:"see,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// maxLine bounds one line asked: a path is at most 4096 bytes on Linux.
const maxLine = 16 << 10

// maxAsking bounds the connections at once: a file manager or two, the context menu's runs.
const maxAsking = 32

// ErrRunning is a socket another KeptBox is answering on: this one does not take it over.
var ErrRunning = errors.New("another KeptBox is running")

// SocketPath is where the socket is: in the person's runtime folder, which only they can enter.
func SocketPath() (string, error) {
	run := os.Getenv("XDG_RUNTIME_DIR")
	if run == "" || !filepath.IsAbs(run) {
		return "", errors.New("XDG_RUNTIME_DIR is not set: no socket for the file manager")
	}
	return filepath.Join(run, "keptbox", "desktop.sock"), nil
}

// ServeMarks answers on the socket at sock until ctx ends.
func (c *Client) ServeMarks(ctx context.Context, sock string) error {
	l, err := Listen(sock)
	if err != nil {
		return err
	}
	return c.Serve(ctx, l)
}

// Serve answers on l, from Listen, until ctx ends, and then takes the socket away.
func (c *Client) Serve(ctx context.Context, l net.Listener) error {
	sock := l.Addr().String()
	go func() {
		<-ctx.Done()
		l.Close()
	}()
	defer os.Remove(sock)
	slots := make(chan struct{}, maxAsking)
	for {
		conn, err := l.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		if !samePerson(conn) {
			conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
		default:
			conn.Close() // too many at once
			continue
		}
		go func() {
			defer func() { <-slots }()
			c.answer(ctx, conn)
		}()
	}
}

// Listen makes the socket: its folder the person's alone (0700, theirs, not a link), and an old socket
// left by a program that ended taken away, but not one another KeptBox answers on (ErrRunning).
func Listen(sock string) (net.Listener, error) {
	dir := filepath.Dir(sock)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return nil, err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !fi.IsDir() || !ok || int(st.Uid) != os.Getuid() || fi.Mode().Perm()&0o077 != 0 {
		return nil, fmt.Errorf("%s is not this person's own folder: no socket there", dir)
	}
	if fi, err := os.Lstat(sock); err == nil {
		if fi.Mode()&fs.ModeSocket == 0 {
			return nil, fmt.Errorf("%s is there and is not a socket", sock)
		}
		if conn, err := net.DialTimeout("unix", sock, time.Second); err == nil {
			conn.Close()
			return nil, ErrRunning
		}
		if err := os.Remove(sock); err != nil {
			return nil, err
		}
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	l.(*net.UnixListener).SetUnlinkOnClose(false) // removed by ServeMarks, only once it is its own
	if err := os.Chmod(sock, 0o600); err != nil {
		l.Close()
		return nil, err
	}
	return l, nil
}

// samePerson is a connection from a program of this person: the system says who is at the other end.
func samePerson(conn net.Conn) bool {
	uc, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	var cerr error
	if err := raw.Control(func(fd uintptr) {
		cred, cerr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cerr != nil {
		return false
	}
	return int(cred.Uid) == os.Getuid()
}

// answer is one connection: what it asks answered, what changes told, until either side ends it. The
// program never waits for it: what changes only sets a flag its writer reads (at most one "changed" a kept
// folder, however many changes); its answers wait for the writer, and the writer for at most 5 s.
func (c *Client) answer(ctx context.Context, conn net.Conn) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	defer conn.Close()
	replies := make(chan message, 64)
	poke := make(chan struct{}, 1)
	var mu sync.Mutex
	changed := map[string]bool{}
	nudge := func() {
		select {
		case poke <- struct{}{}:
		default: // already nudged
		}
	}
	c.hearMarks(ctx, func(root string) {
		mu.Lock()
		changed[root] = true
		mu.Unlock()
		nudge()
	}, func(Status) { nudge() }) // the kept folders may have changed
	go func() {
		defer conn.Close() // the reader ends too
		w := json.NewEncoder(conn)
		write := func(m message) bool {
			conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
			if w.Encode(m) != nil {
				cancel()
				return false
			}
			return true
		}
		told := c.roots()
		if !write(message{Op: "folders", Folders: append([]string{}, told...)}) {
			return
		}
		for {
			select {
			case <-ctx.Done():
				return
			case m := <-replies:
				if !write(m) {
					return
				}
			case <-poke:
				if now := c.roots(); !slices.Equal(now, told) {
					told = now
					if !write(message{Op: "folders", Folders: append([]string{}, now...)}) {
						return
					}
				}
				mu.Lock()
				roots := make([]string, 0, len(changed))
				for r := range changed {
					roots = append(roots, r)
				}
				clear(changed)
				mu.Unlock()
				for _, r := range roots {
					if !write(message{Op: "changed", Path: r}) {
						return
					}
				}
			}
		}
	}()
	reply := func(m message) bool {
		select {
		case replies <- m:
			return true
		case <-ctx.Done():
			return false
		}
	}
	lines := bufio.NewScanner(conn)
	lines.Buffer(make([]byte, 4096), maxLine)
	for lines.Scan() {
		var m message
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			if !reply(message{Op: "error", Error: "not JSON"}) {
				return
			}
			continue
		}
		var r message
		switch m.Op {
		case "mark":
			mark := c.Mark(m.Path)
			e, _, _ := c.demandPath(m.Path)
			r = message{Op: "mark", Path: m.Path, Mark: &mark, OnDemand: e != nil}
		case "keep", "free":
			r = message{Op: "ok"}
			if err := c.SetKept(ctx, m.Path, m.Op == "keep"); err != nil {
				r = message{Op: "error", Error: err.Error()}
				if c.ActionError != nil && !errors.Is(err, errNoDemand) {
					c.ActionError(err)
				}
			}
		case "show":
			if c.Show != nil {
				c.Show()
			}
			r = message{Op: "ok"}
		case "open":
			r = message{Op: "ok"}
			if addr, err := c.WebAddress(m.Path, m.See); err != nil {
				r = message{Op: "error", Error: err.Error()}
			} else if c.OpenURL != nil {
				c.OpenURL(addr)
			}
		case "sync":
			c.SyncNow()
			r = message{Op: "ok"}
		default:
			r = message{Op: "error", Error: "unknown op"}
		}
		if !reply(r) {
			return
		}
	}
}

// Ask asks the KeptBox answering on sock to do op, and waits for its "ok".
func Ask(sock, op string) error { return AskAbout(sock, op, "", "") }

// AskAbout is Ask with a path and what to see of it.
func AskAbout(sock, op, p, see string) error {
	conn, err := net.DialTimeout("unix", sock, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	if err := json.NewEncoder(conn).Encode(message{Op: op, Path: p, See: see}); err != nil {
		return err
	}
	dec := json.NewDecoder(conn)
	for {
		var m message
		if err := dec.Decode(&m); err != nil {
			return err
		}
		switch m.Op {
		case "ok":
			return nil
		case "error":
			return errors.New(m.Error)
		}
	}
}
