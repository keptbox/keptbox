package desktop

import (
	"context"
	"errors"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/keptbox/keptbox/server/internal/winfs"
)

// On Windows a second KeptBox knows the first, and asks it to show its window, by a file and two events (ADR 0086). The Explorer's part asks
// what each file is on a pipe (ADR 0091).

// ErrRunning is another KeptBox of this person that runs already.
var ErrRunning = errors.New("another KeptBox is running")

// SocketPath is the file the running program holds, beside its settings.
func SocketPath() (string, error) {
	p, err := SettingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(p), "running"), nil
}

// running stands where the socket does elsewhere.
type running struct{ *winfs.One }

func (running) Accept() (net.Conn, error) { return nil, net.ErrClosed }
func (running) Addr() net.Addr            { return nil }

// Listen takes the place of the one running program, or answers ErrRunning.
func Listen(sock string) (net.Listener, error) {
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		return nil, err
	}
	one, err := winfs.Only(sock)
	if errors.Is(err, winfs.ErrHeld) {
		return nil, ErrRunning
	}
	if err != nil {
		return nil, err
	}
	return running{one}, nil
}

// Serve brings the window up each time a second KeptBox asks for it, and ends the program when an installer does.
func (c *Client) Serve(ctx context.Context, l net.Listener) error {
	one, ok := l.(running)
	if !ok {
		return errors.New("not made by Listen")
	}
	go c.answerExplorer(ctx)
	for ctx.Err() == nil {
		asked, err := one.Wait(500 * time.Millisecond)
		if err != nil {
			return err
		}
		switch {
		case asked == winfs.Show && c.Show != nil:
			c.Show()
		case asked == winfs.Quit && c.Quit != nil:
			c.Quit()
		}
	}
	return ctx.Err()
}

// answerExplorer tells the Explorer's part which folders are kept, while the person wants marks, and what each file in them is; and has the
// Explorer ask again about what it was told of that is something else now.
func (c *Client) answerExplorer(ctx context.Context) {
	name, err := winfs.PipeName()
	if err != nil {
		return
	}
	var mu sync.Mutex
	told := map[string]string{} // what the Explorer shows, or showed
	poke := make(chan struct{}, 1)
	nudge := func() {
		select {
		case poke <- struct{}{}:
		default:
		}
	}
	c.hearMarks(ctx, func(string) { nudge() }, func(Status) { nudge() })
	go winfs.Answer(ctx, name, func(p string) string {
		if !c.Settings().InFileManager {
			return ""
		}
		m := c.Mark(p)
		mu.Lock()
		if len(told) >= 50000 {
			clear(told) // asked again as they are shown
		}
		told[p] = m
		mu.Unlock()
		c.explorerAsked.Store(true)
		return m
	})
	var folders []string
	winfs.MarkFolders(nil)
	defer winfs.MarkFolders(nil)
	for {
		if now := c.marked(); !slices.Equal(now, folders) {
			if winfs.MarkFolders(now) == nil {
				folders = now
			}
			winfs.PlacesChanged()
		}
		mu.Lock()
		asked := maps.Clone(told)
		mu.Unlock()
		wanted := len(folders) > 0
		for p, was := range asked {
			now := ""
			if wanted {
				now = c.Mark(p)
			}
			if now == was {
				continue
			}
			mu.Lock()
			if now == "" {
				delete(told, p)
			} else {
				told[p] = now
			}
			mu.Unlock()
			winfs.Changed(p)
		}
		select {
		case <-ctx.Done():
			return
		case <-poke:
		}
		select { // a pass says many things a second
		case <-ctx.Done():
			return
		case <-time.After(500 * time.Millisecond):
		}
	}
}

// ExplorerAsks says whether the Explorer's part has asked since the start: it does once Windows has loaded it.
func (c *Client) ExplorerAsks() bool { return c.explorerAsked.Load() }

// Ask asks the running KeptBox to show its window: the one thing it can be asked here.
func Ask(sock, op string) error {
	if op != winfs.Show {
		return errors.New("no file manager socket on this system yet")
	}
	winfs.LetForward()
	return winfs.Call(sock, op)
}

// EndRunning has the running KeptBox of this person end, and waits for it: a new version takes its file's place then.
func EndRunning() error {
	sock, err := SocketPath()
	if err != nil {
		return err
	}
	return winfs.End(sock, 30*time.Second)
}

// AskAbout: none here.
func AskAbout(sock, op, p, see string) error {
	return errors.New("no file manager socket on this system yet")
}

// ServeMarks does nothing here.
func (c *Client) ServeMarks(ctx context.Context, sock string) error {
	return errors.New("no file manager socket on this system yet")
}
