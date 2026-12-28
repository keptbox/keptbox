package drive_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// chain makes folders in each other below a folder until it is told no, or most are made.
func (e *env) chain(at drive.Node, name string, most int) (last drive.Node, made int, err error) {
	e.t.Helper()
	for last = at; made < most; made++ {
		next, err := e.d.Mkdir(e.ctx, e.user.ID, last.ID, name, false)
		if err != nil {
			return last, made, err
		}
		last = next
	}
	return last, made, nil
}

// Each folder's whole path is held for each folder below it: 1600 folders in each other made one zip take 1.2 GB of memory. A path that no
// program can open is no use to anybody either.
func TestFoldersDoNotLieDeeperThanAPathCanBe(t *testing.T) {
	e := setup(t)
	long := strings.Repeat("x", 190)
	bottom, n, err := e.chain(e.root, long, 40)
	if !errors.Is(err, drive.ErrTooDeep) || n*191 > drive.LongestPath || (n+1)*191 < drive.LongestPath {
		t.Fatalf("%d folders in each other: %v", n, err)
	}
	e.upload(bottom, strings.Repeat("y", 200)+".txt", "a file may still go there", "")

	// Not by the back door either: a chain goes whole below another, or a short name becomes a long one.
	other := e.mkdir(e.root, "other")
	if _, _, err := e.chain(other, long, 9); err != nil {
		t.Fatal(err)
	}
	fresh := func(id string) drive.Node {
		n, err := e.d.Get(e.ctx, e.user.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	top := e.child(e.root.ID, long)
	half := top
	for range 9 {
		half = e.child(half.ID, long)
	}
	into := func(n drive.Node, parent string) error {
		_, err := e.d.Update(e.ctx, e.user.ID, n.ID, fresh(n.ID).Rev, drive.Change{ParentID: &parent})
		return err
	}
	mustErr(t, into(other, half.ID), drive.ErrTooDeep)
	name := strings.Repeat("z", 255)
	_, err = e.d.Update(e.ctx, e.user.ID, top.ID, fresh(top.ID).Rev, drive.Change{Name: &name})
	mustErr(t, err, drive.ErrTooDeep)
	_, refused, err := e.d.MoveMany(e.ctx, e.user.ID, []drive.TrashItem{{ID: other.ID, Rev: fresh(other.ID).Rev}}, half.ID)
	if err != nil || len(refused) != 1 || !errors.Is(refused[0].Err, drive.ErrTooDeep) {
		t.Fatalf("many at once: %v %v", refused, err)
	}
	if _, err := e.d.Copy(e.ctx, e.user.ID, other.ID, half.ID); !errors.Is(err, drive.ErrTooDeep) {
		t.Fatalf("copied: %v", err)
	}
	if left, _ := e.d.List(e.ctx, e.user.ID, half.ID); len(left) != 1 {
		t.Fatalf("a copy that stopped left something: %d", len(left))
	}

	// What makes it shorter is always allowed, and what comes back from the trash goes where it was.
	if err := into(half, e.root.ID); err == nil || !errors.Is(err, drive.ErrConflict) {
		t.Fatalf("up again: %v", err)
	}
	short := "s"
	if _, err := e.d.Update(e.ctx, e.user.ID, top.ID, fresh(top.ID).Rev, drive.Change{Name: &short}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, half.ID, fresh(half.ID).Rev); err != nil {
		t.Fatal(err)
	}
	mustErr(t, func() error {
		_, err := e.d.Update(e.ctx, e.user.ID, top.ID, fresh(top.ID).Rev, drive.Change{Name: &name})
		return err
	}(), drive.ErrTooDeep)
	if _, err := e.d.Restore(e.ctx, e.user.ID, half.ID); err != nil {
		t.Fatal(err)
	}
}

// Another program can lay folders deeper than that on the disk. What does not fit into a zip is left out and named, and the rest comes.
func TestAZipGoesOnPastANameTooLongForIt(t *testing.T) {
	e := setup(t)
	e.upload(e.root, "z after.txt", "still here", "")
	long := strings.Repeat("x", 250)
	root, err := os.OpenRoot(e.disk())
	if err != nil {
		t.Fatal(err)
	}
	for range 270 { // 67,770 letters
		if err := root.Mkdir(long, 0o750); err != nil {
			t.Fatal(err)
		}
		next, err := root.OpenRoot(long)
		if err != nil {
			t.Fatal(err)
		}
		root.Close()
		root = next
	}
	if err := root.WriteFile("bottom.txt", []byte("deep"), 0o640); err != nil {
		t.Fatal(err)
	}
	root.Close()
	e.scan()
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{e.root.ID})
	if err != nil || len(entries) < 270 {
		t.Fatalf("%d entries, %v", len(entries), err)
	}
	for _, password := range []string{"", "a password"} {
		var buf bytes.Buffer
		if err := e.d.WriteZip(e.ctx, entries, &buf, password); err != nil {
			t.Fatal(err)
		}
		zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
		if err != nil {
			t.Fatal(err)
		}
		at := func(name string) int {
			return slices.IndexFunc(zr.File, func(f *zip.File) bool { return f.Name == name })
		}
		list := at("_files that could not be read.txt")
		if at("z after.txt") < 0 || list < 0 {
			t.Fatalf("the rest is missing: %d files", len(zr.File))
		}
		rc, err := zr.File[list].Open()
		if err != nil {
			t.Fatal(err)
		}
		said, _ := io.ReadAll(rc)
		if lines := strings.Count(string(said), "\n"); lines != 1 || len(said) > 1000 {
			t.Fatalf("the list has %d lines, %d letters", lines, len(said))
		}
	}
}
