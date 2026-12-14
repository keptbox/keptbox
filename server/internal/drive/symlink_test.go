//go:build unix

package drive_test

import (
	"database/sql"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// Someone with access to their folder outside KeptBox (SMB, rsync, a
// shell; ADR 0004) replaces a tracked folder with a symbolic link to a place
// they must not reach: another account's folder, the database, anything the
// server can read or write. Until the scanner notices, every operation on an
// item inside that folder must refuse to go through the link.
type swapped struct {
	e       *env
	docs    drive.Node // tracked folder, now a symlink on disk
	file    drive.Node // tracked file inside it
	outside string     // where the link points
}

func swapFolder(t *testing.T) swapped {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	file := e.upload(docs, "a.txt", "alice's own", "")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "a.txt"), []byte("OUTSIDE SECRET"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(e.disk("Docs"), e.disk("Docs.real")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, e.disk("Docs")); err != nil {
		t.Fatal(err)
	}
	return swapped{e: e, docs: docs, file: file, outside: outside}
}

// untouched fails if anything outside changed.
func (s swapped) untouched(t *testing.T) {
	t.Helper()
	entries, err := os.ReadDir(s.outside)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, de := range entries {
		names = append(names, de.Name())
	}
	if len(names) != 1 || names[0] != "a.txt" {
		t.Errorf("outside folder now holds %v", names)
	}
	if b, err := os.ReadFile(filepath.Join(s.outside, "a.txt")); err != nil || string(b) != "OUTSIDE SECRET" {
		t.Errorf("outside file changed: %q %v", b, err)
	}
}

func TestSymlinkedFolderRead(t *testing.T) {
	s := swapFolder(t)
	f, _, err := s.e.d.Open(s.e.ctx, s.e.user.ID, s.file.ID)
	if err == nil {
		b, _ := io.ReadAll(f)
		f.Close()
		if strings.Contains(string(b), "OUTSIDE") {
			t.Fatalf("read through the link: %q", b)
		}
	}
}

func TestSymlinkedFolderNewUpload(t *testing.T) {
	s := swapFolder(t)
	u, err := s.e.d.CreateUpload(s.e.ctx, s.e.user.ID, s.docs.ID, "planted.txt", 4, "")
	if err == nil {
		s.e.d.WriteUpload(s.e.ctx, s.e.user.ID, u.ID, 0, strings.NewReader("evil"))
	}
	s.untouched(t)
}

func TestSymlinkedFolderReplace(t *testing.T) {
	s := swapFolder(t)
	u, err := s.e.d.CreateUpload(s.e.ctx, s.e.user.ID, s.docs.ID, "a.txt", 4, "replace")
	if err == nil {
		s.e.d.WriteUpload(s.e.ctx, s.e.user.ID, u.ID, 0, strings.NewReader("evil"))
	}
	s.untouched(t)
}

func TestSymlinkedFolderMkdir(t *testing.T) {
	s := swapFolder(t)
	s.e.d.Mkdir(s.e.ctx, s.e.user.ID, s.docs.ID, "planted", false)
	s.untouched(t)
}

func TestSymlinkedFolderRename(t *testing.T) {
	s := swapFolder(t)
	name := "renamed.txt"
	s.e.d.Update(s.e.ctx, s.e.user.ID, s.file.ID, s.file.Rev, drive.Change{Name: &name})
	s.untouched(t)
}

func TestSymlinkedFolderTrashAndPurge(t *testing.T) {
	s := swapFolder(t)
	if err := s.e.d.Trash(s.e.ctx, s.e.user.ID, s.file.ID, s.file.Rev); err == nil {
		s.e.purge(s.file.ID)
	}
	s.untouched(t)
}

// The link stays inside files/, but leads into another account's folder:
// each account's folder is its own boundary.
func TestSymlinkIntoAnotherAccount(t *testing.T) {
	e := setup(t)
	bob, err := auth.New(e.db).CreateUser(e.ctx, auth.NewUser{Username: "bob", Email: "bob@example.com", Password: "another good password"}, false,
		func(tx *sql.Tx, u auth.User) error { _, err := e.d.CreateRoot(e.ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	bobRoot, _ := e.d.Root(e.ctx, bob.ID)
	bobDocs, err := e.d.Mkdir(e.ctx, bob.ID, bobRoot.ID, "Private", false)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := e.d.CreateUpload(e.ctx, bob.ID, bobDocs.ID, "a.txt", 11, "")
	if _, _, err := e.d.WriteUpload(e.ctx, bob.ID, u.ID, 0, strings.NewReader("BOB PRIVATE")); err != nil {
		t.Fatal(err)
	}

	docs := e.mkdir(e.root, "Docs")
	file := e.upload(docs, "a.txt", "alice's own", "")
	os.Rename(e.disk("Docs"), e.disk("Docs.real"))
	if err := os.Symlink(filepath.Join("..", "bob", "Private"), e.disk("Docs")); err != nil {
		t.Fatal(err)
	}
	if f, _, err := e.d.Open(e.ctx, e.user.ID, file.ID); err == nil {
		b, _ := io.ReadAll(f)
		f.Close()
		t.Fatalf("read bob's file through a link: %q", b)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, file.ID, file.Rev); err == nil {
		e.purge(file.ID)
	}
	if b, err := os.ReadFile(filepath.Join(e.cfg.FilesDir(), "bob", "Private", "a.txt")); err != nil || string(b) != "BOB PRIVATE" {
		t.Fatalf("bob's file: %q %v", b, err)
	}
}

// The scanner lists folders it reached a moment earlier; if one is swapped
// for a link in between, the listing must not come from where it points
// (it would index another place's names into the user's tree).
func TestScannerDoesNotListThroughALink(t *testing.T) {
	s := swapFolder(t)
	if n, err := s.e.d.ListDisk(s.e.disk("Docs")); err == nil {
		t.Fatalf("listed %d entries through the link", n)
	}
	if n, err := s.e.d.ListDisk(s.e.disk("Docs.real")); err != nil || n != 1 {
		t.Fatalf("the real folder: %d %v", n, err)
	}
}
