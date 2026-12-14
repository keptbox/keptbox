package drive_test

// What the second part of the review before the release found (docs/reviews/2026-12-before-release.md):
// each test fails on the code as it was.

import (
	"archive/zip"
	"bytes"
	"cmp"
	"compress/flate"
	"context"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// wrappingZip says of its second file a size that brings the sum of both back to zero in 64 bits.
func wrappingZip(t *testing.T, body string) string {
	t.Helper()
	var b, packed bytes.Buffer
	fw, _ := flate.NewWriter(&packed, flate.BestCompression)
	io.WriteString(fw, body)
	fw.Close()
	zw := zip.NewWriter(&b)
	size := uint64(len(body))
	w, err := zw.CreateRaw(&zip.FileHeader{Name: "payload.bin", Method: zip.Deflate, CompressedSize64: uint64(packed.Len()),
		UncompressedSize64: size, CRC32: crc32.ChecksumIEEE([]byte(body))})
	if err != nil {
		t.Fatal(err)
	}
	w.Write(packed.Bytes())
	if _, err := zw.CreateRaw(&zip.FileHeader{Name: "wrap.bin", Method: zip.Store, UncompressedSize64: -size}); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestExtractRefusesSizesThatWrapAround(t *testing.T) {
	e := setup(t)
	z := e.upload(e.root, "wrap.zip", wrappingZip(t, strings.Repeat("\x00", 4<<20)), "")
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, z.Size+1000, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Extract(e.ctx, e.user.ID, z.ID, ""); !errors.Is(err, drive.ErrZipDishonest) {
		t.Fatalf("got %v", err)
	}
	var most int64
	if err := e.db.QueryRow(`SELECT COALESCE(MAX(size), 0) FROM nodes WHERE kind = 'file'`).Scan(&most); err != nil {
		t.Fatal(err)
	}
	if most > z.Size {
		t.Fatalf("a file of %d bytes was written past the quota, in the trash or not", most)
	}
}

// once runs f the first time only: a scan looks several times.
func once(f func()) func() {
	done := false
	return func() {
		if !done {
			done = true
			f()
		}
	}
}

// What a scan saw is old by the time it is applied. A folder renamed or moved in between, in KeptBox itself,
// leaves its files' own revisions as they were.
func TestScanLeavesAFolderMovedMeanwhile(t *testing.T) {
	name := func(s string) *string { return &s }
	for _, c := range []struct {
		what  string
		apart func(e *env, docs drive.Node) // while the scan is between looking and applying
		at    string                        // where the file is after it
	}{
		{"renamed", func(e *env, docs drive.Node) {
			if _, err := e.d.Update(e.ctx, e.user.ID, docs.ID, docs.Rev, drive.Change{Name: name("Archive")}); err != nil {
				e.t.Error(err)
			}
		}, "Archive/report.txt"},
		{"moved", func(e *env, docs drive.Node) {
			to := e.mustFind("Other")
			if _, err := e.d.Update(e.ctx, e.user.ID, docs.ID, docs.Rev, drive.Change{ParentID: &to.ID}); err != nil {
				e.t.Error(err)
			}
		}, "Other/Docs/report.txt"},
	} {
		t.Run(c.what, func(t *testing.T) {
			e := setup(t)
			e.mkdir(e.root, "Other")
			for i := range 20 {
				e.upload(e.root, "f"+string(rune('a'+i))+".txt", "x", "")
			}
			docs := e.mkdir(e.root, "Docs")
			e.upload(docs, "report.txt", "first", "")
			f := e.upload(docs, "report.txt", "second", "replace")
			// The file is away for the moment the scan looks, as when the folder's own rename comes between the
			// listing and the look at each file; it is back before the rename.
			path := e.disk("Docs", "report.txt")
			if err := os.Rename(path, path+"-away"); err != nil {
				t.Fatal(err)
			}
			e.d.SetBeforeApply(once(func() {
				if err := os.Rename(path+"-away", path); err != nil {
					t.Error(err)
				}
				c.apart(e, docs)
			}))
			e.scan()
			e.settle()
			got := e.mustFind(c.at)
			if got.ID != f.ID {
				t.Fatalf("the file became another one: %s, was %s", got.ID, f.ID)
			}
			vs, err := e.d.Versions(e.ctx, e.user.ID, f.ID)
			if err != nil || len(vs) != 1 {
				t.Fatalf("versions: %v %v", vs, err)
			}
		})
	}
}

// What was found in a folder goes to the folder that is there now, not to one that was there before.
func TestScanAddsNothingToAFolderMovedMeanwhile(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	e.write("Docs/new.txt", "new")
	archive := "Archive"
	e.d.SetBeforeApply(once(func() {
		if _, err := e.d.Update(e.ctx, e.user.ID, docs.ID, docs.Rev, drive.Change{Name: &archive}); err != nil {
			t.Error(err)
		}
		e.write("Docs/new.txt", "another one")
	}))
	e.scan()
	if n, ok := e.find("Archive/new.txt"); ok && n.Size != int64(len("new")) {
		t.Fatalf("the row says %d bytes, the file has 3", n.Size)
	}
	e.scan()
	if e.mustFind("Archive/new.txt").Size != 3 || e.mustFind("Docs/new.txt").Size != 11 {
		t.Fatal("the next scan did not set it right")
	}
}

func (e *env) used() (n int64) {
	e.t.Helper()
	if err := e.db.QueryRow(`SELECT COALESCE(SUM(size), 0) FROM nodes WHERE kind = 'file'`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func (e *env) into(id, parent string) {
	e.t.Helper()
	n, err := e.d.Get(e.ctx, e.user.ID, id)
	if err == nil {
		_, err = e.d.Update(e.ctx, e.user.ID, id, n.Rev, drive.Change{ParentID: &parent})
	}
	if err != nil {
		e.t.Error(err)
	}
}

func TestCopyCountsWhatComesInMeanwhile(t *testing.T) {
	e := setup(t)
	big := e.upload(e.root, "big.bin", strings.Repeat("b", 900), "")
	a := e.mkdir(e.root, "A")
	e.upload(a, "seed.bin", "0123456789", "")
	late := e.mkdir(a, "late")
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 1000 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	e.d.SetBeforeCopyList(once(func() { e.into(big.ID, late.ID) }))
	if _, err := e.d.Copy(e.ctx, e.user.ID, a.ID, e.root.ID); !errors.Is(err, drive.ErrQuotaExceeded) {
		t.Errorf("got %v", err)
	}
	if n := e.used(); n > 1000 {
		t.Fatalf("%d bytes with a quota of 1000", n)
	}
}

func TestCopyNeverCopiesItsOwnCopy(t *testing.T) {
	e := setup(t)
	a, b := e.mkdir(e.root, "A"), e.mkdir(e.root, "B")
	e.upload(a, "seed.bin", "0123456789", "")
	late := e.mkdir(a, "late")
	lists := 0
	e.d.SetBeforeCopyList(func() {
		if lists++; lists == 1 {
			e.into(b.ID, late.ID) // the copy is in B, and B is now in what is copied
		}
		if lists > 50 {
			panic("the copy goes round without end")
		}
	})
	if _, err := e.d.Copy(e.ctx, e.user.ID, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if n := e.used(); n != 20 {
		t.Fatalf("%d bytes, want the original and one copy", n)
	}
}

// A zip is larger than what goes in when that is many small files: names alone fill it.
func TestCompressCountsWhatItWrites(t *testing.T) {
	e := setup(t)
	f := e.mkdir(e.root, "F")
	for i := range 40 {
		e.upload(f, fmt.Sprintf("%s-%d", strings.Repeat("n", 200), i), "", "")
	}
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 1000 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	for _, password := range []string{"", "secret"} {
		if _, err := e.d.Compress(e.ctx, e.user.ID, e.root.ID, "out", []string{f.ID}, password); !errors.Is(err, drive.ErrQuotaExceeded) {
			t.Errorf("password %q: got %v", password, err)
		}
	}
	if n := e.used(); n > 1000 {
		t.Fatalf("%d bytes with a quota of 1000", n)
	}
	if left, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "uploads")); len(left) != 0 {
		t.Fatalf("files left behind: %v", left)
	}
}

// An encrypted entry is written whole beside the zip first, on KeptBox's own disk wherever the zip goes.
func TestEncryptingKeepsTheReserveOfKeptBoxsDisk(t *testing.T) {
	e, disk, top := writableDisk(t)
	film := make([]byte, 300<<10)
	rand.NewChaCha8([32]byte{1}).Read(film)
	f := e.upload(top, "film.mkv", string(film), "")
	e.d.SetStatfs(func(p string) (int64, int64, bool) {
		if strings.HasPrefix(p, disk) {
			return 1 << 40, 1 << 41, true
		}
		used := int64(0) // as a real disk, with less free as files grow on it
		left, _ := os.ReadDir(filepath.Join(e.cfg.StateDir(), "uploads"))
		for _, f := range left {
			if fi, err := f.Info(); err == nil {
				used += fi.Size()
			}
		}
		return drive.DiskReserve + 100<<10 - used, 1 << 40, true
	})
	_, err := e.d.Compress(e.ctx, e.user.ID, top.ID, "out", []string{f.ID}, "secret")
	mustErr(t, err, drive.ErrDiskFull)
	if _, err := e.d.Compress(e.ctx, e.user.ID, top.ID, "out", []string{f.ID}, ""); err != nil {
		t.Fatalf("without a password nothing goes there: %v", err)
	}
}

// Who started an upload is known from its first moment: two at once count for the same person.
func TestAMembersUploadCountsForThemAtOnce(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{
		{UserID: e.user.ID, Write: true}, {UserID: bob.ID, Write: true, Limit: i64(1000)}}})
	top := e.child(e.root.ID, "Big")
	as := drive.WithActor(e.ctx, bob.ID)
	u, err := e.d.CreateUpload(as, e.user.ID, top.ID, "a.bin", 900, "")
	if err != nil || u.StartedBy != bob.ID {
		t.Fatalf("%+v %v", u, err)
	}
	_, err = e.d.CreateUpload(as, e.user.ID, top.ID, "b.bin", 900, "")
	mustErr(t, err, drive.ErrDiskLimit)
}

// slowBody gives its first byte, waits to be let on, then gives the rest.
type slowBody struct {
	rest    io.Reader
	first   bool
	started chan struct{}
	goOn    chan struct{}
}

func (b *slowBody) Read(p []byte) (int, error) {
	if !b.first {
		b.first = true
		p[0] = 'x'
		return 1, nil
	}
	if b.started != nil {
		close(b.started)
		b.started = nil
		<-b.goOn
	}
	return b.rest.Read(p)
}

// An upload whose link is turned off, or whose time runs out, while its last bytes are still coming in is not
// put in place: its room has gone to others from that moment.
func TestAnUploadEndedMeanwhileIsNotPutInPlace(t *testing.T) {
	for _, what := range []string{"link", "time"} {
		t.Run(what, func(t *testing.T) {
			e := setup(t)
			link := ""
			if what == "link" {
				link = "link-1"
				if _, err := e.db.Exec(`INSERT INTO share_links (id, node_id, token_hash, allow_upload, created_by, created_at)
					VALUES ('link-1', ?, 'hash-1', 1, ?, 1)`, e.root.ID, e.user.ID); err != nil {
					t.Fatal(err)
				}
			}
			now := time.Now()
			var mu sync.Mutex
			e.d.SetNow(func() time.Time { mu.Lock(); defer mu.Unlock(); return now })
			u, err := e.d.CreateUploadVia(e.ctx, e.user.ID, e.root.ID, "late.bin", 900, "", link)
			if err != nil {
				t.Fatal(err)
			}
			body := &slowBody{rest: strings.NewReader(strings.Repeat("x", 899)), started: make(chan struct{}), goOn: make(chan struct{})}
			started, done := body.started, make(chan error)
			go func() {
				_, _, err := e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, body)
				done <- err
			}()
			<-started
			if what == "link" {
				if _, err := e.db.Exec(`UPDATE share_links SET revoked_at = 5 WHERE id = 'link-1'`); err != nil {
					t.Fatal(err)
				}
			} else {
				mu.Lock()
				now = now.Add(drive.UploadTTL + time.Minute)
				mu.Unlock()
			}
			close(body.goOn)
			mustErr(t, <-done, drive.ErrNotFound)
			if got := e.namesIn(e.root.ID); len(got) != 0 {
				t.Fatalf("put in place: %v", got)
			}
		})
	}
}

// Brought back from inside a trashed folder whose own place is gone, a file stays on its disk.
func TestBringBackFromInsideStaysOnItsDisk(t *testing.T) {
	e, disk, top := writableDisk(t)
	outer := e.mkdir(top, "Outer")
	inner := e.mkdir(outer, "Inner")
	f := e.upload(inner, "huge.bin", strings.Repeat("h", 5000), "")
	for _, id := range []string{inner.ID, outer.ID} {
		n, err := e.d.Get(e.ctx, e.user.ID, id)
		if err == nil {
			err = e.d.Trash(e.ctx, e.user.ID, id, n.Rev)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = 100 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, f.ID); err != nil {
		t.Fatal(err)
	}
	if !e.exists(filepath.Join(disk, "Inner", "huge.bin")) || e.exists(e.disk("Inner")) {
		t.Fatal("it left the disk it was on")
	}
}

// Within a transaction nothing asks the database for a second connection: with all of them in such
// transactions nobody would ever get one.
func TestChoosingFoldersNeedsOneConnection(t *testing.T) {
	e := setup(t)
	e.db.SetMaxOpenConns(1)
	defer e.db.SetMaxOpenConns(0)
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()
	_, err := e.d.SetTypeExclusions(ctx, e.user.ID, "images", []string{"nothing-of-this-name"})
	mustErr(t, err, drive.ErrNotFound)
	if ctx.Err() != nil {
		t.Fatal("it waited for a second connection until it was given up")
	}
}

// Cleaning up while the server stops: not being able to ask about an upload is not the answer that it is
// nobody's.
func TestCleaningUpInterruptedRemovesNoUpload(t *testing.T) {
	e := setup(t)
	u, err := e.d.CreateUpload(e.ctx, e.user.ID, e.root.ID, "paused.bin", 10, "")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(e.cfg.StateDir(), "uploads", u.ID)
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	// The rows are read, and then no question is answered any more.
	ctx, cancel := context.WithCancel(e.ctx)
	e.d.SetNow(func() time.Time { time.AfterFunc(0, cancel); return time.Now() })
	for range 20 {
		e.d.CleanupUploads(ctx)
		if !e.exists(p) {
			t.Fatal("an upload that can still go on lost its file")
		}
	}
	e.d.SetNow(time.Now)
	if err := e.d.CleanupUploads(e.ctx); err != nil || !e.exists(p) {
		t.Fatalf("a clean run: %v", err)
	}
}

// An older version no larger than the file still takes room: both are on the disk afterwards.
func TestBringingBackAVersionKeepsTheReserve(t *testing.T) {
	e := setup(t)
	f := e.upload(e.root, "a.bin", strings.Repeat("a", 400<<10), "")
	cur := e.upload(e.root, "a.bin", strings.Repeat("b", 400<<10), "replace")
	vs, err := e.d.Versions(e.ctx, e.user.ID, f.ID)
	if err != nil || len(vs) != 1 {
		t.Fatalf("%v %v", vs, err)
	}
	free := int64(drive.DiskReserve + 100<<10)
	e.d.SetStatfs(func(string) (int64, int64, bool) { return free, 1 << 40, true })
	_, err = e.d.RestoreVersion(e.ctx, e.user.ID, f.ID, vs[0].ID, cur.Rev)
	mustErr(t, err, drive.ErrDiskFull)
	// With room on the disk it goes, also where the quota is full: versions do not count.
	free = drive.DiskReserve + 500<<10
	if _, err := e.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, 400<<10, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.RestoreVersion(e.ctx, e.user.ID, f.ID, vs[0].ID, cur.Rev); err != nil {
		t.Fatal(err)
	}
}

// Merging several people into one at the same time loses none of their faces.
func TestMergingPeopleAtOnceLosesNobody(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(3, 4))
	for i := range 8 {
		n := e.upload(e.root, fmt.Sprintf("p%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:%02d 10:00:00", i+1)), "")
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(uint64(1000+i*77), 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := e.db.Query(`SELECT id FROM people`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for rows.Next() {
		var id string
		rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 8 {
		t.Fatalf("%d people", len(ids))
	}
	var wg sync.WaitGroup
	for _, id := range ids[1:] {
		wg.Go(func() {
			if err := e.d.MergePeople(e.ctx, e.user.ID, id, ids[0]); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	var faces, has int
	if err := e.db.QueryRow(`SELECT faces, (SELECT count(*) FROM faces WHERE person_id = p.id) FROM people p WHERE id = ?`, ids[0]).Scan(&faces, &has); err != nil {
		t.Fatal(err)
	}
	if faces != 8 || has != 8 {
		t.Fatalf("counts %d faces, has %d, want 8", faces, has)
	}
}

// Someone who closes the page while a folder moves to another disk leaves no half copy there.
func TestAMoveGivenUpLeavesNoHalfCopy(t *testing.T) {
	e, _, top := writableDisk(t)
	trip := e.mkdir(e.root, "Trip")
	e.upload(trip, "a.txt", "one", "")
	e.mkdir(trip, "More")
	trip = e.child(e.root.ID, "Trip")
	ctx, cancel := context.WithCancel(e.ctx)
	e.d.SetBeforeCopyList(cancel)
	if _, err := e.d.Update(ctx, e.user.ID, trip.ID, trip.Rev, drive.Change{ParentID: ptr(top.ID)}); err == nil {
		t.Fatal("no error")
	}
	if got := e.namesIn(top.ID); slices.Contains(got, "Trip") {
		t.Fatalf("a half copy stayed: %v", got)
	}
	if !e.exists(e.disk("Trip", "a.txt")) {
		t.Fatal("the original went")
	}
}

// An account on its way out: a scan puts nothing back, and what comes in meanwhile is deleted too.
func TestDeletingAnAccountWhileItsFilesChange(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	root, _ := e.d.Root(e.ctx, bob.ID)
	var dirs []drive.Node
	for i := range 60 {
		n, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, fmt.Sprintf("d%02d", i), false)
		if err != nil {
			t.Fatal(err)
		}
		dirs = append(dirs, n)
	}
	// Once the account is disabled, and while its rows go.
	added := 0
	var wg sync.WaitGroup
	commits := 0
	e.d.SetBeforeCommit(func() error {
		if commits++; commits == 1 {
			wg.Go(func() {
				for i, n := range slices.Backward(dirs) {
					if _, err := e.d.Mkdir(e.ctx, bob.ID, n.ID, fmt.Sprintf("late%d", i), false); err == nil {
						added++
					}
				}
			})
		}
		return nil
	})
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	e.d.SetBeforeCommit(nil)
	t.Log("made meanwhile:", added)
	var n int
	if err := e.db.QueryRow(`SELECT count(*) FROM nodes WHERE owner_id = ?`, bob.ID).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows left, %v", n, err)
	}
}

func TestAScanPassesOverADisabledAccount(t *testing.T) {
	e := setup(t)
	e.write("put.txt", "there")
	if _, err := e.db.Exec(`UPDATE users SET disabled_at = 5 WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.scan(); res.Added != 0 {
		t.Fatalf("%+v", res)
	}
	if _, err := e.db.Exec(`UPDATE users SET disabled_at = NULL WHERE id = ?`, e.user.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.scan(); res.Added != 1 {
		t.Fatalf("enabled again: %+v", res)
	}
}

// anotherAdmin makes an account that looks after the server when e's is gone.
func anotherAdmin(t *testing.T, e *env) auth.User {
	t.Helper()
	u := addUser(t, e, "carol")
	if _, err := e.db.Exec(`UPDATE users SET is_admin = 1 WHERE id = ?`, u.ID); err != nil {
		t.Fatal(err)
	}
	return u
}

// Two administrators who delete each other at the same moment leave one.
func TestTheLastAdministratorStays(t *testing.T) {
	for range 5 {
		e := setup(t)
		carol := anotherAdmin(t, e)
		var all sync.WaitGroup
		errs := make([]error, 2)
		for i, u := range []auth.User{e.user, carol} {
			all.Add(1)
			go func() {
				defer all.Done()
				errs[i] = e.d.DeleteAccount(e.ctx, u.ID, u.Username)
			}()
		}
		all.Wait()
		var left int
		if err := e.db.QueryRow(`SELECT count(*) FROM users WHERE is_admin = 1 AND disabled_at IS NULL`).Scan(&left); err != nil {
			t.Fatal(err)
		}
		if left != 1 || !errors.Is(cmp.Or(errs...), auth.ErrLastAdmin) {
			t.Fatalf("%d left, %v", left, errs)
		}
	}
}

// What a link may take is asked when a file has come, not only when it starts: it may have been lowered, or
// another file have come first.
func TestALinksLimitHoldsAtTheEndToo(t *testing.T) {
	e := setup(t)
	shares, err := share.New(e.ctx, e.db)
	if err != nil {
		t.Fatal(err)
	}
	box := e.mkdir(e.root, "Inbox")
	most := int64(1000)
	l, err := shares.Create(e.ctx, e.user.ID, box.ID, true, share.Options{AllowUpload: true, MaxUploadBytes: &most})
	if err != nil {
		t.Fatal(err)
	}
	u, err := e.d.CreateUploadVia(e.ctx, e.user.ID, box.ID, "late.bin", 600, "", l.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`UPDATE share_links SET max_upload_bytes = 500 WHERE id = ?`, l.ID); err != nil {
		t.Fatal(err)
	}
	_, _, err = e.d.WriteUpload(e.ctx, e.user.ID, u.ID, 0, strings.NewReader(strings.Repeat("x", 600)))
	mustErr(t, err, drive.ErrLinkFull)
	if got := e.namesIn(box.ID); len(got) != 0 {
		t.Errorf("it got in: %v", got)
	}
	// And a limit that cannot be read is not no limit.
	gone, cancel := context.WithCancel(e.ctx)
	cancel()
	if _, err := e.d.CreateUploadVia(gone, e.user.ID, box.ID, "more.bin", 5000, "", l.ID); err == nil {
		t.Error("started without knowing the limit")
	}
}

// committedThenKilled replaces a file's content and stops the server before it cleans up: what the file held
// still waits beside it.
func (e *env) committedThenKilled(name, content string) (aside string) {
	e.t.Helper()
	n := e.child(e.root.ID, name)
	before := filepath.Join(e.t.TempDir(), "before")
	if err := os.Link(e.disk(name), before); err != nil {
		e.t.Fatal(err)
	}
	e.upload(e.root, name, content, "replace")
	aside = e.disk(name + ".kept-old-" + n.ID)
	if err := os.Rename(before, aside); err != nil {
		e.t.Fatal(err)
	}
	return aside
}

func TestWhatWaitedAsideDoesNotComeBack(t *testing.T) {
	start := func(t *testing.T) (*env, drive.Node, string) {
		e := setup(t)
		a := e.upload(e.root, "a.txt", "AAAA", "")
		e.upload(e.root, "b.txt", "AAAA", "")
		e.upload(e.root, "b.txt", "XXXX", "replace")
		return e, a, e.committedThenKilled("a.txt", "BBBB")
	}
	t.Run("taken away outside", func(t *testing.T) {
		e, a, _ := start(t)
		if err := os.Remove(e.disk("a.txt")); err != nil {
			t.Fatal(err)
		}
		if res := e.housekeeping(); res.Removed != 1 {
			t.Errorf("%d removed", res.Removed)
		}
		if _, err := e.d.Get(e.ctx, e.user.ID, a.ID); !errors.Is(err, drive.ErrNotFound) {
			t.Errorf("it holds %q again", e.read(a.ID))
		}
	})
	t.Run("moved outside", func(t *testing.T) {
		e, a, _ := start(t)
		if err := os.Rename(e.disk("a.txt"), e.disk("c.txt")); err != nil {
			t.Fatal(err)
		}
		e.housekeeping()
		if c := e.child(e.root.ID, "c.txt"); c.ID != a.ID || e.read(a.ID) != "BBBB" {
			t.Errorf("moved to %s, holding %q", c.ID, e.read(a.ID))
		}
	})
	t.Run("replaced again", func(t *testing.T) {
		e, a, aside := start(t)
		e.upload(e.root, "c.txt", "BBBB", "")
		e.upload(e.root, "c.txt", "CCCC", "replace") // so a's next replace puts its content aside too
		if err := e.replaceWith(e.root, "a.txt", "DDDD")(); err != nil {
			t.Fatal(err)
		}
		if got := e.versionsOf(a.ID); len(got) != 2 || got[0] != "BBBB" || got[1] != "AAAA" {
			t.Errorf("versions: %q", got)
		}
		if _, err := os.Lstat(aside); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("still beside it: %v", err)
		}
	})
	t.Run("changed outside", func(t *testing.T) {
		e, a, _ := start(t)
		if err := os.WriteFile(e.disk("a.txt"), []byte("by hand"), 0o640); err != nil {
			t.Fatal(err)
		}
		e.housekeeping()
		if got := e.versionsOf(a.ID); len(got) != 1 || got[0] != "AAAA" {
			t.Errorf("versions: %q", got)
		}
	})
	t.Run("nothing happens to it", func(t *testing.T) {
		e, a, aside := start(t)
		e.housekeeping()
		if _, err := os.Lstat(aside); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("still beside it: %v", err)
		}
		if got := e.read(a.ID); got != "BBBB" {
			t.Errorf("now %q", got)
		}
	})
}

// A file's content waits in the store for the next scan, and meanwhile another's version comes to need it.
func TestAnotherVersionOfTheSameContentLosesNothing(t *testing.T) {
	for _, landed := range []bool{false, true} { // whether the new content had come in its place
		e := setup(t)
		a := e.upload(e.root, "a.txt", "same", "")
		e.upload(e.root, "b.txt", "same", "")
		e.dies(e.replaceWith(e.root, "a.txt", "lost"))
		if !landed {
			if err := os.Remove(e.disk("a.txt")); err != nil {
				t.Fatal(err)
			}
		}
		e.upload(e.root, "b.txt", "new", "replace")
		if res := e.housekeeping(); res.Removed != 0 {
			t.Fatalf("%d removed", res.Removed)
		}
		want, versions := "same", 0
		if landed {
			want, versions = "lost", 1
		}
		if got := e.read(a.ID); got != want {
			t.Errorf("now %q, want %q", got, want)
		}
		if got := e.versionsOf(a.ID); len(got) != versions || (versions == 1 && got[0] != "same") {
			t.Errorf("its versions: %q", got)
		}
		if got := e.versionsOf(e.child(e.root.ID, "b.txt").ID); len(got) != 1 || got[0] != "same" {
			t.Errorf("the other's versions: %q", got)
		}
	}
}

// The same, with the other's replace between the scan's look and its move.
func TestPuttingBackTakesNoVersionsContent(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.txt", "same", "")
	e.upload(e.root, "b.txt", "same", "")
	e.dies(e.replaceWith(e.root, "a.txt", "lost"))
	if err := os.Remove(e.disk("a.txt")); err != nil {
		t.Fatal(err)
	}
	e.d.SetBeforePutBack(func() {
		e.d.SetBeforePutBack(nil)
		e.upload(e.root, "b.txt", "new", "replace")
	})
	e.housekeeping()
	e.housekeeping()
	if got := e.versionsOf(e.child(e.root.ID, "b.txt").ID); len(got) != 1 || got[0] != "same" {
		t.Errorf("the other's versions: %q", got)
	}
	if got := e.read(a.ID); got != "same" {
		t.Errorf("now %q", got)
	}
}

// Changed outside KeptBox and replaced before a scan saw that: the version is what it held, and nobody else's
// content of the old hash becomes that.
func TestAChangeOutsideBeforeAReplaceIsKeptAsItIs(t *testing.T) {
	e := setup(t)
	a := e.upload(e.root, "a.txt", "AAAA", "")
	e.upload(e.root, "b.txt", "AAAA", "")
	if err := os.WriteFile(e.disk("a.txt"), []byte("by hand"), 0o640); err != nil {
		t.Fatal(err)
	}
	e.upload(e.root, "a.txt", "new", "replace")
	e.upload(e.root, "b.txt", "new", "replace")
	if got := e.versionsOf(a.ID); len(got) != 1 || got[0] != "by hand" {
		t.Errorf("its versions: %q", got)
	}
	if got := e.versionsOf(e.child(e.root.ID, "b.txt").ID); len(got) != 1 || got[0] != "AAAA" {
		t.Errorf("the other's versions: %q", got)
	}
}

// After the model was changed there are people of both for a while, whose numbers are of different lengths. Put
// together they stopped the server at the next photo of theirs, and again at each start.
func TestPeopleOfTwoModelsStayApart(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(3, 4))
	var photos []drive.Node
	for i := range 4 {
		photos = append(photos, e.upload(e.root, fmt.Sprintf("p%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	engine := func(name string) {
		t.Helper()
		if _, err := e.d.FacesEngine(e.ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	wide := make([]float32, drive.FaceSizeArcFace)
	for i := range wide {
		wide[i] = float32(r.NormFloat64())
	}
	save := func(n drive.Node, face []float32) {
		t.Helper()
		if err := e.d.SaveFaces(e.ctx, n, found(face)); err != nil {
			t.Fatal(err)
		}
	}
	engine("face_detection_yunet_2023mar.onnx face_recognition_sface_2021dec.onnx")
	for _, n := range photos[:3] {
		save(n, faceOf(11, 0.1, r))
	}
	engine("face_detection_yunet_2023mar.onnx arcface_w600k_r50.onnx")
	save(photos[3], wide)
	var old, new string
	if err := e.db.QueryRow(`SELECT person_id FROM faces WHERE node_id = ?`, photos[0].ID).Scan(&old); err != nil {
		t.Fatal(err)
	}
	if err := e.db.QueryRow(`SELECT person_id FROM faces WHERE node_id = ?`, photos[3].ID).Scan(&new); err != nil {
		t.Fatal(err)
	}
	for _, way := range [][2]string{{old, new}, {new, old}} {
		if err := e.d.MergePeople(e.ctx, e.user.ID, way[0], way[1]); !errors.Is(err, drive.ErrFacesDiffer) {
			t.Errorf("put together: %v", err)
		}
	}
	// A server that let them be put together before goes on all the same.
	if _, err := e.db.Exec(`UPDATE faces SET person_id = ? WHERE person_id = ?`, new, old); err != nil {
		t.Fatal(err)
	}
	for _, n := range photos[:3] {
		save(n, wide)
	}
	if err := e.d.RemovePhotoFromPerson(e.ctx, e.user.ID, new, photos[3].ID); err != nil {
		t.Error(err)
	}
}

// Photos on their way into an album while their owner is taken out of it: they could neither see nor take out
// what went in after that.
func TestWhatComesAfterLeavingAnAlbumStaysOut(t *testing.T) {
	for _, way := range []string{"left", "may only look"} {
		e := setup(t)
		n := e.upload(e.root, "a.jpg", "pic", "")
		album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{n.ID})
		if err != nil {
			t.Fatal(err)
		}
		bob := addUser(t, e, "bob")
		root, err := e.d.Root(e.ctx, bob.ID)
		if err != nil {
			t.Fatal(err)
		}
		tmp := filepath.Join(t.TempDir(), "b")
		if err := os.WriteFile(tmp, []byte("bob's"), 0o600); err != nil {
			t.Fatal(err)
		}
		his, err := e.d.ImportFile(e.ctx, bob.ID, root.ID, "b.jpg", tmp)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.d.ShareAlbum(e.ctx, e.user.ID, album.ID, bob.ID, true); err != nil {
			t.Fatal(err)
		}
		e.d.SetBeforeAlbumAdd(func() {
			if way == "left" {
				err = e.d.LeaveAlbum(e.ctx, bob.ID, album.ID, bob.ID)
			} else {
				err = e.d.ShareAlbum(e.ctx, e.user.ID, album.ID, bob.ID, false)
			}
			if err != nil {
				t.Error(err)
			}
		})
		if _, _, err := e.d.AddToAlbum(e.ctx, bob.ID, album.ID, []string{his.ID}); err == nil {
			t.Errorf("%s: no error", way)
		}
		count := func() int {
			t.Helper()
			items, err := e.d.AlbumItems(e.ctx, e.user.ID, album.ID)
			if err != nil {
				t.Fatal(err)
			}
			return len(items)
		}
		if count() != 1 {
			t.Errorf("%s: %d in it", way, count())
		}
		// Left there by a server before this: not shown either.
		if _, err := e.db.Exec(`INSERT INTO album_items (album_id, node_id, added_by, added_at) VALUES (?, ?, ?, 1) ON CONFLICT DO NOTHING`, album.ID, his.ID, bob.ID); err != nil {
			t.Fatal(err)
		}
		if count() != 1 {
			t.Errorf("%s: %d in it, with one of before", way, count())
		}
	}
}
