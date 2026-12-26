package drive_test

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

type zipFile struct {
	name, body string
	mode       os.FileMode
}

func makeZip(t *testing.T, files ...zipFile) string {
	t.Helper()
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	for _, f := range files {
		h := &zip.FileHeader{Name: f.name, Method: zip.Deflate}
		if f.mode != 0 {
			h.SetMode(f.mode)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		io.WriteString(w, f.body)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func (e *env) namesIn(parentID string) []string {
	e.t.Helper()
	list, err := e.d.List(e.ctx, e.user.ID, parentID)
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, n := range list {
		out = append(out, n.Name)
	}
	return out
}

func (e *env) read(id string) string {
	e.t.Helper()
	f, _, err := e.d.Open(e.ctx, e.user.ID, id)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	return string(b)
}

func (e *env) childOf(parentID, name string) drive.Node {
	e.t.Helper()
	list, _ := e.d.List(e.ctx, e.user.ID, parentID)
	for _, n := range list {
		if n.Name == name {
			return n
		}
	}
	e.t.Fatalf("no %s in %v", name, e.namesIn(parentID))
	return drive.Node{}
}

func TestExtractUnpacksIntoANewFolderBesideIt(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "Trip.zip", makeZip(t,
		zipFile{name: "notes.txt", body: "hello"},
		zipFile{name: "photos/", body: ""},
		zipFile{name: "photos/day1/a.jpg", body: "jpeg bytes"},
		zipFile{name: `win\style\b.txt`, body: "backslashes"},
	), "")
	folder, err := e.d.Extract(e.ctx, e.user.ID, z.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if folder.Name != "Trip" || *folder.ParentID != e.root.ID {
		t.Fatalf("%+v", folder)
	}
	if got := e.read(e.childOf(folder.ID, "notes.txt").ID); got != "hello" {
		t.Fatalf("notes: %q", got)
	}
	day1 := e.childOf(e.childOf(folder.ID, "photos").ID, "day1")
	if got := e.read(e.childOf(day1.ID, "a.jpg").ID); got != "jpeg bytes" {
		t.Fatalf("a.jpg: %q", got)
	}
	e.childOf(e.childOf(e.childOf(folder.ID, "win").ID, "style").ID, "b.txt")
	// Again: a new folder, nothing overwritten.
	again, err := e.d.Extract(e.ctx, e.user.ID, z.ID, "")
	if err != nil || again.Name != "Trip (2)" {
		t.Fatalf("%+v %v", again, err)
	}
}

func TestExtractRefusesWhatIsNotSafe(t *testing.T) {
	cases := []struct {
		name  string
		files []zipFile
		want  error
	}{
		{"climbs out", []zipFile{{name: "ok.txt", body: "x"}, {name: "../evil.txt", body: "x"}}, drive.ErrZipBadPath},
		{"climbs out deep", []zipFile{{name: "a/../../evil.txt", body: "x"}}, drive.ErrZipBadPath},
		{"absolute", []zipFile{{name: "/etc/passwd", body: "x"}}, drive.ErrZipBadPath},
		{"a Windows drive", []zipFile{{name: `C:\evil.txt`, body: "x"}}, drive.ErrZipBadPath},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := setup(t)
			z := e.upload(e.root, "bad.zip", makeZip(t, c.files...), "")
			if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
			if got := e.namesIn(e.root.ID); len(got) != 1 {
				t.Fatalf("something was made: %v", got)
			}
		})
	}
}

func TestExtractSkipsLinks(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "links.zip", makeZip(t, zipFile{name: "real.txt", body: "x"}, zipFile{name: "link", body: "/etc/passwd", mode: os.ModeSymlink | 0o777}), "")
	folder, err := e.d.Extract(e.ctx, e.user.ID, z.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := e.namesIn(folder.ID); len(got) != 1 || got[0] != "real.txt" {
		t.Fatalf("%v", got)
	}
}

// A zip that says it holds 10 bytes and holds a megabyte: stopped, and nothing half made stays.
func TestExtractStopsAZipThatLiesAboutItsSize(t *testing.T) {
	e := setup(t)
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	big := strings.Repeat("A", 1<<20)
	var packed bytes.Buffer
	fw, _ := flate.NewWriter(&packed, flate.BestCompression)
	io.WriteString(fw, big)
	fw.Close()
	if _, err := zw.Create("first.txt"); err != nil {
		t.Fatal(err)
	}
	h := &zip.FileHeader{Name: "bomb.txt", Method: zip.Deflate, CompressedSize64: uint64(packed.Len()), UncompressedSize64: 10, CRC32: 0}
	w, err := zw.CreateRaw(h)
	if err != nil {
		t.Fatal(err)
	}
	w.Write(packed.Bytes())
	zw.Close()
	z := e.upload(e.root, "bomb.zip", b.String(), "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, drive.ErrZipDishonest) {
		t.Fatalf("got %v", err)
	}
	if got := e.namesIn(e.root.ID); len(got) != 1 {
		t.Fatalf("a half made folder stays: %v", got)
	}
	if trash, err := e.d.ListTrash(e.ctx, e.user.ID); err != nil || len(trash) != 0 {
		t.Fatalf("it takes room in the trash: %v %v", trash, err)
	}
}

func TestExtractChecksSpaceFirst(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "big.zip", makeZip(t, zipFile{name: "a.txt", body: strings.Repeat("z", 5000)}), "")
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, z.Size+1000, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, drive.ErrQuotaExceeded) {
		t.Fatalf("got %v", err)
	}
	if got := e.namesIn(e.root.ID); len(got) != 1 {
		t.Fatalf("%v", got)
	}
}

func TestExtractRefusesPasswordsTooManyAndNotZips(t *testing.T) {
	e := setup(t)
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.CreateHeader(&zip.FileHeader{Name: "secret.txt", Flags: 0x1})
	io.WriteString(w, "x")
	zw.Close()
	locked := e.upload(e.root, "locked.zip", b.String(), "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, locked.ID, ""); !errors.Is(err, drive.ErrZipPassword) {
		t.Fatalf("password: %v", err)
	}
	var many []zipFile
	for i := 0; i <= drive.MaxExtractEntries; i++ {
		many = append(many, zipFile{name: fmt.Sprintf("f%d", i)})
	}
	crowd := e.upload(e.root, "crowd.zip", makeZip(t, many...), "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, crowd.ID, ""); !errors.Is(err, drive.ErrZipTooMany) {
		t.Fatalf("too many: %v", err)
	}
	plain := e.upload(e.root, "notes.txt", "not a zip", "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, plain.ID, ""); !errors.Is(err, drive.ErrNotZip) {
		t.Fatalf("not a zip: %v", err)
	}
	if _, err := e.d.Extract(e.ctx, "someone-else", plain.ID, ""); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("another user: %v", err)
	}
}

// Unpacked where one chooses: never into the vault's folder, nor into another's folder or a file.
func TestExtractWhereChosen(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "Trip.zip", makeZip(t, zipFile{name: "notes.txt", body: "hello"}), "")
	there := e.mkdir(e.root, "Unpacked")
	folder, err := e.d.Extract(e.ctx, e.user.ID, z.ID, there.ID)
	if err != nil {
		t.Fatal(err)
	}
	if folder.Name != "Trip" || *folder.ParentID != there.ID {
		t.Fatalf("%+v", folder)
	}
	if got := e.read(e.childOf(folder.ID, "notes.txt").ID); got != "hello" {
		t.Fatalf("notes: %q", got)
	}

	vault := e.mkdir(e.root, drive.VaultFolder)
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, vault.ID); !errors.Is(err, drive.ErrExtractIntoVault) {
		t.Fatalf("into the vault: %v", err)
	}
	if kids, _ := e.d.List(e.ctx, e.user.ID, vault.ID); len(kids) != 0 {
		t.Fatalf("something in the vault's folder: %+v", kids)
	}
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, z.ID); err == nil {
		t.Fatal("into a file")
	}
	bob := addUser(t, e, "bob")
	root, _ := e.d.Root(e.ctx, bob.ID)
	theirs, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, "Theirs", false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, theirs.ID); err == nil {
		t.Fatal("into another's folder")
	}
	if kids, _ := e.d.List(e.ctx, bob.ID, theirs.ID); len(kids) != 0 {
		t.Fatalf("something in bob's folder: %+v", kids)
	}
}

// A zip whose folders go on without end is refused before anything is made (review F13).
func TestExtractRefusesFoldersWithoutEnd(t *testing.T) {
	e := setup(t)
	deep := strings.Repeat("d/", drive.MaxExtractDepth+1) + "x.txt"
	z := e.upload(e.root, "deep.zip", makeZip(t, zipFile{name: deep, body: "x"}), "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, drive.ErrZipTooDeep) {
		t.Fatalf("deep: %v", err)
	}
	if kids, _ := e.d.List(e.ctx, e.user.ID, e.root.ID); len(kids) != 1 {
		t.Fatalf("something was made: %+v", kids)
	}
	ok := e.upload(e.root, "fine.zip", makeZip(t, zipFile{name: strings.Repeat("d/", drive.MaxExtractDepth-1) + "x.txt", body: "x"}), "")
	if _, err := e.d.Extract(e.ctx, e.user.ID, ok.ID, ""); err != nil {
		t.Fatalf("as deep as allowed: %v", err)
	}
}
