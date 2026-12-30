package desktop_test

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// The folder is on a disk that is unplugged in the middle of a pass, and its empty mount point is left in its place. The pass ends and says
// so. It does not ask whether the files are to be deleted on the server, puts nothing where the disk was, and all goes on once it is back.
func TestADiskThatGoesDuringAPassIsNotAFolderEmptied(t *testing.T) {
	for _, at := range []string{"prepare", "list", "bring", "place", "trash", "rename", "delete"} {
		t.Run(at, func(t *testing.T) {
			w := newWorld(t)
			w.write("a.txt", "one")
			w.write("Sub/b.txt", "two")
			w.write("Sub/Deep/c.txt", "three")
			for i := range 20 { // or one that goes there would be many
				w.write(fmt.Sprintf("Sub/%d.txt", i), fmt.Sprint(i))
			}
			w.sync()
			sub, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "From the server", false)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := w.d.Mkdir(w.ctx, w.user.ID, sub.ID, "In it", false); err != nil {
				t.Fatal(err)
			}
			switch at {
			case "place":
				w.upload(sub, "new.txt", "from the server")
			case "trash", "delete":
				w.trashThere("Sub/b.txt")
			case "rename":
				n, ok := w.find("Sub/b.txt")
				if _, err := w.d.Update(w.ctx, w.user.ID, n.ID, n.Rev, drive.Change{ParentID: &sub.ID}); !ok || err != nil {
					t.Fatal(ok, err)
				}
			}
			before := w.there()
			went := false
			w.e.SetMeanwhile(func(now string) {
				if now != at || went {
					return
				}
				went = true
				if err := errors.Join(os.Rename(w.local, w.local+"-away"), os.Mkdir(w.local, 0o755)); err != nil {
					t.Fatal(err)
				}
			})
			for pass := range 2 { // the one it goes in, and the next while it is away
				rep, err := w.e.Sync(w.ctx)
				if errors.Is(err, desktop.ErrManyGone) {
					t.Fatalf("pass %d asks whether all is to be deleted", pass)
				}
				if said := strings.Join(rep.Problems, "\n"); (err == nil || !strings.Contains(err.Error(), "disk is connected")) && !strings.Contains(said, "disk is connected") {
					t.Errorf("pass %d: it says %v, %q", pass, err, said)
				}
				if left, _ := os.ReadDir(w.local); len(left) > 0 {
					t.Errorf("pass %d: where the disk was: %v", pass, left)
				}
			}
			if !went {
				t.Fatal("the disk stayed")
			}
			if err := errors.Join(os.Remove(w.local), os.Rename(w.local+"-away", w.local)); err != nil {
				t.Fatal(err)
			}
			w.sync()
			if got := w.there(); len(got) != len(before) {
				t.Errorf("on the server: %v, before %v", got, before)
			}
			if _, err := os.Stat(filepath.Join(w.local, "From the server", "In it")); err != nil {
				t.Error("what was new on the server did not come:", err)
			}
		})
	}
}

// Folders alone say nothing: an earlier version could make one of them where the disk was.
func TestAFolderAloneIsNotTheDisk(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "one")
	w.write("Sub/b.txt", "two")
	w.sync()
	if err := errors.Join(os.Rename(w.local, w.local+"-away"), os.MkdirAll(filepath.Join(w.local, "Sub"), 0o755)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.Sync(w.ctx); err == nil || !strings.Contains(err.Error(), "disk is connected") {
		t.Errorf("it says %v", err)
	}
	if err := os.WriteFile(filepath.Join(w.local, "Sub", "b.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := w.e.Sync(w.ctx); err != nil && strings.Contains(err.Error(), "disk is connected") {
		t.Errorf("only the engine's own folder was deleted: %v", err)
	}
}
