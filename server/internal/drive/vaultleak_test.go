package drive_test

import (
	"database/sql"
	"errors"
	"fmt"
	"math/rand/v2"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Nothing in the vault's folder, at any depth, is read for content search or Photos, nor found there when it
// was read before it went in.
func TestVaultStaysOutOfSearchAndPhotos(t *testing.T) {
	e := setup(t)
	vault := e.mkdir(e.root, drive.VaultFolder)
	deep := e.mkdir(vault, "Sub")
	before := e.upload(e.root, "before.txt", "needle-moved", "")
	shot := e.upload(e.root, "before.jpg", drive.PhotoTaken("2023:11:07 10:00:00"), "")
	papers := e.mkdir(e.root, "Papers") // what is in a folder that goes in stays as it was read
	e.upload(papers, "paper.txt", "needle-folder", "")
	e.index()
	e.readPhotos()
	if len(e.searchInside("needle-moved")) != 1 || len(e.searchInside("needle-folder")) != 1 || len(e.memories(11, 7, 2026)) != 1 {
		t.Fatal("not indexed before it went in")
	}
	for _, n := range []drive.Node{before, shot, papers} {
		if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &vault.ID}); err != nil {
			t.Fatal(err)
		}
	}
	e.upload(vault, "inside.txt", "needle-inside", "")
	e.upload(deep, "deep.txt", "needle-deep", "")
	e.upload(vault, "inside.jpg", drive.PhotoTaken("2024:11:07 10:00:00"), "")
	e.upload(deep, "deep.jpg", drive.PhotoTaken("2022:11:07 10:00:00"), "")
	e.index()
	e.readPhotos()
	for _, q := range []string{"needle-moved", "needle-folder", "needle-inside", "needle-deep"} {
		if hits := e.searchInside(q); len(hits) != 0 {
			t.Errorf("%s found in the vault: %v", q, hits[0].Node.Name)
		}
	}
	if got := e.memories(11, 7, 2026); len(got) != 0 {
		t.Errorf("vault photos on this day: %v", got)
	}
}

// A person's face count is of the photos Photos shows: faces read before a photo went into the vault are not
// told by the count.
func TestPeopleCountNoFacesFromTheVault(t *testing.T) {
	e := setup(t)
	r := rand.New(rand.NewPCG(5, 6))
	vault := e.mkdir(e.root, drive.VaultFolder)
	var all []drive.Node
	for i := range 6 {
		all = append(all, e.upload(e.root, fmt.Sprintf("p%d.jpg", i), drive.PhotoTaken(fmt.Sprintf("2024:11:0%d 10:00:00", i+1)), ""))
	}
	e.readPhotos()
	for _, n := range all {
		if err := e.d.SaveFaces(e.ctx, n, found(faceOf(41, 0.1, r))); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range all[3:] {
		n, err := e.d.Get(e.ctx, e.user.ID, n.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.d.Update(e.ctx, e.user.ID, n.ID, n.Rev, drive.Change{ParentID: &vault.ID}); err != nil {
			t.Fatal(err)
		}
	}
	people, err := e.d.People(e.ctx, e.user.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(people) != 1 || people[0].Faces != 3 || people[0].Photos != 3 {
		t.Fatalf("people: %+v", people)
	}
}

// Nothing is kept of a vault file's picture, not even the date in its name.
func TestNoNameDateForTheVault(t *testing.T) {
	e := setup(t)
	vault := e.mkdir(e.root, drive.VaultFolder)
	n := e.upload(vault, "2024-11-07 birthday.jpg", "not a jpeg", "")
	e.readPhotos()
	var taken sql.NullInt64
	if err := e.db.QueryRow(`SELECT taken_at FROM photo_facts WHERE node_id = ?`, n.ID).Scan(&taken); err != nil && !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	var onNode sql.NullInt64
	if err := e.db.QueryRow(`SELECT taken_at FROM nodes WHERE id = ?`, n.ID).Scan(&onNode); err != nil {
		t.Fatal(err)
	}
	if taken.Valid || onNode.Valid {
		t.Fatalf("a date was kept: %v %v", taken, onNode)
	}
}
