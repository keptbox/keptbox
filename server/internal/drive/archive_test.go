package drive_test

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/aes"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/sha1"
	"database/sql"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
)

func zipNames(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, f := range z.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		out[f.Name] = string(b)
	}
	return out
}

func TestZipHoldsTheTreeWithoutTheTrash(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	sub := e.mkdir(docs, "Sub")
	e.mkdir(docs, "Empty")
	e.upload(docs, "a.txt", strings.Repeat("hello ", 100), "")
	e.upload(sub, "photo.jpg", "not really a jpeg", "")
	gone := e.upload(docs, "gone.txt", "secret", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{docs.ID})
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.d.WriteZip(e.ctx, entries, &buf, ""); err != nil {
		t.Fatal(err)
	}
	got := zipNames(t, buf.Bytes())
	want := []string{"Docs/", "Docs/Empty/", "Docs/Sub/", "Docs/Sub/photo.jpg", "Docs/a.txt"}
	var names []string
	for n := range got {
		names = append(names, n)
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Fatalf("names %v", names)
	}
	if got["Docs/a.txt"] != strings.Repeat("hello ", 100) || got["Docs/Sub/photo.jpg"] != "not really a jpeg" {
		t.Fatalf("content: %v", got)
	}
	// The root stands for its contents: no folder for it.
	entries, _ = e.d.ZipEntries(e.ctx, e.user.ID, []string{e.root.ID})
	if entries[0].Name() != "Docs/" {
		t.Fatalf("root: %+v", entries[0])
	}
}

func TestZipEntriesAreYourOwn(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	mine := e.upload(e.root, "mine.txt", "x", "")
	_, err := e.d.ZipEntries(e.ctx, bob.ID, []string{mine.ID})
	mustErr(t, err, drive.ErrNotFound)
}

// A file that cannot be read is left out and named: a link in place of a
// folder cannot smuggle anything into the zip.
func TestZipLeavesOutWhatItCannotRead(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	e.upload(docs, "a.txt", "mine", "")
	e.upload(e.root, "b.txt", "fine", "")
	entries, err := e.d.ZipEntries(e.ctx, e.user.ID, []string{e.root.ID})
	if err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	os.WriteFile(filepath.Join(outside, "a.txt"), []byte("OUTSIDE SECRET"), 0o644)
	os.Rename(e.disk("Docs"), e.disk("Docs.real"))
	if err := os.Symlink(outside, e.disk("Docs")); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := e.d.WriteZip(e.ctx, entries, &buf, ""); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(buf.Bytes(), []byte("OUTSIDE")) {
		t.Fatal("read through a link")
	}
	got := zipNames(t, buf.Bytes())
	if got["b.txt"] != "fine" || !strings.Contains(got["_files that could not be read.txt"], "Docs/a.txt") {
		t.Fatalf("zip: %v", got)
	}
}

// decryptEntry reads a WinZip AES entry by the format's own rules, written
// separately from the encrypting code.
func decryptEntry(t *testing.T, f *zip.File, password string) ([]byte, error) {
	t.Helper()
	if f.Method != 99 || f.Flags&1 == 0 || f.CRC32 != 0 {
		t.Fatalf("header: method %d flags %x crc %x", f.Method, f.Flags, f.CRC32)
	}
	if len(f.Extra) < 11 || binary.LittleEndian.Uint16(f.Extra) != 0x9901 || string(f.Extra[6:8]) != "AE" || f.Extra[8] != 3 {
		t.Fatalf("extra: %x", f.Extra)
	}
	method := binary.LittleEndian.Uint16(f.Extra[9:])
	rc, err := f.OpenRaw()
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(rc)
	salt, verifier := raw[:16], raw[16:18]
	body, auth := raw[18:len(raw)-10], raw[len(raw)-10:]
	keys, _ := pbkdf2.Key(sha1.New, password, salt, 1000, 66)
	if !bytes.Equal(keys[64:], verifier) {
		return nil, errors.New("wrong password")
	}
	m := hmac.New(sha1.New, keys[32:64])
	m.Write(body)
	if !hmac.Equal(m.Sum(nil)[:10], auth) {
		t.Fatal("authentication code does not match")
	}
	block, _ := aes.NewCipher(keys[:32])
	plain := make([]byte, len(body))
	var counter, stream [16]byte
	for i := range body {
		if i%16 == 0 {
			binary.LittleEndian.PutUint64(counter[:], uint64(i/16+1))
			block.Encrypt(stream[:], counter[:])
		}
		plain[i] = body[i] ^ stream[i%16]
	}
	if method == 8 {
		return io.ReadAll(flate.NewReader(bytes.NewReader(plain)))
	}
	return plain, nil
}

func TestEncryptedZip(t *testing.T) {
	e := setup(t)
	text := strings.Repeat("the quick brown fox ", 500)
	a := e.upload(e.root, "notes.txt", text, "")
	b := e.upload(e.root, "photo.jpg", "stored as it is", "")
	n, err := e.d.Compress(e.ctx, e.user.ID, e.root.ID, "secret", []string{a.ID, b.ID}, "open sesame")
	if err != nil {
		t.Fatal(err)
	}
	if n.Name != "secret.zip" {
		t.Fatalf("name %q", n.Name)
	}
	data := []byte(readFile(t, e.disk("secret.zip")))
	if bytes.Contains(data, []byte("quick brown")) || bytes.Contains(data, []byte("stored as it is")) {
		t.Fatal("content is readable in the zip")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range z.File {
		got, err := decryptEntry(t, f, "open sesame")
		if err != nil {
			t.Fatal(err)
		}
		want := map[string]string{"notes.txt": text, "photo.jpg": "stored as it is"}[f.Name]
		if string(got) != want {
			t.Fatalf("%s: %d bytes", f.Name, len(got))
		}
		if _, err := decryptEntry(t, f, "wrong"); err == nil {
			t.Fatal("wrong password accepted")
		}
	}
	if int(z.File[0].CompressedSize64) >= len(text) {
		t.Fatal("text was not compressed")
	}
	if os.Getenv("KEPT_KEEP_ZIP") != "" { // to try it with other tools
		os.WriteFile(os.Getenv("KEPT_KEEP_ZIP"), data, 0o644)
	}
}

func TestCompressKeepsTheOriginalsAndNeverReplaces(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.txt", "aaa", "")
	e.upload(e.root, "pack.zip", "already here", "")
	n, err := e.d.Compress(e.ctx, e.user.ID, e.root.ID, "pack", []string{a.ID}, "")
	if err != nil {
		t.Fatal(err)
	}
	if n.Name != "pack (2).zip" {
		t.Fatalf("name %q", n.Name)
	}
	if readFile(t, e.disk("pack.zip")) != "already here" || readFile(t, e.disk("a.txt")) != "aaa" {
		t.Fatal("something was changed")
	}
	if got := zipNames(t, []byte(readFile(t, e.disk("pack (2).zip")))); got["a.txt"] != "aaa" {
		t.Fatalf("zip %v", got)
	}
	entries, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "uploads"))
	if len(entries) != 0 {
		t.Fatalf("temporary files left: %v", entries)
	}
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 1 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	_, err = e.d.Compress(e.ctx, e.user.ID, e.root.ID, "toobig", []string{a.ID}, "")
	mustErr(t, err, drive.ErrQuotaExceeded)
}

func addUser(t *testing.T, e *env, name string) auth.User {
	t.Helper()
	u, err := auth.New(e.db).CreateUser(e.ctx, auth.NewUser{Username: name, Email: name + "@example.com", Password: "another good password"}, false,
		func(tx *sql.Tx, u auth.User) error { _, err := e.d.CreateRoot(e.ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func TestDeleteAccountRemovesEverythingOfThatAccountOnly(t *testing.T) {
	e := setup(t)
	mine := e.upload(e.root, "alice.txt", "alice's", "")
	bob := addUser(t, e, "bob")
	root, _ := e.d.Root(e.ctx, bob.ID)
	up := func(name, content, conflict string) drive.Node {
		u, err := e.d.CreateUpload(e.ctx, bob.ID, root.ID, name, int64(len(content)), conflict)
		if err != nil {
			t.Fatal(err)
		}
		_, n, err := e.d.WriteUpload(e.ctx, bob.ID, u.ID, 0, strings.NewReader(content))
		if err != nil || n == nil {
			t.Fatalf("upload: %v", err)
		}
		return *n
	}
	up("kept.txt", "one", "")
	up("kept.txt", "two", "replace") // a version
	trashed := up("old.txt", "old", "")
	if err := e.d.Trash(e.ctx, bob.ID, trashed.ID, trashed.Rev); err != nil {
		t.Fatal(err)
	}
	unfinished, err := e.d.CreateUpload(e.ctx, bob.ID, root.ID, "half.bin", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(e.cfg.FilesDir(), "bob")
	state := e.cfg.StateDir()

	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if e.exists(folder) {
		t.Fatal("their folder is still in its place: a new bob would find it")
	}
	e.settle()
	for _, p := range []string{folder, filepath.Join(state, "trash", trashed.ID), filepath.Join(state, "trash", "account-"+bob.ID), filepath.Join(state, "uploads", unfinished.ID)} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("still there: %s (%v)", p, err)
		}
	}
	for _, q := range []string{`SELECT count(*) FROM users WHERE id = ?`, `SELECT count(*) FROM nodes WHERE owner_id = ?`,
		`SELECT count(*) FROM change_log WHERE owner_id = ?`, `SELECT count(*) FROM upload_sessions WHERE user_id = ?`} {
		var n int
		if err := e.db.QueryRow(q, bob.ID).Scan(&n); err != nil || n != 0 {
			t.Errorf("%s: %d %v", q, n, err)
		}
	}
	// The other account is untouched.
	if readFile(t, e.disk("alice.txt")) != "alice's" {
		t.Fatal("alice's file")
	}
	if _, err := e.d.Get(e.ctx, e.user.ID, mine.ID); err != nil {
		t.Fatal(err)
	}
	// Someone new with the same name starts empty.
	bob2 := addUser(t, e, "bob")
	root2, _ := e.d.Root(e.ctx, bob2.ID)
	if items, err := e.d.List(e.ctx, bob2.ID, root2.ID); err != nil || len(items) != 0 {
		t.Fatalf("new bob: %v %v", items, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(e.cfg.FilesDir(), "bob")); len(entries) != 0 {
		t.Fatalf("new bob's folder: %v", entries)
	}
}

// If the database refuses, nothing is deleted from disk.
func TestDeleteAccountFailureLeavesEverything(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	folder := filepath.Join(e.cfg.FilesDir(), "bob")
	os.WriteFile(filepath.Join(folder, "keep.txt"), []byte("keep"), 0o640)
	cancelled, cancel := context.WithCancel(e.ctx)
	cancel()
	if err := e.d.DeleteAccount(cancelled, bob.ID, "bob"); err == nil {
		t.Fatal("no error")
	}
	if readFile(t, filepath.Join(folder, "keep.txt")) != "keep" {
		t.Fatal("file gone")
	}
	var n int
	e.db.QueryRow(`SELECT count(*) FROM users WHERE id = ?`, bob.ID).Scan(&n)
	if n != 1 {
		t.Fatal("user gone")
	}
	var disabled int
	e.db.QueryRow(`SELECT count(*) FROM users WHERE id = ? AND disabled_at IS NOT NULL`, bob.ID).Scan(&disabled)
	if disabled != 0 {
		t.Fatal("refused, and the account was disabled all the same")
	}
	// Never outside the files folder, whatever the name says.
	for _, bad := range []string{"", ".", "..", "../x", "a/b"} {
		if err := e.d.DeleteAccount(e.ctx, bob.ID, bad); err == nil {
			t.Errorf("name %q accepted", bad)
		}
	}
	e.db.QueryRow(`SELECT count(*) FROM users WHERE id = ?`, bob.ID).Scan(&n)
	if n != 1 {
		t.Fatal("user gone after refused names")
	}
}

// Stopped in the middle: the account is there with its files and nobody gets in as them; asking again
// finishes it, and its trash goes too.
func TestDeletingAnAccountCanBeFinished(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	svc := auth.New(e.db)
	token, _, err := svc.CreateSession(e.ctx, bob.ID, auth.Proof{}, auth.SessionMeta{})
	if err != nil {
		t.Fatal(err)
	}
	root, _ := e.d.Root(e.ctx, bob.ID)
	box, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, "Box", false)
	if err != nil {
		t.Fatal(err)
	}
	old, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, "Old", false)
	if err != nil || e.d.Trash(e.ctx, bob.ID, old.ID, old.Rev) != nil {
		t.Fatal(err)
	}
	// A row the database will not let go of, as a stop in the middle.
	refuse := `CREATE TRIGGER no_more BEFORE DELETE ON users BEGIN SELECT RAISE(ABORT, 'stopped'); END`
	allow := `DROP TRIGGER no_more`
	if dbtest.OnPostgres() {
		refuse = `CREATE FUNCTION no_more() RETURNS TRIGGER LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'stopped'; END $$;
			CREATE TRIGGER no_more BEFORE DELETE ON users FOR EACH ROW EXECUTE FUNCTION no_more()`
		allow = `DROP TRIGGER no_more ON users`
	}
	if _, err := e.db.Exec(refuse); err != nil {
		t.Fatal(err)
	}
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err == nil {
		t.Fatal("no error")
	}
	if _, err := svc.Authenticate(e.ctx, token); err == nil {
		t.Fatal("still signed in")
	}
	// Both of it: signed out where they are, and no way to sign in again.
	if n := e.rows(`SELECT count(*) FROM sessions WHERE user_id = ?`, bob.ID); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
	if n := e.rows(`SELECT count(*) FROM users WHERE id = ? AND disabled_at IS NOT NULL`, bob.ID); n != 1 {
		t.Fatal("the account is not disabled")
	}
	if !e.exists(filepath.Join(e.cfg.FilesDir(), "bob", "Box")) {
		t.Fatal("files gone before the account")
	}
	if _, err := e.db.Exec(allow); err != nil {
		t.Fatal(err)
	}
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	e.settle()
	if left, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "trash")); len(left) != 0 {
		t.Fatalf("left in the trash folder: %v", left)
	}
	if n := e.rows(`SELECT count(*) FROM nodes WHERE owner_id = ?`, bob.ID) + e.rows(`SELECT count(*) FROM deletions`); n != 0 {
		t.Fatalf("%d rows left", n)
	}
	_ = box
}

// Stopped anywhere on the way, the account is there, disabled, and so is every file of it: what is in its trash and in
// its locked folder too, for which a row had been all that says where they are. Before, those went from the disk while
// the database still had them, and what was to be deleted stood there for ever (2026-12-25). Asked again, all of it goes.
func TestAnAccountHalfDeletedLosesNoFile(t *testing.T) {
	if dbtest.OnPostgres() {
		t.Skip("told of SQLite's statements only")
	}
	stopped := 0
	for at := 1; ; at++ {
		e := setup(t)
		bob := addUser(t, e, "bob")
		root, err := e.d.Root(e.ctx, bob.ID)
		if err != nil {
			t.Fatal(err)
		}
		box, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, "Box", false)
		if err != nil {
			t.Fatal(err)
		}
		e.uploadAs(bob, box, "stays.txt", "stays")
		in, alone, locked := e.uploadAs(bob, box, "in.txt", "in the trash with its folder"), e.uploadAs(bob, root, "alone.txt", "in the trash"), e.uploadAs(bob, root, "a.jpg", "locked")
		if _, refused, err := e.d.LockMany(e.ctx, bob.ID, []string{locked.ID}); err != nil || len(refused) != 0 {
			t.Fatal(refused, err)
		}
		for _, id := range []string{alone.ID, box.ID} {
			n, err := e.d.Get(e.ctx, bob.ID, id)
			if err != nil || e.d.Trash(e.ctx, bob.ID, id, n.Rev) != nil {
				t.Fatal(id, err)
			}
		}
		files := map[string]string{e.inTrash(alone.ID): "in the trash", filepath.Join(e.inTrash(box.ID), "in.txt"): "in the trash with its folder", e.lockedAt(locked.ID): "locked"}

		// The server stops at the at-th statement of the deleting.
		ctx, stop := context.WithCancel(e.ctx)
		var said atomic.Int64
		quiet := db.Hear(func(string) {
			if said.Add(1) == int64(at) {
				stop()
			}
		})
		err = e.d.DeleteAccount(ctx, bob.ID, "bob")
		quiet()
		stop()
		there := e.rows(`SELECT count(*) FROM users WHERE id = ?`, bob.ID) == 1
		e.settle() // as the next start does
		if there {
			stopped++
			for p, want := range files {
				if b, rerr := os.ReadFile(p); rerr != nil || string(b) != want {
					t.Fatalf("stopped at statement %d (%v), the account is there and %s is not: %v", at, err, p, rerr)
				}
			}
			if p, perr := e.d.Deleting(e.ctx, bob.ID); perr != nil || p.Items != 0 {
				t.Fatalf("stopped at statement %d: %+v is said to be going on, %v", at, p, perr)
			}
			if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
				t.Fatalf("stopped at statement %d, asked again: %v", at, err)
			}
			e.settle()
		}
		for p := range files {
			if e.exists(p) {
				t.Fatalf("stopped at statement %d: %s is left behind", at, p)
			}
		}
		if n := e.rows(`SELECT count(*) FROM deletions`) + e.rows(`SELECT count(*) FROM nodes WHERE owner_id = ?`, bob.ID); n != 0 {
			t.Fatalf("stopped at statement %d: %d rows are left behind", at, n)
		}
		if in.ID == "" || err == nil { // it came to its end: every place to stop at was tried
			break
		}
	}
	if stopped < 10 {
		t.Fatalf("only stopped %d times", stopped)
	}
}
