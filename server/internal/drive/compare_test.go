package drive_test

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A phone deletes its own photo on this answer: "same" and "edited" are said only of what is here now.
func TestCompare(t *testing.T) {
	e := setup(t)
	e.vault()
	bob := addUser(t, e, "bob")
	ask := func(user, id, content string, known bool) string {
		t.Helper()
		c := contentOf(content)
		c.ID = id
		got, err := e.d.Compare(e.ctx, user, []drive.Content{c}, known)
		if err != nil || len(got) != 1 {
			t.Fatalf("%v %v", got, err)
		}
		return got[0]
	}
	want := func(what, got, want string) {
		t.Helper()
		if got != want {
			t.Fatalf("%s: %q, not %q", what, got, want)
		}
	}
	for _, known := range []bool{false, true} {
		n := e.upload(e.root, "a"+map[bool]string{true: "k"}[known]+".jpg", "a photo of the sea", "")
		want("there", ask(e.user.ID, n.ID, "a photo of the sea", known), "same")
		want("other bytes, the same length", ask(e.user.ID, n.ID, "a photo of the SEA", known), "other")
		want("other bytes", ask(e.user.ID, n.ID, "something else", known), "other")
		want("someone else asks", ask(bob.ID, n.ID, "a photo of the sea", known), "gone")
		want("no such file", ask(e.user.ID, "nothing", "a photo of the sea", known), "gone")
	}

	t.Run("the vault answers no questions of this kind", func(t *testing.T) {
		vault := e.mkdir(e.root, drive.VaultFolder)
		n := e.upload(vault, "0a1b.kbv", "KBV1 sealed", "")
		if err := e.d.SetVaultItem(e.ctx, e.user.ID, n.ID, "meta", 0); err != nil {
			t.Fatal(err)
		}
		want("sealed", ask(e.user.ID, n.ID, "KBV1 sealed", false), "gone")
	})

	t.Run("more of one length than are read for a question by content", func(t *testing.T) {
		var last drive.Node
		for i := range 20 {
			last = e.upload(e.root, "many"+strings.Repeat("i", i)+".jpg", "same length "+string(rune('a'+i)), "")
		}
		want("the last", ask(e.user.ID, last.ID, "same length t", false), "same")
	})

	t.Run("edited here, the original kept as an earlier version", func(t *testing.T) {
		n := e.upload(e.root, "turn.jpg", "as the phone took it", "")
		n = e.upload(e.root, "turn.jpg", "turned and longer than it was", "replace")
		want("the phone's", ask(e.user.ID, n.ID, "as the phone took it", true), "edited")
		want("what is there now", ask(e.user.ID, n.ID, "turned and longer than it was", true), "same")
		want("neither", ask(e.user.ID, n.ID, "as the phone TOOK it", true), "other")
		if _, err := e.d.TrimVersions(e.ctx, e.user.ID, n.ID, 0); err != nil {
			t.Fatal(err)
		}
		want("once that version is gone", ask(e.user.ID, n.ID, "as the phone took it", true), "other")
	})

	t.Run("changed or lost behind the server's back", func(t *testing.T) {
		n := e.upload(e.root, "rot.jpg", "a photo that will rot", "")
		want("before", ask(e.user.ID, n.ID, "a photo that will rot", true), "same") // its sum is written down now
		was, err := os.Stat(e.disk("rot.jpg"))
		if err != nil {
			t.Fatal(err)
		}
		e.write("rot.jpg", "a photo that will ROT")
		if err := os.Chtimes(e.disk("rot.jpg"), was.ModTime(), was.ModTime()); err != nil {
			t.Fatal(err)
		}
		want("rotted without a trace, read", ask(e.user.ID, n.ID, "a photo that will rot", false), "other")

		n = e.upload(e.root, "rot2.jpg", "a photo to be changed", "")
		want("before", ask(e.user.ID, n.ID, "a photo to be changed", true), "same")
		e.write("rot2.jpg", "a photo to be CHANGED")
		later := time.Now().Add(time.Minute)
		if err := os.Chtimes(e.disk("rot2.jpg"), later, later); err != nil {
			t.Fatal(err)
		}
		want("changed by another program, by what was known", ask(e.user.ID, n.ID, "a photo to be changed", true), "other")
		if err := os.Remove(e.disk("rot2.jpg")); err != nil {
			t.Fatal(err)
		}
		for _, known := range []bool{false, true} {
			want("lost", ask(e.user.ID, n.ID, "a photo to be changed", known), "gone")
		}
	})

	t.Run("in the trash, itself or with its folder", func(t *testing.T) {
		n := e.upload(e.root, "trash.jpg", "thrown away", "")
		dir := e.mkdir(e.root, "Trip")
		in := e.upload(dir, "in.jpg", "thrown away with it", "")
		if err := e.d.Trash(e.ctx, e.user.ID, n.ID, n.Rev); err != nil {
			t.Fatal(err)
		}
		folder, err := e.d.Get(e.ctx, e.user.ID, dir.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := e.d.Trash(e.ctx, e.user.ID, dir.ID, folder.Rev); err != nil {
			t.Fatal(err)
		}
		want("itself", ask(e.user.ID, n.ID, "thrown away", true), "gone")
		want("with its folder", ask(e.user.ID, in.ID, "thrown away with it", true), "gone")
		want("a folder", ask(e.user.ID, e.root.ID, "x", true), "gone")
	})

	t.Run("in a folder somebody shares, for as long as they do", func(t *testing.T) {
		dir := e.mkdir(e.root, "Family")
		n := e.upload(dir, "us.jpg", "all of us together", "")
		want("before", ask(bob.ID, n.ID, "all of us together", true), "gone")
		if err := e.d.AddMember(e.ctx, e.user.ID, dir.ID, bob.ID, drive.Rights{}); err != nil {
			t.Fatal(err)
		}
		want("a member", ask(bob.ID, n.ID, "all of us together", true), "same")
		if err := e.d.RemoveMember(e.ctx, dir.ID, bob.ID); err != nil {
			t.Fatal(err)
		}
		want("after", ask(bob.ID, n.ID, "all of us together", true), "gone")
	})

	t.Run("in the locked folder", func(t *testing.T) {
		n := e.upload(e.root, "secret.jpg", "for my eyes only", "")
		e.lock(n.ID)
		want("not where the photo is looked for", ask(e.user.ID, n.ID, "for my eyes only", true), "gone")
	})
}
