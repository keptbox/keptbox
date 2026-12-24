//go:build linux || darwin

package desktop_test

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"os"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The Finder's part is always there: it marks nothing until the person asks for marks, and nothing more once they do not want them.
func TestTheFinderHearsOfFoldersWhenMarksAreAskedFor(t *testing.T) {
	desktop.MarksWhenAsked(t, true)
	w, c, _ := signedInWithAFolder(t)
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	sock := shortSocket(t)
	go c.ServeMarks(ctx, sock)
	eventually(t, "the socket", func() bool { _, err := os.Stat(sock); return err == nil })
	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lines := bufio.NewScanner(conn)
	folders := func(when string, want int) {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(5 * time.Second))
		for lines.Scan() {
			var m struct {
				Op      string
				Folders []string
			}
			json.Unmarshal(lines.Bytes(), &m)
			if m.Op != "folders" {
				continue
			}
			if len(m.Folders) != want {
				t.Fatalf("%s: %v", when, m.Folders)
			}
			return
		}
		t.Fatalf("%s: nothing said", when)
	}
	folders("at first", 0)
	c.SetInFileManager(true)
	folders("asked for", 1)
	c.SetInFileManager(false)
	folders("no longer", 0)
}
