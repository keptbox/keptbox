package main

import (
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestAFolderIsAddedIntoTheVault(t *testing.T) {
	for name, disks := range map[string][]desktop.Disk{"alone": nil, "with a disk": {{NodeID: "big", Name: "Films", Online: true, Write: true}}} {
		t.Run(name, func(t *testing.T) { addedIntoTheVault(t, disks) })
	}
}

func addedIntoTheVault(t *testing.T, disks []desktop.Disk) {
	u, made := chooseWorld(t, false, disksOf(disks...))
	page := u.w.Content()
	if disks == nil {
		chosen(t, u, 1) // a folder there with folders in it: none of that counts for the vault
	}
	before := linesSeen(page)
	if strings.Contains(before, T("Vault password")) {
		t.Fatal(before)
	}
	rowNamed(t, page, T("Back up into the vault")).Tapped(nil)
	s := linesSeen(page)
	for _, no := range []string{T("Files on demand"), T("Folders in it"), T("Disk on the server"), T("Files to sync")} {
		if strings.Contains(s, no) {
			t.Errorf("the vault asks %q: %s", no, s)
		}
	}
	if !strings.Contains(s, T("Vault password")) || !strings.Contains(s, T("Files to back up")) {
		t.Fatal(s)
	}
	start := buttonIn(t, page, T("Back up"), 0)
	if !start.Disabled() {
		t.Fatal("it starts without the password")
	}
	entries := shownIn[*widget.Entry](page)
	if len(entries) != 1 || !entries[0].Password {
		t.Fatalf("%d fields, or the password can be read on the screen", len(entries))
	}
	entries[0].SetText("a vault password")
	if start.Disabled() {
		t.Fatal("it does not start with the password")
	}
	start.Tapped(nil) // this server has no vault
	until(t, "the answer", func() bool { return !start.Disabled() })
	if s := parasIn(page); !strings.Contains(s, T(desktop.ErrNoVault.Error())) {
		t.Fatal(s)
	}
	if len(u.c.Settings().Folders) != 0 || len(made()) != 0 {
		t.Fatalf("%+v, made %v", u.c.Settings().Folders, made())
	}
	// Another answer, and all is as it was, with nothing of the vault left.
	rowNamed(t, page, T("Keep both the same")).Tapped(nil)
	if s := linesSeen(page); s != before {
		t.Fatalf("was %s\nis  %s", before, s)
	}
	buttonIn(t, page, T("Start syncing"), 0).Tapped(nil)
	if got := kept(u, 1); len(got) != 1 || got[0].Way != desktop.Both || got[0].Sealed() {
		t.Fatalf("%+v", got)
	}
}

// The words of the vault's answers come from the client: each has its translation.
func TestTheVaultsAnswersAreTranslated(t *testing.T) {
	for _, err := range []error{desktop.ErrNoVault, desktop.ErrVaultAppOnly, desktop.ErrVaultUnsafe, desktop.ErrVaultPassword, desktop.ErrOtherVault, desktop.ErrVaultRemoved, desktop.ErrVaultWrong} {
		for l, c := range catalogs {
			if c[err.Error()] == "" {
				t.Errorf("%s has no %q", l, err)
			}
		}
	}
}

// What is in the vault is neither changed to another way nor shown on the web by a node of its own.
func TestTheCardOfAFolderInTheVault(t *testing.T) {
	u, _ := chooseWorld(t, false, disksOf())
	u.status.pairs = map[string]pairParts{}
	p := desktop.Pair{Local: "/home/ada/Papers", RemoteID: "vault-0011223344556677", RemotePath: "Backups/ada-laptop/Papers", Way: desktop.InVault}
	for _, way := range []string{desktop.InVault, ""} { // an older version writes the settings without what it does not know
		p.Way = way
		card := u.pairCard(desktop.Settings{Server: "https://box.example", Folders: []desktop.Pair{p}}, p)
		s := linesSeen(card)
		if !strings.Contains(s, T("Back up into the vault")) || !strings.Contains(s, T("Vault")+" / Backups / ada-laptop / Papers") || !strings.Contains(s, T("Files to back up")) {
			t.Fatal(s)
		}
		for _, no := range []string{T("Files on demand"), T("Folders to sync"), "vault-0011"} {
			if strings.Contains(s, no) {
				t.Errorf("%q: %s", no, s)
			}
		}
		for _, b := range shownIn[*btn](card) {
			if b.Text == T("Change…") {
				t.Error("its way can be changed")
			}
		}
	}
}

func parasIn(o fyne.CanvasObject) string {
	said := []string{}
	for _, p := range shownIn[*para](o) {
		said = append(said, p.Text)
	}
	return strings.Join(said, "|")
}
