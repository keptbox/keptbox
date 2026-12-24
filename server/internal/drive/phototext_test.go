package drive_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// The text in photos (ADR 0071): found by the same search as a document's, only by who may see the photo, and gone
// when the photo is.

func (e *env) toRead() (names []string) {
	e.t.Helper()
	nodes, err := e.d.PhotosToRead(e.ctx, 100)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, n := range nodes {
		names = append(names, n.Name)
	}
	return names
}

func (e *env) saw(n drive.Node, text string) {
	e.t.Helper()
	if err := e.d.SavePhotoText(e.ctx, n, text); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) foundInside(user, q string) (names []string) {
	e.t.Helper()
	hits, err := e.d.SearchContent(e.ctx, user, q, 10)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, h := range hits {
		names = append(names, h.Node.Name)
	}
	return names
}

func (e *env) textIn(n drive.Node) string {
	e.t.Helper()
	f, n, err := e.d.Open(e.ctx, n.OwnerID, n.ID)
	if err != nil {
		e.t.Fatal(err)
	}
	defer f.Close()
	got, err := e.d.Details(e.ctx, f, n)
	if err != nil {
		e.t.Fatal(err)
	}
	return got.Text
}

func TestThePhotoTextIsFoundBySearch(t *testing.T) {
	e := setup(t)
	old := e.shot("old.jpg", "2026:05:01 10:00:00", 1, 700)
	receipt := e.shot("receipt.jpg", "2026:06:01 10:00:00", 2, 700)
	e.upload(e.root, "notes.txt", "a list", "")
	e.upload(e.root, "waits.jpg", drive.PhotoTaken("2026:07:01 10:00:00"), "") // no preview yet
	e.readPhotos()
	if got := e.toRead(); !slices.Equal(got, []string{"receipt.jpg", "old.jpg"}) {
		t.Fatalf("to read, the newest first: %v", got)
	}
	e.saw(receipt, "ŞÖLEN MARKET\nÇilek reçeli 89,90 TL")
	e.saw(old, "")
	if got := e.toRead(); len(got) != 0 {
		t.Fatalf("read once is enough, also with nothing found: %v", got)
	}
	if done, total, err := e.d.PhotosRead(e.ctx); err != nil || done != 2 || total != 3 {
		t.Fatal(done, total, err)
	}
	// The documents' reading leaves it alone.
	if _, err := e.d.IndexPending(e.ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"çilek", "cilek receli", "MARKET", "şölen mar"} {
		if got := e.foundInside(e.user.ID, q); !slices.Equal(got, []string{"receipt.jpg"}) {
			t.Errorf("%q finds %v", q, got)
		}
	}
	if got := e.textIn(receipt); got != "ŞÖLEN MARKET\nÇilek reçeli 89,90 TL" {
		t.Errorf("its details say %q", got)
	}
	if got := e.textIn(old); got != "" {
		t.Errorf("nothing was read, its details say %q", got)
	}
	bob := addUser(t, e, "bob")
	if got := e.foundInside(bob.ID, "çilek"); len(got) != 0 {
		t.Errorf("someone else finds %v", got)
	}

	// Another picture under the same name: the old text is no longer its own, and it is read again.
	other := e.upload(e.root, "receipt.jpg", drive.PhotoTaken("2026:06:01 10:00:00")+"other", "replace")
	if got := e.foundInside(e.user.ID, "çilek"); len(got) != 0 {
		t.Errorf("the old text still finds %v", got)
	}
	if got := e.textIn(other); got != "" {
		t.Errorf("the old text is said to be in it: %q", got)
	}
	if _, err := e.d.IndexPending(e.ctx); err != nil { // the documents' reading comes by first
		t.Fatal(err)
	}
	e.readPhotos()
	if err := e.d.MarkPrepared(e.ctx, other, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.toRead(); !slices.Equal(got, []string{"receipt.jpg"}) {
		t.Errorf("to read again: %v", got)
	}
}

func TestThePhotoTextGoesWithThePhoto(t *testing.T) {
	e := setup(t)
	kept := func() (n int) {
		if err := e.db.QueryRow(`SELECT count(*) FROM content_fts`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	secret, gone := e.shot("secret.jpg", "2026:05:01 10:00:00", 1, 700), e.shot("gone.jpg", "2026:05:02 10:00:00", 2, 700)
	e.saw(secret, "the password is swordfish")
	e.saw(gone, "swordfish and chips")
	e.lock(secret.ID)
	if got := e.foundInside(e.user.ID, "swordfish"); !slices.Equal(got, []string{"gone.jpg"}) {
		t.Fatalf("with one locked: %v", got)
	}
	if n := kept(); n != 1 {
		t.Fatalf("the locked photo's text is still kept: %d", n)
	}
	// One that was being read while it was locked leaves nothing behind either.
	e.saw(secret, "the password is swordfish")
	if n := kept(); n != 1 {
		t.Fatalf("text of a photo locked meanwhile is kept: %d", n)
	}
	if got := e.toRead(); len(got) != 0 {
		t.Fatalf("a locked photo is to be read: %v", got)
	}
	// Out again, it is read again.
	back := e.unlock(secret.ID)
	e.readPhotos()
	if err := e.d.MarkPrepared(e.ctx, back, nil); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(e.toRead(), []string{"secret.jpg"}) {
		t.Fatalf("taken out: %v", e.toRead())
	}
	e.trash(gone)
	if got := e.foundInside(e.user.ID, "swordfish"); len(got) != 0 {
		t.Fatalf("in the trash: %v", got)
	}
	if err := e.purge(gone.ID); err != nil {
		t.Fatal(err)
	}
	if n := kept(); n != 0 {
		t.Fatalf("deleted for good, its text is still kept: %d", n)
	}
}

// What a picture can hold is anything: too much of it, and bytes that are no text.
func TestThePhotoTextIsBounded(t *testing.T) {
	e := setup(t)
	n := e.shot("wall.jpg", "2026:05:01 10:00:00", 1, 700)
	e.saw(n, "word\x00 \xff"+strings.Repeat("ş ", 1<<20)+"last")
	got := e.textIn(n)
	if len(got) > 32<<10 || !strings.HasPrefix(got, "word ") || strings.ContainsAny(got, "\x00\uFFFD") {
		t.Fatalf("%d bytes, %q…", len(got), got[:20])
	}
}

func TestReadingTextIsOffUntilTurnedOn(t *testing.T) {
	e := setup(t)
	is := func(want bool) {
		t.Helper()
		if on, err := e.d.PhotoTextOn(e.ctx); err != nil || on != want {
			t.Fatal(on, err)
		}
	}
	is(false)
	for _, on := range []bool{true, false} {
		if err := e.d.SetPhotoText(e.ctx, on); err != nil {
			t.Fatal(err)
		}
		is(on)
		select {
		case <-e.d.TextsWakes():
		default:
			t.Fatal("the reading does not hear of it")
		}
	}
}

// What is in the vault is never handed to the reader, whatever it calls itself.
func TestThePhotoTextLeavesTheVaultAlone(t *testing.T) {
	e := setup(t)
	open, hidden := e.shot("open.jpg", "2026:05:01 10:00:00", 1, 700), e.shot("hidden.jpg", "2026:05:02 10:00:00", 2, 700)
	if got := e.toRead(); len(got) != 2 {
		t.Fatalf("before: %v", got)
	}
	if _, err := e.db.Exec(`INSERT INTO vault_items (node_id, meta, created_at) VALUES (?, 'x', 1)`, hidden.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.toRead(); !slices.Equal(got, []string{open.Name}) {
		t.Fatalf("to read: %v", got)
	}
}
