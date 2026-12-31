package drive_test

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// What is opened and what is said of it are of the same file: a client that goes on with a download by the hash would put two together.
func TestWhatIsSaidOfAnOpenedFileIsOfItsContent(t *testing.T) {
	for _, c := range []struct {
		name    string
		changes func(e *env, n drive.Node, turn int) // before the file is opened for the turn-th time
		holds   string
		unsure  bool
	}{
		{"as it was", func(*env, drive.Node, int) {}, "old!", false},
		{"replaced meanwhile", func(e *env, _ drive.Node, turn int) {
			if turn == 1 {
				e.upload(e.root, "file.txt", "new!", "replace")
			}
		}, "new!", false},
		{"replaced each time", func(e *env, _ drive.Node, turn int) {
			e.upload(e.root, "file.txt", fmt.Sprintf("no %d", turn), "replace")
		}, "no 4", true},
		{"changed on the disk, and the list does not say so yet", func(e *env, _ drive.Node, turn int) {
			if turn == 1 {
				time.Sleep(10 * time.Millisecond) // the file's time moves in steps of up to 4 ms
				p := filepath.Join(e.cfg.FilesDir(), e.user.Username, "file.txt")
				if err := os.WriteFile(p, []byte("own!"), 0o600); err != nil {
					e.t.Fatal(err)
				}
			}
		}, "own!", true},
		{"renamed meanwhile", func(e *env, n drive.Node, turn int) {
			if turn == 1 {
				if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{Name: new("other.txt")}); err != nil {
					e.t.Fatal(err)
				}
			}
		}, "old!", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			n := e.upload(e.root, "file.txt", "old!", "")
			turn, busy := 0, false
			defer drive.AtOpening(func(string) {
				if busy {
					return // what the change itself opens
				}
				busy = true
				turn++
				c.changes(e, n, turn)
				busy = false
			})()
			f, got, err := e.d.Open(e.ctx, e.user.ID, n.ID)
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			b, err := io.ReadAll(f)
			if err != nil || string(b) != c.holds || got.Unsure != c.unsure {
				t.Fatalf("%q, unsure %v, %v", b, got.Unsure, err)
			}
			if c.unsure {
				if got.ContentHash != nil {
					t.Fatal("a hash that is not of it")
				}
				return
			}
			now, err := e.d.Get(e.ctx, e.user.ID, n.ID)
			if err != nil || got.ContentHash == nil || *got.ContentHash != *now.ContentHash || got.Rev != now.Rev {
				t.Fatalf("%+v, and the list has %+v, %v", got, now, err)
			}
		})
	}
}
