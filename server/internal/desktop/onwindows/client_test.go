//go:build windows

package onwindows

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The whole client, as the window runs it: the session kept by Windows, the folder watched, the server listened to.
func TestTheClient(t *testing.T) {
	w := begin(t)
	settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
	run := func(first bool) (*desktop.Client, func()) {
		c, err := desktop.Open(settings)
		if err != nil {
			t.Fatal(err)
		}
		c.Interval = time.Hour // nothing but what is heard starts a pass
		if first {
			if err := c.SignIn(t.Context(), os.Getenv("KEPT_TRY_SERVER"), "alice", "correct horse battery", ""); err != nil {
				t.Fatal(err)
			}
			if err := c.Choose(w.local, w.folder, "try"); err != nil {
				t.Fatal(err)
			}
		}
		ctx, stop := context.WithCancel(t.Context())
		over := make(chan struct{})
		go func() { c.Run(ctx); close(over) }()
		return c, func() { stop(); <-over }
	}
	until := func(what string, is func() bool) {
		t.Helper()
		for end := time.Now().Add(30 * time.Second); !is(); time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("never: " + what)
			}
		}
	}
	w.write("Belgeler/2026/rapor.txt", "first")
	c, stop := run(true)
	until("what was there is sent", func() bool { return w.node("Belgeler/2026/rapor.txt").ID != "" })
	until("a pass ends well", func() bool { return c.Status().State == desktop.Idle })
	time.Sleep(3 * time.Second) // what the pass itself wrote is heard and over

	before := c.Status().Last
	time.Sleep(5 * time.Second)
	if now := c.Status().Last; !now.Equal(before) {
		t.Errorf("passes go on with nothing changed: %v, %v", before, now)
	}

	file := w.node("Belgeler/2026/rapor.txt").ID
	if err := os.Rename(w.abs("Belgeler"), w.abs("Evrak")); err != nil {
		t.Fatalf("a folder that holds a folder cannot be renamed while KeptBox runs: %v", err)
	}
	until("the new name is there", func() bool { return w.node("Evrak/2026/rapor.txt").ID == file })
	w.write("Evrak/2026/yeni.txt", "deep in it")
	until("a new file deep in it is sent", func() bool { return w.node("Evrak/2026/yeni.txt").ID != "" })
	w.put("oradan.txt", "from there")
	until("what is new there comes", func() bool { b, _ := os.ReadFile(w.abs("oradan.txt")); return string(b) == "from there" })
	stop()

	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"token_in_keyring": true`) && !strings.Contains(string(b), `"token_in_keyring":true`) {
		t.Errorf("the session is not kept by Windows: %s", b)
	}
	w.write("kapalıyken.txt", "while it was closed")
	c, stop = run(false)
	defer stop()
	if c.Status().State == desktop.SignedOut {
		t.Fatal("signed out by starting again")
	}
	until("what changed while it was closed is sent", func() bool { return w.node("kapalıyken.txt").ID != "" })
	if len(c.Status().Folders) != 1 {
		t.Errorf("%+v", c.Status().Folders)
	}
}
