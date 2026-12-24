package drive_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) sameGroup(keep, other drive.Node) drive.DuplicateTrashGroup {
	e.t.Helper()
	g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, keep.ID, []string{other.ID})
	if err != nil || len(refused) != 0 || len(g.Items) != 1 {
		e.t.Fatalf("compare %s with %s: %v %v", keep.Name, other.Name, refused, err)
	}
	return g
}

func (e *env) trashGroup(g drive.DuplicateTrashGroup) ([]drive.Node, []drive.TrashRefusal) {
	e.t.Helper()
	trashed, refused, err := e.d.TrashDuplicateGroups(e.ctx, e.user.ID, []drive.DuplicateTrashGroup{g})
	if err != nil {
		e.t.Fatal(err)
	}
	return trashed, refused
}

// rev-dupes 1: the kept file replaced by an upload after the comparison keeps its copy, the last of the old bytes.
func TestCopyStaysWhenKeptFileWasReplaced(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.txt", "old words", "")
	b := e.upload(e.root, "b.txt", "old words", "")
	g := e.sameGroup(a, b)
	e.upload(e.root, "a.txt", "new words", "replace")
	if trashed, refused := e.trashGroup(g); len(trashed) != 0 || len(refused) != 1 {
		t.Fatalf("trashed %v, refused %v", trashed, refused)
	}
	if got := readFile(t, e.disk("b.txt")); got != "old words" {
		t.Fatalf("b holds %q", got)
	}
}

// rev-dupes 2: a copy that is the kept file through a linked folder is never trashed.
func TestCopyThroughLinkedFolderIsNotACopy(t *testing.T) {
	e := setup(t)
	da, db := e.mkdir(e.root, "A"), e.mkdir(e.root, "B")
	a := e.upload(da, "photo", "the only photo", "")
	b := e.upload(db, "photo", "the only photo", "")
	if err := os.RemoveAll(e.disk("B")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("A", e.disk("B")); err != nil {
		t.Fatal(err)
	}
	g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, a.ID, []string{b.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Items) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotSame) {
		t.Fatalf("matched %v, refused %v", g.Items, refused)
	}
	// Linked after the comparison: refused in the write.
	os.Remove(e.disk("B"))
	if err := os.Mkdir(e.disk("B"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.disk("B", "photo"), []byte("the only photo"), 0o600); err != nil {
		t.Fatal(err)
	}
	g = e.sameGroup(a, b)
	os.RemoveAll(e.disk("B"))
	os.Symlink("A", e.disk("B"))
	if trashed, refused := e.trashGroup(g); len(trashed) != 0 || len(refused) != 1 {
		t.Fatalf("trashed %v, refused %v", trashed, refused)
	}
	if got := readFile(t, e.disk("A", "photo")); got != "the only photo" {
		t.Fatalf("A/photo holds %q", got)
	}
}

// rev-dupes 3: a copy replaced on disk (over SMB, say) after the comparison is not the file compared.
func TestCopyReplacedOnDiskStays(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.txt", "same words", "")
	b := e.upload(e.root, "b.txt", "same words", "")
	g := e.sameGroup(a, b)
	unique := filepath.Join(filepath.Dir(e.disk("b.txt")), ".new")
	if err := os.WriteFile(unique, []byte("UNIQUE wor"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(unique, e.disk("b.txt")); err != nil {
		t.Fatal(err)
	}
	if trashed, refused := e.trashGroup(g); len(trashed) != 0 || len(refused) != 1 {
		t.Fatalf("trashed %v, refused %v", trashed, refused)
	}
	if got := readFile(t, e.disk("b.txt")); got != "UNIQUE wor" {
		t.Fatalf("b holds %q", got)
	}
}

// rev-dupes 4: nothing in the vault's folder is a duplicate, marked as a vault item or not yet.
func TestVaultFolderFilesAreNoDuplicates(t *testing.T) {
	e := setup(t)
	vault := e.mkdir(e.root, drive.VaultFolder)
	a := e.upload(e.root, "a.bin", "sealed bytes", "")
	b := e.upload(vault, "b.bin", "sealed bytes", "")
	g, refused, err := e.d.SameGroup(e.ctx, e.user.ID, a.ID, []string{b.ID})
	if err != nil || len(g.Items) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotFound) {
		t.Fatalf("matched %v, refused %v, %v", g.Items, refused, err)
	}
	// Moved into the vault after the comparison: refused in the write.
	c := e.upload(e.root, "c.bin", "sealed bytes", "")
	g = e.sameGroup(a, c)
	if _, err := e.d.Update(e.ctx, e.user.ID, c.ID, c.Rev, drive.Change{ParentID: &vault.ID}); err != nil {
		t.Fatal(err)
	}
	if trashed, refused := e.trashGroup(g); len(trashed) != 0 || len(refused) != 1 {
		t.Fatalf("trashed %v, refused %v", trashed, refused)
	}
	plans, _, err := e.d.AllDuplicateGroups(e.ctx, e.user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(plans) != 0 {
		t.Fatalf("vault files planned as duplicates: %+v", plans)
	}
}

// rev-dupes2 1: a copy reached through a linked folder is the same entry as the file the link points to, which
// may be another group's kept copy: it is never moved, so that file stays.
func TestCopyThroughLinkToAnotherGroupsKeepStays(t *testing.T) {
	e := setup(t)
	da, db := e.mkdir(e.root, "A"), e.mkdir(e.root, "B")
	e.upload(da, "photo", "the only photo", "")
	b := e.upload(db, "photo", "the only photo", "")
	z := e.upload(e.root, "z", "the only photo", "")
	if err := os.RemoveAll(e.disk("B")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("A", e.disk("B")); err != nil {
		t.Fatal(err)
	}
	g := e.sameGroup(z, b) // B/photo reads as Z's bytes and is not Z: a copy of Z, as far as reading goes
	if trashed, refused := e.trashGroup(g); len(trashed) != 0 || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrNotSame) {
		t.Fatalf("trashed %v, refused %v", trashed, refused)
	}
	if got, err := os.ReadFile(e.disk("A", "photo")); err != nil || string(got) != "the only photo" {
		t.Fatalf("A/photo: %q %v", got, err)
	}
}
