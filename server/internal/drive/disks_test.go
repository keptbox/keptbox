package drive_test

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// An attached disk with a folder and two files in it.
func attachedDisk(t *testing.T) (*env, string) {
	t.Helper()
	disk := t.TempDir()
	if err := os.MkdirAll(filepath.Join(disk, "2026"), 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"a.txt": "hello", "2026/b.txt": "disk file"} {
		if err := os.WriteFile(filepath.Join(disk, name), []byte(body), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	e := setupWith(t, []config.Disk{{User: "alice", Name: "Photos", Path: disk}})
	e.scan()
	return e, disk
}

func (e *env) child(parentID, name string) drive.Node {
	e.t.Helper()
	items, err := e.d.List(e.ctx, e.user.ID, parentID)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, n := range items {
		if n.Name == name {
			return n
		}
	}
	e.t.Fatalf("%s not listed", name)
	return drive.Node{}
}

func ptr(s string) *string { return &s }

func tree(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil {
			t.Fatal(err)
		}
		rel, _ := filepath.Rel(dir, p)
		b.WriteString(rel + " " + fi.Mode().String())
		if fi.Mode().IsRegular() {
			body, _ := os.ReadFile(p)
			b.WriteString(" " + string(body))
		}
		b.WriteString("\n")
		return nil
	})
	return b.String()
}

func TestAttachedDiskIsShownAndCanBeRead(t *testing.T) {
	e, _ := attachedDisk(t)
	folder := e.child(e.root.ID, "Photos")
	year := e.child(folder.ID, "2026")
	file := e.child(year.ID, "b.txt")
	f, _, err := e.d.Open(e.ctx, e.user.ID, file.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if body, _ := io.ReadAll(f); string(body) != "disk file" {
		t.Fatalf("read %q", body)
	}
	if res := e.scan(); res.Changed() {
		t.Fatalf("a second scan changed things: %+v", res)
	}
}

// What is in the trash shows with a disk attached too. It came out as 0.
func TestTrashSizeWithAnAttachedDisk(t *testing.T) {
	e, _ := attachedDisk(t)
	dir, err := e.d.Mkdir(e.ctx, e.user.ID, e.root.ID, "Holiday", false)
	if err != nil {
		t.Fatal(err)
	}
	e.upload(dir, "a.jpg", strings.Repeat("x", 3000), "")
	alone := e.upload(e.root, "b.apk", strings.Repeat("y", 500), "")
	r, err := e.d.Report(e.ctx, e.user.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if r.TrashBytes != 0 {
		t.Fatalf("nothing in the trash yet: %d", r.TrashBytes)
	}
	folder := e.child(e.root.ID, "Holiday")
	if err := e.d.Trash(e.ctx, e.user.ID, folder.ID, folder.Rev); err != nil {
		t.Fatal(err)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, alone.ID, alone.Rev); err != nil {
		t.Fatal(err)
	}
	r, err = e.d.Report(e.ctx, e.user.ID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if r.TrashBytes != 3500 {
		t.Fatalf("trash: %d, want the file in the folder and the one alone", r.TrashBytes)
	}
}

// Nothing KeptBox does may change a file on an attached disk.
func TestAttachedDiskIsNeverWritten(t *testing.T) {
	e, disk := attachedDisk(t)
	before := tree(t, disk)
	folder := e.child(e.root.ID, "Photos")
	year := e.child(folder.ID, "2026")
	file := e.child(year.ID, "b.txt")
	mine := e.mkdir(e.root, "Mine")
	outside := e.upload(mine, "outside.txt", "outside", "")

	for name, try := range map[string]func() error{
		"new folder": func() error { _, err := e.d.Mkdir(e.ctx, e.user.ID, folder.ID, "New", false); return err },
		"upload":     func() error { _, err := e.d.CreateUpload(e.ctx, e.user.ID, folder.ID, "x.txt", 1, ""); return err },
		"replace":    func() error { _, err := e.d.CreateUpload(e.ctx, e.user.ID, year.ID, "b.txt", 1, "replace"); return err },
		"rename file": func() error {
			_, err := e.d.Update(e.ctx, e.user.ID, file.ID, file.Rev, drive.Change{Name: ptr("c.txt")})
			return err
		},
		"rename the disk": func() error {
			_, err := e.d.Update(e.ctx, e.user.ID, folder.ID, folder.Rev, drive.Change{Name: ptr("Other")})
			return err
		},
		"trash file":     func() error { return e.d.Trash(e.ctx, e.user.ID, file.ID, file.Rev) },
		"trash folder":   func() error { return e.d.Trash(e.ctx, e.user.ID, year.ID, year.Rev) },
		"trash the disk": func() error { return e.d.Trash(e.ctx, e.user.ID, folder.ID, folder.Rev) },
		"move out": func() error {
			_, err := e.d.Update(e.ctx, e.user.ID, file.ID, file.Rev, drive.Change{ParentID: ptr(mine.ID)})
			return err
		},
		"move in": func() error {
			_, err := e.d.Update(e.ctx, e.user.ID, outside.ID, outside.Rev, drive.Change{ParentID: ptr(folder.ID)})
			return err
		},
		"move the disk": func() error {
			_, err := e.d.Update(e.ctx, e.user.ID, folder.ID, folder.Rev, drive.Change{ParentID: ptr(mine.ID)})
			return err
		},
	} {
		if err := try(); !errors.Is(err, drive.ErrReadOnlyDisk) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if after := tree(t, disk); after != before {
		t.Fatalf("the disk changed:\n%s\nwas:\n%s", after, before)
	}
	if e.child(year.ID, "b.txt").Name != "b.txt" {
		t.Fatal("the database changed")
	}
	if !strings.Contains(tree(t, e.disk("Mine")), "outside") {
		t.Fatal("a refused move lost the file")
	}
}

// An unmounted disk leaves an empty folder, or none. Its files must not be
// forgotten: when it comes back, everything has the same identity.
func TestUnmountedDiskChangesNothing(t *testing.T) {
	for _, how := range []string{"empty", "missing"} {
		t.Run(how, func(t *testing.T) {
			e, disk := attachedDisk(t)
			e.upload(e.root, "other.txt", "so that the disk is not all there is", "")
			folder := e.child(e.root.ID, "Photos")
			file := e.child(folder.ID, "a.txt")
			aside := disk + "-away"
			if err := os.Rename(disk, aside); err != nil {
				t.Fatal(err)
			}
			if how == "empty" {
				os.Mkdir(disk, 0o750)
			}
			if res := e.scan(); res.Changed() {
				t.Fatalf("scan with the disk away: %+v", res)
			}
			if got := e.child(folder.ID, "a.txt"); got.ID != file.ID {
				t.Fatal("the file was forgotten")
			}
			os.Remove(disk)
			if err := os.Rename(aside, disk); err != nil {
				t.Fatal(err)
			}
			if res := e.scan(); res.Changed() {
				t.Fatalf("scan with the disk back: %+v", res)
			}
			if got := e.child(folder.ID, "a.txt"); got.ID != file.ID {
				t.Fatal("the file has a new identity")
			}
		})
	}
}

func TestAttachedDiskDoesNotCountTowardsTheQuota(t *testing.T) {
	e, _ := attachedDisk(t)
	e.upload(e.root, "mine.txt", "12345678", "")
	if used, err := e.d.Usage(e.ctx, e.user.ID); err != nil || used != 8 {
		t.Fatalf("usage %d, %v", used, err)
	}
}

// A link inside the disk leads nowhere: the same rule as in a user's folder.
func TestLinkOnAttachedDiskIsNotFollowed(t *testing.T) {
	e, disk := attachedDisk(t)
	secret := filepath.Join(t.TempDir(), "secret.txt")
	os.WriteFile(secret, []byte("secret"), 0o640)
	if err := os.Symlink(secret, filepath.Join(disk, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(secret), filepath.Join(disk, "linkdir")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	items, _ := e.d.List(e.ctx, e.user.ID, e.child(e.root.ID, "Photos").ID)
	for _, n := range items {
		if strings.HasPrefix(n.Name, "link") {
			t.Fatalf("%s was indexed", n.Name)
		}
	}
}

// Deleting an account takes its KeptBox files, never the disk.
func TestDeletingAnAccountLeavesTheDiskAlone(t *testing.T) {
	e, disk := attachedDisk(t)
	before := tree(t, disk)
	anotherAdmin(t, e)
	if err := e.d.DeleteAccount(e.ctx, e.user.ID, "alice"); err != nil {
		t.Fatal(err)
	}
	if after := tree(t, disk); after != before {
		t.Fatalf("the disk changed:\n%s", after)
	}
}

// A real folder of that name wins: attaching must not hide files.
func TestRealFolderWinsOverADisk(t *testing.T) {
	disk := t.TempDir()
	os.WriteFile(filepath.Join(disk, "disk.txt"), []byte("disk"), 0o640)
	e := setupWith(t, []config.Disk{{User: "alice", Name: "Photos", Path: disk}})
	if err := os.Mkdir(e.disk("Photos"), 0o750); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(e.disk("Photos", "mine.txt"), []byte("mine"), 0o640)
	e.scan()
	photos := e.child(e.root.ID, "Photos")
	if e.child(photos.ID, "mine.txt").Name != "mine.txt" {
		t.Fatal("the real folder is hidden")
	}
	items, _ := e.d.List(e.ctx, e.user.ID, photos.ID)
	if len(items) != 1 {
		t.Fatalf("the disk's files got mixed in: %+v", items)
	}
}

// Another account with the same folder name does not see the disk.
func TestAttachedDiskBelongsToOneUser(t *testing.T) {
	disk := t.TempDir()
	os.WriteFile(filepath.Join(disk, "disk.txt"), []byte("disk"), 0o640)
	e := setupWith(t, []config.Disk{{User: "someone-else", Name: "Photos", Path: disk}})
	e.scan()
	items, _ := e.d.List(e.ctx, e.user.ID, e.root.ID)
	if len(items) != 0 {
		t.Fatalf("listed: %+v", items)
	}
}

func TestDisksAreListedForTheirUser(t *testing.T) {
	e, disk := attachedDisk(t)
	list, err := e.d.Disks(e.ctx, e.user.ID)
	if err != nil || len(list) != 1 || list[0].Name != "Photos" || !list[0].Online || list[0].NodeID != e.child(e.root.ID, "Photos").ID {
		t.Fatalf("%v %+v", err, list)
	}
	if err := os.Rename(disk, disk+"-away"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Rename(disk+"-away", disk) })
	if list, err := e.d.Disks(e.ctx, e.user.ID); err != nil || len(list) != 1 || list[0].Online {
		t.Fatalf("away: %v %+v", err, list)
	}
}

// A backup holds a user's files, and leaves out attached disks and the trash.
func TestBackupSource(t *testing.T) {
	e, _ := attachedDisk(t)
	sub := e.mkdir(e.root, "Docs")
	e.upload(sub, "a.txt", "contents", "")
	gone := e.upload(e.root, "gone.txt", "deleted", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	src := e.d.BackupSource(e.user.ID, nil)
	entries, err := src.Entries(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range entries {
		got = append(got, x.Path)
	}
	if strings.Join(got, ",") != "Docs,Docs/a.txt" {
		t.Fatalf("entries: %v", got)
	}
	f, err := src.Open(e.ctx, entries[1])
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if body, _ := io.ReadAll(f); string(body) != "contents" {
		t.Fatalf("read %q", body)
	}
	if entries[1].Hash == "" {
		t.Fatal("no hash")
	}
}

// An 8 TB disk does not fit on a 1 TB one: only the chosen folders go in.
func TestBackupOfChosenFolders(t *testing.T) {
	e := setup(t)
	photos := e.mkdir(e.root, "Photos")
	films := e.mkdir(e.root, "Films")
	inner := e.mkdir(photos, "2026")
	e.upload(inner, "a.jpg", "photo", "")
	e.upload(films, "big.mkv", "film", "")
	e.upload(e.root, "loose.txt", "loose", "")
	entries, err := e.d.BackupSource(e.user.ID, []string{photos.ID}).Entries(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range entries {
		got = append(got, x.Path)
	}
	if strings.Join(got, ",") != "Photos,Photos/2026,Photos/2026/a.jpg,loose.txt" {
		t.Fatalf("%v", got)
	}
}

// A read-only disk is left alone: nothing on it is suggested for cleaning up.
func TestCleanUpLeavesAttachedDisksAlone(t *testing.T) {
	e, disk := attachedDisk(t)
	// The same file twice on the disk, and twice in the person's own files, and one of each.
	for _, name := range []string{"dup1.bin", "dup2.bin"} {
		if err := os.WriteFile(filepath.Join(disk, name), []byte(strings.Repeat("d", 4000)), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	own := strings.Repeat("o", 500)
	e.upload(e.root, "own1.bin", own, "")
	e.upload(e.root, "own2.bin", own, "")
	dups, err := e.d.Duplicates(e.ctx, e.user.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if dups.TotalGroups != 1 || dups.Groups[0].Copies[0].Node.Name != "own1.bin" {
		t.Fatalf("only the person's own: %+v", dups)
	}
	big, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Sort: "size", Limit: 10, NoDisks: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range big {
		if strings.HasPrefix(n.Name, "dup") || n.Name == "a.txt" {
			t.Fatalf("%s is on the disk", n.Name)
		}
	}
	all, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Sort: "size", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) <= len(big) {
		t.Fatalf("elsewhere the disk still shows: %d and %d", len(all), len(big))
	}
	r, err := e.d.Report(e.ctx, e.user.ID, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range r.LargestFiles {
		if strings.HasPrefix(n.Name, "dup") {
			t.Fatalf("%s suggested", n.Name)
		}
	}
	for _, f := range r.LargestFolders {
		if f.Node.Name == "Photos" {
			t.Fatal("the disk suggested")
		}
	}
}

// Going through thousands again need not read them; what is about to be deleted is read.
func TestKnownSumsAreForFindingOnly(t *testing.T) {
	e := setup(t)
	body := strings.Repeat("k", 2000)
	n := e.upload(e.root, "k.bin", body, "")
	sum := sha256.Sum256([]byte(body))
	want := []drive.Content{{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}}
	if got, err := e.d.HaveContents(e.ctx, e.user.ID, want, true); err != nil || len(got) != 1 {
		t.Fatalf("first time, from the disk: %+v %v", got, err)
	}
	// It goes bad on the disk, keeping its length.
	f, _, err := e.d.Open(e.ctx, e.user.ID, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	f.Close()
	if err := os.WriteFile(path, []byte(strings.Repeat("z", 2000)), 0o640); err != nil {
		t.Fatal(err)
	}
	if got, err := e.d.HaveContents(e.ctx, e.user.ID, want, true); err != nil || len(got) != 1 {
		t.Fatalf("looking: the earlier sum will do: %+v %v", got, err)
	}
	if got, err := e.d.HaveContents(e.ctx, e.user.ID, want, false); err != nil || len(got) != 0 {
		t.Fatalf("about to delete: the disk decides, and this one is bad: %+v %v", got, err)
	}
}
