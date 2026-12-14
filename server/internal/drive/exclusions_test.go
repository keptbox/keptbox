package drive_test

import (
	"errors"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// A folder left out of a kind's list: gone from that list only, with all below it; the files stay.
func TestTypeExclusions(t *testing.T) {
	e := setup(t)
	music, rec := e.mkdir(e.root, "Music"), e.mkdir(e.root, "Recordings")
	e.upload(music, "song.mp3", "ID3 song", "")
	e.upload(rec, "call.m4a", "a call", "")
	e.upload(e.mkdir(rec, "Older"), "memo.mp3", "ID3 memo", "")
	names := func(category string) map[string]bool {
		t.Helper()
		list, err := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Category: category, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, n := range list {
			out[n.Name] = true
		}
		return out
	}
	if got := names(drive.CategoryAudio); len(got) != 3 {
		t.Fatalf("before: %v", got)
	}
	got, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryAudio, []string{rec.ID})
	if err != nil || len(got) != 1 || got[0].ID != rec.ID {
		t.Fatalf("set: %+v %v", got, err)
	}
	if got := names(drive.CategoryAudio); len(got) != 1 || !got["song.mp3"] {
		t.Fatalf("Audio without the recordings: %v", got)
	}
	if got := names(""); !got["call.m4a"] || !got["memo.mp3"] {
		t.Fatalf("the files are still there for the rest: %v", got)
	}

	// Refused, and nothing changes then.
	bob := addUser(t, e, "bob")
	root, _ := e.d.Root(e.ctx, bob.ID)
	theirs, _ := e.d.Mkdir(e.ctx, bob.ID, root.ID, "Theirs", false)
	file := e.upload(e.root, "a.txt", "x", "")
	vault := e.mkdir(e.root, drive.VaultFolder)
	for name, c := range map[string]struct {
		category string
		ids      []string
		want     error
	}{
		"another's folder": {drive.CategoryAudio, []string{music.ID, theirs.ID}, drive.ErrNotFound},
		"a file":           {drive.CategoryAudio, []string{file.ID}, drive.ErrNotDir},
		"the vault":        {drive.CategoryAudio, []string{vault.ID}, drive.ErrNotFound},
		"no such kind":     {"secrets", []string{music.ID}, drive.ErrUnknownCategory},
	} {
		if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, c.category, c.ids); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryAudio); len(list) != 1 || list[0].ID != rec.ID {
		t.Fatalf("changed after a refusal: %+v", list)
	}
	if list, _ := e.d.TypeExclusions(e.ctx, bob.ID, drive.CategoryAudio); len(list) != 0 {
		t.Fatalf("bob sees another's: %+v", list)
	}
	// A folder in the trash is not listed, and its files are in no list anyway.
	fresh, _ := e.d.Get(e.ctx, e.user.ID, rec.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, rec.ID, fresh.Rev); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryAudio); len(list) != 0 {
		t.Fatalf("a trashed folder listed: %+v", list)
	}
	// Emptied, all are back.
	if _, err := e.d.Restore(e.ctx, e.user.ID, rec.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryAudio, nil); err != nil {
		t.Fatal(err)
	}
	if got := names(drive.CategoryAudio); len(got) != 3 {
		t.Fatalf("after emptying: %v", got)
	}
}

// A member leaves a folder inside a folder shared with them out of their own Photos (2026-11-24): gone from
// theirs, still in the owner's; and the owner's choice is not the member's either.
func TestExclusionsInASharedFolderAreEachOnesOwn(t *testing.T) {
	e := setup(t)
	bob := addUser(t, e, "bob")
	team := e.mkdir(e.root, "Team")
	chats, trips := e.mkdir(team, "Chats"), e.mkdir(team, "Trips")
	e.upload(chats, "chat.jpg", "\xff\xd8\xff chat", "")
	e.upload(trips, "trip.jpg", "\xff\xd8\xff trip", "")
	e.upload(chats, "old.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(chats, "voice.mp3", "ID3 voice", "")
	e.readPhotos()
	if err := e.d.AddMember(e.ctx, e.user.ID, team.ID, bob.ID, drive.Rights{}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SetInPhotos(e.ctx, bob.ID, team.ID, true); err != nil {
		t.Fatal(err)
	}
	photos := func(userID string) map[string]bool {
		t.Helper()
		list, err := e.d.Browse(e.ctx, userID, drive.BrowseQuery{Category: drive.CategoryImages, Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, n := range list {
			out[n.Name] = true
		}
		return out
	}
	if got := photos(bob.ID); !got["chat.jpg"] || !got["trip.jpg"] {
		t.Fatalf("bob before: %v", got)
	}
	got, err := e.d.SetTypeExclusions(e.ctx, bob.ID, drive.CategoryMedia, []string{chats.ID})
	if err != nil || len(got) != 1 || got[0].ID != chats.ID {
		t.Fatalf("bob leaves Chats out: %+v %v", got, err)
	}
	if got := photos(bob.ID); got["chat.jpg"] || !got["trip.jpg"] {
		t.Fatalf("bob after: %v", got)
	}
	if got := photos(e.user.ID); !got["chat.jpg"] || !got["trip.jpg"] {
		t.Fatalf("the owner's Photos changed by bob's choice: %v", got)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, bob.ID, drive.CategoryAudio, []string{chats.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.memories(11, 7, 2026); len(got) != 1 {
		t.Fatalf("the owner's On this day changed by bob's choice: %v", got)
	}
	if list, _ := e.d.Browse(e.ctx, e.user.ID, drive.BrowseQuery{Category: drive.CategoryAudio, Limit: 10}); len(list) != 1 {
		t.Fatalf("the owner's Audio changed by bob's choice: %v", list)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{trips.ID}); err != nil {
		t.Fatal(err)
	}
	if got := photos(bob.ID); !got["trip.jpg"] {
		t.Fatalf("the owner's choice hid it from bob: %v", got)
	}
	// Someone not in it cannot, and once bob is out it is no longer listed for him.
	carol := addUser(t, e, "carol")
	if _, err := e.d.SetTypeExclusions(e.ctx, carol.ID, drive.CategoryMedia, []string{chats.ID}); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("a stranger: %v", err)
	}
	if err := e.d.RemoveMember(e.ctx, team.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.d.TypeExclusions(e.ctx, bob.ID, drive.CategoryMedia); len(list) != 0 {
		t.Fatalf("listed after leaving: %+v", list)
	}
}

// Each folder left out says which disk it is on, for a member of the disk as for its owner.
func TestExcludedFoldersSayTheirDisk(t *testing.T) {
	e, disk := setupRoots(t)
	bob := addUser(t, e, "bob")
	e.attach(drive.DiskSpec{Name: "Big", Path: disk, Layout: drive.LayoutShared, People: []drive.DiskPerson{{UserID: e.user.ID, Write: true}, {UserID: bob.ID}}})
	top := e.child(e.root.ID, "Big")
	films := e.child(top.ID, "Films")
	home := e.mkdir(e.root, "Home")
	within, err := e.d.WithinDisk(e.ctx, e.user.ID, []string{films.ID, home.ID, top.ID})
	if err != nil || within[films.ID] != top.ID || within[top.ID] != top.ID || within[home.ID] != "" {
		t.Fatalf("%v %v", within, err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, bob.ID, drive.CategoryMedia, []string{films.ID}); err != nil {
		t.Fatalf("bob leaves a folder of the disk out: %v", err)
	}
	list, _ := e.d.TypeExclusions(e.ctx, bob.ID, drive.CategoryMedia)
	if len(list) != 1 || list[0].ID != films.ID {
		t.Fatalf("%+v", list)
	}
	if within, _ := e.d.WithinDisk(e.ctx, bob.ID, []string{films.ID}); within[films.ID] != top.ID {
		t.Fatalf("bob's: %v", within)
	}
	mine, _ := e.d.TypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia)
	for _, n := range mine {
		if n.ID == films.ID { // the disk itself is there: its photos are off at first (ADR 0044)
			t.Fatal("bob's choice is in alice's list")
		}
	}
}
