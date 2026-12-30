package drive_test

import (
	"math/rand/v2"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A photo that goes into the locked folder, the vault or the trash while an album is told of it stays out of the album.
func TestAPhotoHiddenMeanwhileStaysOutOfTheAlbum(t *testing.T) {
	for what, hide := range map[string]func(e *env, vault, n drive.Node){
		"locked":  func(e *env, _, n drive.Node) { e.lock(n.ID) },
		"trashed": func(e *env, _, n drive.Node) { e.trash(n) },
		"sealed": func(e *env, vault, n drive.Node) {
			if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &vault.ID}); err != nil {
				e.t.Fatal(err)
			}
			e.vault()
			if err := e.d.SetVaultItem(e.ctx, e.user.ID, n.ID, "sealed", 0); err != nil {
				e.t.Fatal(err)
			}
		},
	} {
		t.Run(what, func(t *testing.T) {
			e := setup(t)
			vault := e.mkdir(e.root, drive.VaultFolder)
			n, stays := e.upload(e.root, "a.jpg", "a picture", ""), e.upload(e.root, "b.jpg", "another", "")
			album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", nil)
			if err != nil {
				t.Fatal(err)
			}
			e.d.SetBeforeAlbumAdd(once(func() { hide(e, vault, n) }))
			if added, _, err := e.d.AddToAlbum(e.ctx, e.user.ID, album.ID, []string{n.ID, stays.ID}); err != nil || added != 1 {
				t.Errorf("%d added, %v", added, err)
			}
			if got := e.rows(`SELECT count(*) FROM album_items WHERE node_id = ?`, n.ID); got != 0 {
				t.Error("in the album all the same")
			}
		})
	}
}

// What is in the vault's folder does not go into the locked folder, which the server can read: also before the app has told of it.
func TestNothingOfTheVaultFolderGoesIntoTheLockedFolder(t *testing.T) {
	e := setup(t)
	vault := e.mkdir(e.root, drive.VaultFolder)
	e.lockRefused(e.upload(vault, "a.bin", "sealed", "").ID, drive.ErrLockVault)
	e.lockRefused(e.upload(e.mkdir(vault, "Sub"), "b.bin", "sealed", "").ID, drive.ErrLockVault)
}

// The lists of photos to clean up forget at once what went into the locked folder, and answer nothing about it.
func TestALockedPhotoIsNotInTheListsToCleanUp(t *testing.T) {
	e := setup(t)
	a := e.shot("a.jpg", "2026:05:01 10:00:00", 0xff00ff00ff00ff00, 700)
	b := e.shot("b.jpg", "2026:05:01 10:00:01", 0xff00ff00ff00ff07, 900)
	if got := e.toClean(); len(got.Similar) != 1 {
		t.Fatalf("%+v", got)
	}
	e.lock(a.ID)
	if got := e.toClean(); len(got.Similar) != 0 {
		t.Errorf("%+v", got)
	}
	if n, err := e.d.KeepPhotos(e.ctx, e.user.ID, []string{a.ID, b.ID}); err != nil || n != 1 {
		t.Errorf("%d kept, %v", n, err)
	}
}

// Who is in a photo of the locked folder is neither told nor changed; with the last photo of somebody that is deleted for good, or goes into the
// vault, their name and what they look like go too.
func TestAPersonGoesWithTheirLastPhoto(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(5, 6))
	vault := e.mkdir(e.root, drive.VaultFolder)
	photo := func(name string, who uint64) drive.Node {
		n := e.upload(e.root, name, drive.PhotoTaken("2024:11:01 10:00:00")+name, "")
		e.readPhotos()
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(who, 0.1, r))); err != nil {
			t.Fatal(err)
		}
		return n
	}
	all := []drive.Node{photo("a1.jpg", 41), photo("a2.jpg", 41), photo("a3.jpg", 41), photo("b1.jpg", 77), photo("b2.jpg", 77), photo("b3.jpg", 77)}
	people := func() int { return e.rows(`SELECT count(*) FROM people`) }
	who := func(n drive.Node) (id string) {
		if err := e.db.QueryRow(`SELECT person_id FROM faces WHERE node_id = ?`, n.ID).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	if people() != 2 || who(all[0]) == who(all[3]) {
		t.Fatal("not two people")
	}

	e.lock(all[0].ID)
	if err := e.d.RemovePhotoFromPerson(e.ctx, e.user.ID, who(all[0]), all[0].ID); err == nil {
		t.Error("a photo in the locked folder was found")
	}
	e.unlock(all[0].ID)

	for i, n := range all[:3] {
		e.trash(n)
		if err := e.purge(n.ID); err != nil {
			t.Fatal(err)
		}
		if want := map[bool]int{true: 1, false: 2}[i == 2]; people() != want {
			t.Errorf("%d people after %d of 3 photos went", people(), i+1)
		}
	}
	// Into the vault as the app does it: sealed, sent, and the plain one deleted.
	left := who(all[3])
	for _, n := range all[3:5] {
		e.upload(vault, n.Name+".kbv", "sealed", "")
		e.trash(n)
		if err := e.purge(n.ID); err != nil {
			t.Fatal(err)
		}
	}
	var faces int
	if err := e.db.QueryRow(`SELECT faces FROM people WHERE id = ?`, left).Scan(&faces); err != nil || faces != 1 {
		t.Errorf("a sum of %d faces, %v", faces, err)
	}
}

// How far back a folder can go says nothing of the locked folder.
func TestRewindingSaysNothingOfTheLockedFolder(t *testing.T) {
	e := setup(t)
	docs := e.mkdir(e.root, "Docs")
	day := 24 * time.Hour.Milliseconds()
	now := time.Now().UnixMilli()
	n := e.upload(docs, "private.jpg", "a picture", "")
	e.db.Exec(`UPDATE change_log SET at = ?`, now-3*day)
	e.db.Exec(`UPDATE nodes SET created_at = ? WHERE id != ?`, now-3*day, n.ID)
	e.db.Exec(`UPDATE nodes SET created_at = ? WHERE id = ?`, now-90*day, n.ID)
	before, err := e.d.RewindRange(e.ctx, e.user.ID, "", 0)
	if err != nil || before.From != now-90*day || len(before.Changes) != 1 {
		t.Fatalf("%+v %v", before, err)
	}
	e.lock(n.ID)
	after, err := e.d.RewindRange(e.ctx, e.user.ID, "", 0)
	if err != nil || after.From != now-3*day {
		t.Errorf("from %d days ago, %v", (now-after.From)/day, err)
	}
	for _, h := range after.Changes {
		if now-h.At < day {
			t.Errorf("the hour it was locked is told: %+v", h)
		}
	}
	if _, err := os.Stat(e.lockedAt(n.ID)); err != nil || !strings.Contains(e.readLocked(n.ID), "a picture") {
		t.Error("not locked", err)
	}
}
