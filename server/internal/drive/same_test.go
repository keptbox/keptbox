package drive_test

import (
	"errors"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// K1775: a copy goes as one only if it is, byte for byte, the file kept, whatever the hashes say.
func TestSameAsReadsTheFilesThrough(t *testing.T) {
	e := setup(t)
	dbs := e.mkdir(e.root, "Databases")
	keep := e.upload(dbs, "msgstore.db.crypt14", "the very same bytes", "")
	copy1 := e.upload(dbs, "msgstore-2026-11-27.1.db.crypt14", "the very same bytes", "")
	copy2 := e.upload(dbs, "msgstore-2026-11-26.1.db.crypt14", "the very same bytes", "")
	other := e.upload(dbs, "other.db", "different bytes!!!!", "") // the same size
	if n, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, copy1.ID); err != nil || n.ID != copy1.ID {
		t.Fatalf("the same: %v", err)
	}
	// Rewritten in place outside KeptBox, the same size, the hash not seen to be stale yet.
	if err := os.WriteFile(e.disk("Databases", "msgstore-2026-11-26.1.db.crypt14"), []byte("the very SAME bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, copy2.ID); !errors.Is(err, drive.ErrNotSame) {
		t.Fatalf("a stale hash was believed: %v", err)
	}
	for name, id := range map[string]string{"different": other.ID, "itself": keep.ID, "a folder": dbs.ID} {
		if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, id); !errors.Is(err, drive.ErrNotSame) {
			t.Errorf("%s: %v", name, err)
		}
	}
	bob := addUser(t, e, "bob")
	if _, err := e.d.SameAs(e.ctx, bob.ID, keep.ID, copy1.ID); !errors.Is(err, drive.ErrNotFound) {
		t.Fatalf("another's: %v", err)
	}
	// Grown since it was hashed: the size says it.
	if err := os.WriteFile(e.disk("Databases", "msgstore-2026-11-27.1.db.crypt14"), []byte("the very same bytes and more"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, copy1.ID); !errors.Is(err, drive.ErrNotSame) {
		t.Fatalf("grown: %v", err)
	}
	// Both grown alike behind KeptBox's back: the same bytes, but not what was hashed; it waits for the scan.
	if err := os.WriteFile(e.disk("Databases", "msgstore.db.crypt14"), []byte("the very same bytes and more"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := e.d.SameAs(e.ctx, e.user.ID, keep.ID, copy1.ID); !errors.Is(err, drive.ErrNotSame) {
		t.Fatalf("both grown: %v", err)
	}
}
