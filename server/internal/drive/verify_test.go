package drive_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func contentOf(s string) drive.Content {
	sum := sha256.Sum256([]byte(s))
	return drive.Content{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(s))}
}

// What is recorded is not trusted: a phone deletes its own copy on this answer.
func TestHaveContentsReadsTheDisk(t *testing.T) {
	e := setup(t)
	e.write("photo.jpg", "the photo as it was")
	e.write("gone.jpg", "a photo that will go")
	e.write("other.jpg", "a photo that shrinks")
	e.write("twin-a.jpg", "same length, other A")
	e.write("twin-b.jpg", "same length, other B")
	e.scan()
	asks := func(contents ...string) []drive.Content {
		t.Helper()
		var wanted []drive.Content
		for _, c := range contents {
			wanted = append(wanted, contentOf(c))
		}
		found, err := e.d.HaveContents(e.ctx, e.user.ID, wanted, false)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	if got := asks("the photo as it was"); len(got) != 1 {
		t.Fatalf("a file that is there, whatever the database holds of it: %+v", got)
	}
	if got := asks("same length, other B"); len(got) != 1 || got[0].ID == "" {
		t.Fatalf("the one with the same length that really matches: %+v", got)
	}
	if n, ok := e.find("twin-b.jpg"); !ok || asks("same length, other B")[0].ID != n.ID {
		t.Fatal("it named the wrong one of two of the same length")
	}

	t.Run("changed on the disk, at the same length", func(t *testing.T) {
		e.write("photo.jpg", "the photo as it WAS")
		if got := asks("the photo as it was"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("gone from the disk", func(t *testing.T) {
		if err := os.Remove(e.disk("gone.jpg")); err != nil {
			t.Fatal(err)
		}
		if got := asks("a photo that will go"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("shorter on the disk than recorded", func(t *testing.T) {
		if err := os.Truncate(e.disk("other.jpg"), 5); err != nil {
			t.Fatal(err)
		}
		if got := asks("a photo that shrinks"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
}

// The desktop app lets go of its safety copy of a deleted file only on this answer: the server's trash
// copy, read from the disk now, and never a live file or one inside a trashed folder.
func TestHaveInTrashReadsTheTrashedFile(t *testing.T) {
	e := setup(t)
	e.write("gone.jpg", "a photo in the trash")
	e.write("live.jpg", "a photo still in use!")
	e.write("box/inner.jpg", "inside a trashed box")
	e.scan()
	trash := func(name string) {
		t.Helper()
		n, ok := e.find(name)
		if !ok {
			t.Fatal("missing", name)
		}
		if err := e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev); err != nil {
			t.Fatal(err)
		}
	}
	gone, _ := e.find("gone.jpg")
	trash("gone.jpg")
	trash("box")
	asks := func(c string) []drive.Content {
		t.Helper()
		found, err := e.d.HaveInTrash(e.ctx, e.user.ID, []drive.Content{contentOf(c)})
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if got := asks("a photo in the trash"); len(got) != 1 || got[0].ID != gone.ID {
		t.Fatalf("the trashed file, whole: %+v", got)
	}
	if got := asks("a photo still in use!"); len(got) != 0 {
		t.Fatalf("a live file is no proof of a trash copy: %+v", got)
	}
	if got := asks("inside a trashed box"); len(got) != 0 {
		t.Fatalf("a file inside a trashed folder cannot be read back: %+v", got)
	}
	if got, err := e.d.HaveContents(e.ctx, e.user.ID, []drive.Content{contentOf("a photo in the trash")}, false); err != nil || len(got) != 0 {
		t.Fatalf("the trash is still no live copy: %+v %v", got, err)
	}
}

// A phone's backup asks by what is in a photo, not where it is or what it is called: a library that came from another
// program is not sent once more (the owner, 2026-12-22).
func TestBackedUpWhereverItIs(t *testing.T) {
	e := setup(t)
	from := e.mkdir(e.mkdir(e.root, "From Immich"), "2024")
	n := e.upload(from, "another name.jpg", "a holiday photo", "")
	gone := e.upload(from, "gone.jpg", "one in the trash", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	bob := addUser(t, e, "bob")
	asks := func(user string, contents ...string) []drive.Content {
		t.Helper()
		var wanted []drive.Content
		for _, c := range contents {
			wanted = append(wanted, contentOf(c))
		}
		found, err := e.d.BackedUp(e.ctx, user, wanted)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if got := asks(e.user.ID, "a holiday photo", "a holiday phot0", "one in the trash"); len(got) != 1 || got[0].ID != n.ID {
		t.Fatalf("only the one that is here: %+v", got)
	}
	if got := asks(bob.ID, "a holiday photo"); len(got) != 0 {
		t.Fatalf("another person's photo is not one's own backup: %+v", got)
	}

	sizes, err := e.d.HaveSizes(e.ctx, e.user.ID, []int64{n.Size, n.Size + 1000, gone.Size})
	if err != nil || len(sizes) != 1 || sizes[0] != n.Size {
		t.Fatalf("sizes: %v %v", sizes, err)
	}
	if sizes, err := e.d.HaveSizes(e.ctx, bob.ID, []int64{n.Size}); err != nil || len(sizes) != 0 {
		t.Fatalf("another person's sizes are not told: %v %v", sizes, err)
	}
}

// A phone asks which of the files its photos are paired with are gone, to pair them again or say they are not backed up.
func TestGone(t *testing.T) {
	e := setup(t)
	dir := e.mkdir(e.root, "2024")
	box := e.mkdir(dir, "box")
	here := e.upload(dir, "here.jpg", "here", "")
	trashed := e.upload(dir, "trashed.jpg", "trashed", "")
	inside := e.upload(box, "inside.jpg", "inside", "")
	other := e.upload(box, "other.jpg", "other", "")
	if err := e.d.Trash(e.ctx, e.user.ID, trashed.ID, trashed.Rev); err != nil {
		t.Fatal(err)
	}
	asks := func(ids ...string) []string {
		t.Helper()
		got, err := e.d.Gone(e.ctx, e.user.ID, ids)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := asks(here.ID, trashed.ID, inside.ID, "never", here.ID); !slices.Equal(got, []string{trashed.ID, "never"}) {
		t.Fatalf("%v", got)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, box.ID, box.Rev); err != nil {
		t.Fatal(err)
	}
	if got := asks(inside.ID, here.ID, other.ID); !slices.Equal(got, []string{inside.ID, other.ID}) {
		t.Fatalf("what is in a folder in the trash is gone too: %v", got)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, box.ID); err != nil {
		t.Fatal(err)
	}
	if got := asks(inside.ID); len(got) != 0 {
		t.Fatalf("brought back: %v", got)
	}
	if got := asks(); got == nil || len(got) != 0 {
		t.Fatalf("nothing asked: %v", got)
	}
}

// The phone knows of what it sent into the vault only the id: the server says whether that is still there, and nothing else of it.
func TestGoneOfTheVault(t *testing.T) {
	e := setup(t)
	e.vault()
	vault := e.mkdir(e.root, drive.VaultFolder)
	kept, deleted := e.upload(vault, "0a.kbv", "KBV1 one", ""), e.upload(vault, "0b.kbv", "KBV1 two", "")
	for _, id := range []string{kept.ID, deleted.ID} {
		if err := e.d.SetVaultItem(e.ctx, e.user.ID, id, "sealed", 0); err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range [][]string{{}, {deleted.ID}} {
		got, err := e.d.Gone(e.ctx, e.user.ID, []string{kept.ID, deleted.ID})
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%v %v, want %v", got, err, want)
		}
		if len(want) == 0 {
			if err := e.d.Trash(e.ctx, e.user.ID, deleted.ID, deleted.Rev); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// Whether a file of someone else's is there is theirs to know: to anyone who cannot get at it, it is gone.
func TestGoneSaysNothingOfWhatIsNotTheirs(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	shared := e.mkdir(e.root, "Ours")
	within := e.mkdir(shared, "2024")
	mine := e.upload(e.root, "mine.jpg", "mine", "")
	ours := e.upload(shared, "ours.jpg", "ours", "")
	deep := e.upload(within, "deep.jpg", "deep", "")
	asks := func(ids ...string) []string {
		t.Helper()
		got, err := e.d.Gone(e.ctx, bob.ID, ids)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	all := []string{mine.ID, ours.ID, deep.ID}
	if got := asks(all...); !slices.Equal(got, all) {
		t.Fatalf("before anything is shared: %v", got)
	}
	if err := e.d.AddMember(e.ctx, e.user.ID, shared.ID, bob.ID, drive.AllRights); err != nil {
		t.Fatal(err)
	}
	if got := asks(all...); !slices.Equal(got, []string{mine.ID}) {
		t.Fatalf("what is in the shared folder is there: %v", got)
	}
	if err := e.d.Trash(e.ctx, e.user.ID, deep.ID, deep.Rev); err != nil {
		t.Fatal(err)
	}
	if got := asks(all...); !slices.Equal(got, []string{mine.ID, deep.ID}) {
		t.Fatalf("one of them deleted: %v", got)
	}
}

// Chat pictures often share a length: one past the sixteenth was not found, and sent again at every run.
func TestBackedUpAmongManyOfOneLength(t *testing.T) {
	e := setup(t)
	var last drive.Node
	for i := range 40 {
		last = e.upload(e.root, fmt.Sprintf("%02d.jpg", i), fmt.Sprintf("picture %02d", i), "")
	}
	want := []drive.Content{contentOf("picture 39"), contentOf("picture xx"), contentOf("picture 20")}
	for range 2 { // read the first time, from the sums the second
		got, err := e.d.BackedUp(e.ctx, e.user.ID, want)
		if err != nil || len(got) != 2 || got[0].ID != last.ID {
			t.Fatalf("%v %v", got, err)
		}
	}
}

// Another program wrote over the file and no scan has seen it yet: the sum of before says nothing about it.
func TestBackedUpNotByAnOldSum(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", "what the phone has", "")
	asks := func(content string) int {
		t.Helper()
		got, err := e.d.BackedUp(e.ctx, e.user.ID, []drive.Content{contentOf(content)})
		if err != nil {
			t.Fatal(err)
		}
		return len(got)
	}
	if asks("what the phone has") != 1 {
		t.Fatal("it is there")
	}
	f, _, err := e.d.Open(e.ctx, e.user.ID, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := f.Name()
	f.Close()
	if err := os.WriteFile(path, []byte("something else now"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Second)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	if asks("what the phone has") != 0 {
		t.Fatal("those bytes are nowhere on the server any more")
	}
	// Only its time is another: it is read again, and found.
	if err := os.WriteFile(path, []byte("what the phone has"), 0o600); err != nil {
		t.Fatal(err)
	}
	if asks("what the phone has") != 1 {
		t.Fatal("the same bytes with another date")
	}
}

// More of one length than are read for one question: one whose sum is known answers all the same.
func TestBackedUpBeyondWhatIsRead(t *testing.T) {
	e := setup(t)
	defer drive.SetMaxSameSizeSent(4)()
	for i := range 12 {
		e.upload(e.root, fmt.Sprintf("%02d.jpg", i), fmt.Sprintf("picture %02d", i), "")
		if _, err := e.d.BackedUp(e.ctx, e.user.ID, []drive.Content{contentOf(fmt.Sprintf("picture %02d", i))}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := e.d.BackedUp(e.ctx, e.user.ID, []drive.Content{contentOf("picture 11"), contentOf("picture 02")})
	if err != nil || len(got) != 2 {
		t.Fatalf("%v %v", got, err)
	}
}

// A server put back from a backup has no word of what came after it. What somebody deleted has one, however it was deleted.
func TestNeverIsOnlyWhatTheJournalHasNoWordOf(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	here, trashed, deleted := e.upload(e.root, "here.jpg", "here", ""), e.upload(e.root, "trashed.jpg", "trashed", ""), e.upload(e.root, "deleted.jpg", "deleted", "")
	for _, n := range []drive.Node{trashed, deleted} {
		if err := e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.d.Purge(e.ctx, e.user.ID, deleted.ID); err != nil {
		t.Fatal(err)
	}
	asks := func(user string, ids ...string) []string {
		t.Helper()
		got, err := e.d.Never(e.ctx, user, ids)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := asks(e.user.ID, here.ID, "lost", trashed.ID, deleted.ID, "lost", "it's"); !slices.Equal(got, []string{"lost", "it's"}) {
		t.Fatalf("%v", got)
	}
	if got := asks(e.user.ID); got == nil || len(got) != 0 {
		t.Fatalf("nothing asked: %v", got)
	}
	// The journal is a person's own.
	if got := asks(bob.ID, here.ID, deleted.ID, "lost"); !slices.Equal(got, []string{here.ID, deleted.ID, "lost"}) {
		t.Fatalf("%v", got)
	}
}
