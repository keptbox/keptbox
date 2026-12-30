package drive_test

import (
	"errors"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func (e *env) names(parent drive.Node) []string {
	e.t.Helper()
	list, err := e.d.List(e.ctx, e.user.ID, parent.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, n := range list {
		out = append(out, n.Name)
	}
	return out
}

// What the vault keeps must not turn up among the owner's files.
func TestTheVaultIsNotAmongMyFiles(t *testing.T) {
	e := setup(t)
	e.vault()
	vault := e.mkdir(e.root, drive.VaultFolder)
	sealed := e.upload(vault, "0a1b.kbv", "KBV1 sealed", "")
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, sealed.ID, "meta", 0); err != nil {
		t.Fatal(err)
	}
	mine := e.upload(e.root, "mine.txt", "hello", "")
	// Only a file in the vault's folder can be marked: otherwise any file could be hidden (review F7).
	if err := e.d.SetVaultItem(e.ctx, e.user.ID, mine.ID, "meta", 0); !errors.Is(err, drive.ErrNotInVaultFolder) {
		t.Fatalf("a file outside the vault's folder: %v", err)
	}

	if got := e.names(e.root); len(got) != 1 || got[0] != "mine.txt" {
		t.Errorf("My files: %v", got)
	}
	for _, q := range []string{"0a1b", "kbv", "KeptBox"} {
		if hits, err := e.d.Search(e.ctx, e.user.ID, q, 10); err != nil || len(hits) != 0 {
			t.Errorf("search %q: %+v %v", q, hits, err)
		}
	}
	files, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Limit: 10})
	if err != nil || len(files) != 1 || files[0].Name != "mine.txt" {
		t.Errorf("recent: %+v %v", files, err)
	}
	seen, err := e.d.Activity(e.ctx, e.user.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range seen {
		if a.Node != nil && a.Node.Name != "mine.txt" {
			t.Errorf("activity: %+v", a.Node)
		}
	}
	if items, err := e.d.VaultItems(e.ctx, e.user.ID); err != nil || len(items) != 1 {
		t.Errorf("the vault itself: %+v %v", items, err)
	}
	// Still there for what needs it: an empty space would be a lie.
	if n, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, drive.VaultFolder, true); err != nil || n.ID != vault.ID {
		t.Errorf("folder: %+v %v", n, err)
	}
}

func TestCopyAFile(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "there")
	src := e.upload(e.root, "a.txt", "hello", "")

	n, err := e.d.Copy(e.ctx, e.user.ID, src.ID, dir.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n.ID == src.ID || n.Name != "a.txt" || n.Mtime != src.Mtime || *n.ContentHash != *src.ContentHash {
		t.Fatalf("%+v of %+v", n, src)
	}
	got, err := os.ReadFile(e.disk("there", "a.txt"))
	if err != nil || string(got) != "hello" {
		t.Fatal(string(got), err)
	}

	again, err := e.d.Copy(e.ctx, e.user.ID, src.ID, dir.ID)
	if err != nil || again.Name != "a (2).txt" {
		t.Fatalf("%+v %v", again, err)
	}
	if err := os.WriteFile(e.disk("there", "a.txt"), []byte("changed"), 0o640); err != nil {
		t.Fatal(err)
	}
	if orig, _ := os.ReadFile(e.disk("a.txt")); string(orig) != "hello" {
		t.Fatalf("the copy shares its content with the original: %q", orig)
	}
}

func TestCopyAFolderWithAllItHolds(t *testing.T) {
	e := setup(t)
	top := e.mkdir(e.root, "top")
	sub := e.mkdir(top, "sub")
	e.upload(top, "one.txt", "1", "")
	e.upload(sub, "two.txt", "2", "")
	gone := e.upload(sub, "gone.txt", "3", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}

	n, err := e.d.Copy(e.ctx, e.user.ID, top.ID, e.root.ID)
	if err != nil || n.Name != "top (2)" {
		t.Fatalf("%+v %v", n, err)
	}
	if got, _ := os.ReadFile(e.disk("top (2)", "sub", "two.txt")); string(got) != "2" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(e.disk("top (2)", "sub", "gone.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("what is in the trash was copied", err)
	}
}

func TestCopyRefuses(t *testing.T) {
	e := setup(t)
	top := e.mkdir(e.root, "top")
	sub := e.mkdir(top, "sub")
	file := e.upload(e.root, "a.txt", "x", "")

	for name, c := range map[string]struct {
		id, parent string
		want       error
	}{
		"into itself":      {top.ID, top.ID, drive.ErrCycle},
		"into what it has": {top.ID, sub.ID, drive.ErrCycle},
		"the root":         {e.root.ID, top.ID, drive.ErrNotFound},
		"into a file":      {top.ID, file.ID, drive.ErrNotDir},
		"nothing":          {"nope", top.ID, drive.ErrNotFound},
	} {
		if _, err := e.d.Copy(e.ctx, e.user.ID, c.id, c.parent); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
	}
	if len(e.names(top)) != 1 {
		t.Errorf("left something: %v", e.names(top))
	}
	if _, err := e.d.Copy(e.ctx, "someone-else", file.ID, top.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Errorf("another user: %v", err)
	}
}
