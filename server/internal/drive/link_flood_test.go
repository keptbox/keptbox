package drive_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// Files that take no room were held back by nothing: whoever had an upload link could fill the folder with millions of them.
func TestAnUploadLinkTakesNoFloodOfFilesThatTakeNoRoom(t *testing.T) {
	drive.LinkFiles(t, 5)
	e := setup(t)
	box := e.mkdir(e.root, "In")
	sh, err := share.New(e.ctx, e.db)
	if err != nil {
		t.Fatal(err)
	}
	link := func() string {
		l, err := sh.Create(e.ctx, e.user.ID, box.ID, true, share.Options{AllowUpload: true})
		if err != nil {
			t.Fatal(err)
		}
		return l.ID
	}
	begin := func(link, name string, size int) (string, error) {
		u, err := e.d.CreateUploadVia(e.ctx, e.user.ID, box.ID, name, int64(size), "rename", link)
		return u.ID, err
	}
	finish := func(id, content string) error {
		_, _, err := e.d.WriteUpload(e.ctx, e.user.ID, id, 0, strings.NewReader(content))
		return err
	}
	send := func(link, name, content string) error {
		id, err := begin(link, name, len(content))
		if err == nil {
			err = finish(id, content)
		}
		return err
	}
	empty := link()
	for i := range 5 {
		if err := send(empty, fmt.Sprint(i, ".txt"), ""); err != nil {
			t.Fatalf("file %d: %v", i, err)
		}
	}
	mustErr(t, send(empty, "one more.txt", ""), drive.ErrLinkFull)

	// Those that began while there was room for them do not slip in at the end either.
	var began []string
	together := link()
	for i := range 8 {
		id, err := begin(together, fmt.Sprint("x", i), 1)
		if err != nil {
			t.Fatal(err)
		}
		began = append(began, id)
	}
	taken := 0
	for _, id := range began {
		switch err := finish(id, "x"); {
		case err == nil:
			taken++
		case !errors.Is(err, drive.ErrLinkFull):
			t.Fatal(err)
		}
	}
	if taken != 5 {
		t.Fatalf("%d of eight were taken", taken)
	}

	// Photos are another matter: each brings the room for the next.
	photos := link()
	for i := range 12 {
		if err := send(photos, fmt.Sprint("photo", i, ".jpg"), strings.Repeat("a photo ", 10<<10)); err != nil {
			t.Fatalf("photo %d: %v", i, err)
		}
	}
	// The owner is held back by nothing.
	for i := range 8 {
		e.upload(box, fmt.Sprint("mine", i), "", "")
	}
}
