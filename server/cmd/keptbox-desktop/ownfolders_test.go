package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func ownWorld(t *testing.T, disks ...desktop.Disk) (*ui, func() []string, []desktop.OwnFolder) {
	u, made := chooseWorld(t, false, disksOf(disks...))
	home := t.TempDir()
	var own []desktop.OwnFolder
	for _, k := range []string{"Desktop", "Documents", "Pictures"} {
		p := filepath.Join(home, k)
		os.Mkdir(p, 0o755)
		own = append(own, desktop.OwnFolder{Kind: k, Local: p})
	}
	own[1].By = "OneDrive"
	u.own = func() []desktop.OwnFolder { return own }
	u.w.SetContent(u.ownPage(func() {}))
	return u, made, own
}

func kept(u *ui, n int) []desktop.Pair {
	for range 1000 {
		if len(u.c.Settings().Folders) >= n {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	return u.c.Settings().Folders
}

func TestTheComputersOwnFoldersAreKeptAtOnce(t *testing.T) {
	u, made, own := ownWorld(t, desktop.Disk{NodeID: "big", Name: "Films", Online: true, Write: true})
	page := u.w.Content()
	pictures := rowNamed(t, page, T("Pictures"))
	rowNamed(t, page, T("Documents")).Tapped(nil) // OneDrive's: nothing changes
	rowNamed(t, page, T("Desktop")).Tapped(nil)
	pictures.Tapped(nil)
	if !buttonIn(t, page, T("Back up"), 0).Disabled() {
		t.Fatal("starts with none chosen")
	}
	pictures.Tapped(nil)
	rowNamed(t, page, T("Desktop")).Tapped(nil)
	rowNamed(t, page, "Films").Tapped(nil)
	name := fmt.Sprintf(T("%s backup"), "ada-laptop")
	if !strings.Contains(linesIn(page), newFolderIn(place{name: "Films", disk: true}, name)) {
		t.Fatal(linesIn(page))
	}
	buttonIn(t, page, T("Back up"), 0).Tapped(nil)
	got := kept(u, 2)
	if len(got) != 2 || got[0].Local != own[0].Local || got[1].Local != own[2].Local || got[1].RemotePath != "Films / "+name+" / Pictures" {
		t.Fatalf("%+v", got)
	}
	if want := []string{"big/" + name, "new/Desktop", "new/Pictures"}; !slices.Equal(made(), want) {
		t.Fatalf("made %v", made())
	}
}

// Files of this name on the server come here: said first.
func TestWhatIsThereAlreadyIsAskedAbout(t *testing.T) {
	u, made, _ := ownWorld(t, desktop.Disk{NodeID: "arch", Name: "Archive", Online: true, Write: true})
	page := u.w.Content()
	rowNamed(t, page, "Archive").Tapped(nil)
	buttonIn(t, page, T("Back up"), 0).Tapped(nil)
	until(t, "the question", func() bool { return u.w.Canvas().Overlays().Top() != nil })
	asked := u.w.Canvas().Overlays().Top()
	if asked == nil || len(made()) != 0 || len(u.c.Settings().Folders) != 0 {
		t.Fatalf("not asked: made %v, %s", made(), linesIn(page))
	}
	if len(kept(u, 0)) != 0 {
		t.Fatal("kept without a yes")
	}
}
