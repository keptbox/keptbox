package drive_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// A disk with the data folder of another server, or of this one from before, shows the files in it and nothing of its database.
func TestADiskHidesTheStateOfAnotherServer(t *testing.T) {
	e, disk := setupRoots(t)
	other := config.Config{DataDir: filepath.Join(disk, "old server")}
	if err := other.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	for p, text := range map[string]string{other.DBPath(): "keys", filepath.Join(other.FilesDir(), "a.txt"): "mine", filepath.Join(disk, "Films", ".kept", "notes.txt"): "a folder that only has the name"} {
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	e.attach(drive.DiskSpec{Name: "Disk", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}}})
	if _, err := e.d.ScanUser(e.ctx, e.user.ID); err != nil {
		t.Fatal(err)
	}
	top := e.child(e.root.ID, "Disk")
	old := e.child(top.ID, "old server")
	if got := e.namesIn(old.ID); !slices.Equal(got, []string{"files"}) {
		t.Errorf("shows %v", got)
	}
	if got := e.namesIn(e.child(old.ID, "files").ID); !slices.Equal(got, []string{"a.txt"}) {
		t.Errorf("its files: %v", got)
	}
	if got := e.namesIn(e.child(e.child(top.ID, "Films").ID, ".kept").ID); !slices.Equal(got, []string{"notes.txt"}) {
		t.Errorf("an ordinary folder: %v", got)
	}
	if n, err := e.d.Mkdir(e.ctx, e.user.ID, old.ID, ".kept", true); err == nil {
		t.Errorf("into it: %+v", n)
	}
}
