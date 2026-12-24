package drive_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// shownIn is the names a kind's list shows the user, in order, each as often as it is listed.
func (e *env) shownIn(userID, category string) []string {
	e.t.Helper()
	list, err := e.d.Browse(e.ctx, userID, drive.BrowseQuery{Category: category, Limit: 500})
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, n := range list {
		out = append(out, n.Name)
	}
	slices.Sort(out)
	return out
}

// Photos kept to some folders (2026-12-05, the owner: leaving out folder after folder was tiring): only
// what is in them shows, less what is left out inside them, on Photos, the map and On this day; each file
// once however the folders nest; the other kinds' lists as they were; none chosen, everything again.
func TestPhotosKeptToSomeFolders(t *testing.T) {
	e := setup(t)
	camera, chats, docs := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "WhatsApp"), e.mkdir(e.root, "Docs")
	trip, shots := e.mkdir(camera, "Trip"), e.mkdir(camera, "Screenshots")
	e.upload(camera, "cam.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(trip, "trip.jpg", drive.PhotoTaken("2023:11:07 10:00:00"), "")
	e.upload(shots, "shot.jpg", drive.PhotoTaken("2022:11:07 10:00:00"), "")
	e.upload(chats, "chat.jpg", drive.PhotoTaken("2021:11:07 10:00:00"), "")
	e.upload(e.root, "loose.jpg", drive.PhotoTaken("2020:11:07 10:00:00"), "")
	e.upload(docs, "notes.pdf", "%PDF-1.4 notes", "")
	e.upload(chats, "voice.mp3", "ID3 voice", "")
	e.readPhotos()
	all := []string{"cam.jpg", "chat.jpg", "loose.jpg", "shot.jpg", "trip.jpg"}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, all) {
		t.Fatalf("before: %v", got)
	}

	got, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{camera.ID, trip.ID}) // Trip twice: inside Camera too
	if err != nil || len(got) != 2 {
		t.Fatalf("kept to Camera: %+v %v", got, err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{shots.ID}); err != nil {
		t.Fatal(err)
	}
	want := []string{"cam.jpg", "trip.jpg"}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, want) {
		t.Fatalf("Photos kept to Camera, less its screenshots: %v", got)
	}
	if got := e.memories(11, 7, 2026); len(got) != 2 || !slices.Contains(got, "cam.jpg") || !slices.Contains(got, "trip.jpg") {
		t.Fatalf("On this day: %v", got)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryDocuments); !slices.Equal(got, []string{"notes.pdf"}) {
		t.Fatalf("Documents follow their own list: %v", got)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryAudio); !slices.Equal(got, []string{"voice.mp3"}) {
		t.Fatalf("Audio follows its own list: %v", got)
	}
	if got := e.shownIn(e.user.ID, ""); len(got) != 7 {
		t.Fatalf("every file is still there: %v", got)
	}
	if list, _ := e.d.TypeInclusions(e.ctx, e.user.ID, drive.CategoryImages); len(list) != 2 {
		t.Fatalf("read as images: %+v", list)
	}

	// Documents kept to Docs: only that list.
	if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryDocuments, []string{chats.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryDocuments); len(got) != 0 {
		t.Fatalf("Documents kept to a folder with none: %v", got)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, want) {
		t.Fatalf("Photos changed by Documents' list: %v", got)
	}

	// A folder kept to that goes to the trash shows nothing, and is not listed; nothing else comes back.
	fresh, _ := e.d.Get(e.ctx, e.user.ID, camera.ID)
	if err := e.d.Trash(e.ctx, e.user.ID, camera.ID, fresh.Rev); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); len(got) != 0 {
		t.Fatalf("kept to folders in the trash: %v", got)
	}
	if list, _ := e.d.TypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia); len(list) != 0 {
		t.Fatalf("a trashed folder listed: %+v", list)
	}
	if _, err := e.d.Restore(e.ctx, e.user.ID, camera.ID); err != nil {
		t.Fatal(err)
	}
	// None: everything but what is left out.
	if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, nil); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, []string{"cam.jpg", "chat.jpg", "loose.jpg", "trip.jpg"}) {
		t.Fatalf("none chosen: %v", got)
	}
}

// Keeping Photos to folders never shows more than the whole tree would (2026-12-05): not another's folder,
// not one in a folder no longer shared, not the vault; what cannot be chosen is refused and changes
// nothing; one member's choice is not the owner's.
func TestKeepingToFoldersShowsNothingMore(t *testing.T) {
	e := setup(t)
	bob, carol := addUser(t, e, "bob"), addUser(t, e, "carol")
	team := e.mkdir(e.root, "Team")
	chats, trips := e.mkdir(team, "Chats"), e.mkdir(team, "Trips")
	e.upload(chats, "chat.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(trips, "trip.jpg", drive.PhotoTaken("2024:11:07 11:00:00"), "")
	e.readPhotos()
	bobRoot, _ := e.d.Root(e.ctx, bob.ID)
	bobs, _ := e.d.Mkdir(e.ctx, bob.ID, bobRoot.ID, "Bob's", false)
	e.uploadAs(bob, bobs, "bob.jpg", drive.PhotoTaken("2024:11:07 12:00:00"))
	e.readPhotos()

	// Refused, and nothing changes.
	file := e.upload(e.root, "a.txt", "x", "")
	vault := e.mkdir(e.root, drive.VaultFolder)
	if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{team.ID}); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		user, category string
		ids            []string
		want           error
	}{
		"another's folder":            {e.user.ID, drive.CategoryMedia, []string{team.ID, bobs.ID}, drive.ErrNotFound},
		"a folder not shared with me": {carol.ID, drive.CategoryMedia, []string{chats.ID}, drive.ErrNotFound},
		"a file":                      {e.user.ID, drive.CategoryMedia, []string{file.ID}, drive.ErrNotDir},
		"the vault":                   {e.user.ID, drive.CategoryMedia, []string{vault.ID}, drive.ErrNotFound},
		"no such kind":                {e.user.ID, "secrets", []string{team.ID}, drive.ErrUnknownCategory},
		"no such folder":              {e.user.ID, drive.CategoryMedia, []string{"nope"}, drive.ErrNotFound},
	} {
		if _, err := e.d.SetTypeInclusions(e.ctx, c.user, c.category, c.ids); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if list, _ := e.d.TypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia); len(list) != 1 || list[0].ID != team.ID {
		t.Fatalf("changed after a refusal: %+v", list)
	}
	if got := e.shownIn(carol.ID, drive.CategoryImages); len(got) != 0 {
		t.Fatalf("carol sees: %v", got)
	}

	// Bob, a member, keeps his Photos to Chats: his own folders go, Trips (shared, switched on) stays as its
	// switch says; the owner's Photos are the owner's.
	if err := e.d.AddMember(e.ctx, e.user.ID, team.ID, bob.ID, drive.Rights{}); err != nil {
		t.Fatal(err)
	}
	if err := e.d.SetInPhotos(e.ctx, bob.ID, team.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeInclusions(e.ctx, bob.ID, drive.CategoryMedia, []string{chats.ID}); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(bob.ID, drive.CategoryImages); !slices.Equal(got, []string{"chat.jpg", "trip.jpg"}) {
		t.Fatalf("bob, kept to Chats: %v", got)
	}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, []string{"chat.jpg", "trip.jpg"}) {
		t.Fatalf("the owner's Photos changed by bob's choice: %v", got)
	}
	// Switched off, the shared folder is gone, Chats with it: keeping to it is no way back in.
	if err := e.d.SetInPhotos(e.ctx, bob.ID, team.ID, false); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(bob.ID, drive.CategoryImages); len(got) != 0 {
		t.Fatalf("bob, the shared folder switched off: %v", got)
	}
	// Out of the team: nothing of it, though his list still names Chats.
	e.d.SetInPhotos(e.ctx, bob.ID, team.ID, true)
	if err := e.d.RemoveMember(e.ctx, team.ID, bob.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.shownIn(bob.ID, drive.CategoryImages); len(got) != 0 {
		t.Fatalf("bob, out of the team: %v", got)
	}
	if list, _ := e.d.TypeInclusions(e.ctx, bob.ID, drive.CategoryMedia); len(list) != 0 {
		t.Fatalf("listed after leaving: %+v", list)
	}
	// Bob lists the owner's folder in his choice by hand (as an old row could): still nothing of the owner's.
	e.rawInclude(bob.ID, trips.ID)
	if got := e.shownIn(bob.ID, drive.CategoryImages); len(got) != 0 {
		t.Fatalf("bob, with the owner's folder in his list: %v", got)
	}
	if got := e.memoriesOf(bob.ID, 11, 7, 2026); len(got) != 0 {
		t.Fatalf("bob's On this day: %v", got)
	}
}

// Albums and people follow what Photos is kept to (K1726): one's own photos outside the folders kept to are
// not in an album as one sees it, nor among a person's; a member's view of the album is theirs.
func TestAlbumsAndPeopleFollowFoldersKeptTo(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(41, 42))
	camera, other := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "Other")
	var in, out []drive.Node
	for i := range 3 {
		in = append(in, e.upload(camera, fmt.Sprintf("in%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
		out = append(out, e.upload(other, fmt.Sprintf("out%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:12:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	for _, n := range in {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(41, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range out {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(41, 0.1, r), faceOf(77, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{in[0].ID, out[0].ID})
	if err != nil {
		t.Fatal(err)
	}
	bob := addUser(t, e, "bob")
	if err := e.d.ShareAlbum(e.ctx, e.user.ID, album.ID, bob.ID, false); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{camera.ID}); err != nil {
		t.Fatal(err)
	}
	mine, err := e.d.AlbumItems(e.ctx, e.user.ID, album.ID)
	if err != nil || len(mine) != 1 || mine[0].ID != in[0].ID {
		t.Fatalf("the album, as its owner sees it: %v %v", mine, err)
	}
	if theirs, err := e.d.AlbumItems(e.ctx, bob.ID, album.ID); err != nil || len(theirs) != 2 {
		t.Fatalf("as a member sees it: %v %v", theirs, err)
	}
	people, _ := e.d.People(e.ctx, e.user.ID, false)
	if len(people) != 1 || people[0].Photos != 3 {
		t.Fatalf("people: %+v (the one only outside goes, the other counts the photos kept to)", people)
	}
	photos, _ := e.d.PersonPhotos(e.ctx, e.user.ID, people[0].ID)
	if len(photos) != 3 {
		t.Fatalf("photos: %d", len(photos))
	}
	for _, n := range photos {
		if *n.ParentID != camera.ID {
			t.Fatalf("a photo from outside: %s", n.Name)
		}
	}
	// None chosen: all back.
	e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, nil)
	if mine, _ := e.d.AlbumItems(e.ctx, e.user.ID, album.ID); len(mine) != 2 {
		t.Fatalf("the album with none chosen: %v", mine)
	}
	if people, _ := e.d.People(e.ctx, e.user.ID, false); len(people) != 2 {
		t.Fatalf("people with none chosen: %+v", people)
	}
}

// uploadAs puts a file in another user's folder, as they would.
func (e *env) uploadAs(u auth.User, parent drive.Node, name, content string) drive.Node {
	e.t.Helper()
	up, err := e.d.CreateUpload(e.ctx, u.ID, parent.ID, name, int64(len(content)), "")
	if err != nil {
		e.t.Fatal(err)
	}
	_, n, err := e.d.WriteUpload(e.ctx, u.ID, up.ID, 0, strings.NewReader(content))
	if err != nil || n == nil {
		e.t.Fatalf("upload: %v", err)
	}
	return *n
}

// rawInclude writes a row of the list by hand, past the checks SetTypeInclusions makes.
func (e *env) rawInclude(userID, folderID string) {
	e.t.Helper()
	for _, kind := range []string{drive.CategoryImages, drive.CategoryVideos} {
		if _, err := e.db.Exec(`INSERT INTO type_inclusions (user_id, category, folder_id) VALUES (?, ?, ?)`, userID, kind, folderID); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) memoriesOf(userID string, month, day, year int) []string {
	e.t.Helper()
	found, err := e.d.OnThisDay(e.ctx, userID, month, day, year, 50)
	if err != nil {
		e.t.Fatal(err)
	}
	out := []string{}
	for _, m := range found {
		out = append(out, m.Node.Name)
	}
	return out
}

// The owner's log said can_add=false while the member could still add (2026-12-12): asked again, the
// right changes both ways and stays as last asked.
func TestAnAlbumMembersRightChangesBothWays(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", "pic", "")
	album, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{n.ID})
	if err != nil {
		t.Fatal(err)
	}
	bob := addUser(t, e, "bob")
	right := func() bool {
		t.Helper()
		ms, err := e.d.AlbumMembers(e.ctx, e.user.ID, album.ID)
		if err != nil || len(ms) != 1 {
			t.Fatalf("%v %v", ms, err)
		}
		return ms[0].CanAdd
	}
	for _, want := range []bool{true, false, true, false} {
		if err := e.d.ShareAlbum(e.ctx, e.user.ID, album.ID, bob.ID, want); err != nil {
			t.Fatal(err)
		}
		if right() != want {
			t.Fatalf("asked %v, kept %v", want, !want)
		}
	}
}

// What I shared, on one page (the owner, 2026-12-12): my albums others see, each with its people and
// what each may do; not one shared with nobody, nor someone else's shared with me.
func TestAlbumsSharedByMeSayWithWhomAndHow(t *testing.T) {
	e := setup(t)
	n := e.upload(e.root, "a.jpg", "pic", "")
	trip, _ := e.d.CreateAlbum(e.ctx, e.user.ID, "Trip", []string{n.ID})
	if _, err := e.d.CreateAlbum(e.ctx, e.user.ID, "Alone", []string{n.ID}); err != nil {
		t.Fatal(err)
	}
	bob, ann := addUser(t, e, "bob"), addUser(t, e, "ann")
	e.d.ShareAlbum(e.ctx, e.user.ID, trip.ID, bob.ID, true)
	e.d.ShareAlbum(e.ctx, e.user.ID, trip.ID, ann.ID, false)
	theirs, _ := e.d.CreateAlbum(e.ctx, bob.ID, "Bob's", nil)
	e.d.ShareAlbum(e.ctx, bob.ID, theirs.ID, e.user.ID, true)
	got, err := e.d.AlbumsSharedByMe(e.ctx, e.user.ID)
	if err != nil || len(got) != 1 || got[0].Album.Name != "Trip" || got[0].Album.CoverID == nil {
		t.Fatalf("%+v %v", got, err)
	}
	rights := map[string]bool{}
	for _, m := range got[0].Members {
		rights[m.Username] = m.CanAdd
	}
	if len(rights) != 2 || !rights["bob"] || rights["ann"] {
		t.Fatalf("%v", rights)
	}
}

// The owner, 2026-12-24: "Only these" was empty at first, and the first folder added to it made all the others go. It
// begins with the folders the list shows now, so that choosing it changes nothing; files in no folder stand under the
// top folder, which then means those alone.
func TestOnlyTheseBeginsWithWhatShows(t *testing.T) {
	e := setup(t)
	music, phone, docs := e.mkdir(e.root, "Music"), e.mkdir(e.root, "Phone"), e.mkdir(e.root, "Docs")
	album, calls, empty := e.mkdir(music, "Album"), e.mkdir(phone, "Calls"), e.mkdir(e.root, "Empty")
	e.upload(album, "one.mp3", "ID3 1", "")
	e.upload(phone, "ring.mp3", "ID3 2", "")
	e.upload(calls, "call.mp3", "ID3 3", "")
	e.upload(e.root, "loose.mp3", "ID3 4", "")
	e.upload(docs, "notes.pdf", "%PDF-1.4 notes", "")
	gone := e.upload(empty, "gone.mp3", "ID3 5", "")
	if err := e.d.Trash(e.ctx, e.user.ID, gone.ID, gone.Rev); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeExclusions(e.ctx, e.user.ID, drive.CategoryAudio, []string{calls.ID}); err != nil {
		t.Fatal(err)
	}
	before := e.shownIn(e.user.ID, drive.CategoryAudio)
	if want := []string{"loose.mp3", "one.mp3", "ring.mp3"}; !slices.Equal(before, want) {
		t.Fatalf("before: %v", before)
	}
	got, err := e.d.ShownFolders(e.ctx, e.user.ID, drive.CategoryAudio)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, n := range got {
		ids = append(ids, n.ID)
	}
	if want := []string{e.root.ID, music.ID, phone.ID}; !slices.Equal(ids, want) {
		t.Fatalf("the folders that show: %+v", got)
	}
	keep := func(folders ...string) []string {
		t.Helper()
		if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryAudio, folders); err != nil {
			t.Fatal(err)
		}
		return e.shownIn(e.user.ID, drive.CategoryAudio)
	}
	if now := keep(ids...); !slices.Equal(now, before) {
		t.Fatalf("kept to what showed: %v", now)
	}
	if now := keep(e.root.ID, music.ID); !slices.Equal(now, []string{"loose.mp3", "one.mp3"}) {
		t.Fatalf("without Phone: %v", now)
	}
	if now := keep(music.ID); !slices.Equal(now, []string{"one.mp3"}) {
		t.Fatalf("without those in no folder: %v", now)
	}
	if got, err := e.d.ShownFolders(e.ctx, e.user.ID, "nonsense"); !errors.Is(err, drive.ErrUnknownCategory) {
		t.Fatalf("an unknown kind: %v %v", got, err)
	}
}

// The top folder kept to is the files directly in it on every page of Photos and in the albums, not only in the lists.
func TestLooseFilesAloneOnPhotos(t *testing.T) {
	e := setup(t)
	camera, icons := e.mkdir(e.root, "Camera"), e.mkdir(e.root, "Icons")
	loose := e.upload(e.root, "loose.jpg", drive.PhotoTaken("2020:11:07 10:00:00"), "")
	cam := e.upload(camera, "cam.jpg", drive.PhotoTaken("2021:11:07 10:00:00"), "")
	icon := e.upload(icons, "icon.jpg", drive.PhotoTaken("2022:11:07 10:00:00"), "")
	e.readPhotos()
	al, err := e.d.CreateAlbum(e.ctx, e.user.ID, "All", []string{loose.ID, cam.ID, icon.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SetTypeInclusions(e.ctx, e.user.ID, drive.CategoryMedia, []string{e.root.ID, camera.ID}); err != nil {
		t.Fatal(err)
	}
	want := []string{"cam.jpg", "loose.jpg"}
	if got := e.shownIn(e.user.ID, drive.CategoryImages); !slices.Equal(got, want) {
		t.Errorf("Photos: %v", got)
	}
	if got := e.memories(11, 7, 2026); len(got) != 2 || slices.Contains(got, "icon.jpg") {
		t.Errorf("On this day: %v", got)
	}
	items, err := e.d.AlbumItems(e.ctx, e.user.ID, al.ID)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, it := range items {
		names = append(names, it.Name)
	}
	slices.Sort(names)
	if !slices.Equal(names, want) {
		t.Errorf("the album: %v", names)
	}
}
