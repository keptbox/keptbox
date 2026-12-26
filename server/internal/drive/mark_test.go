package drive_test

import (
	"fmt"
	"testing"

	"github.com/keptbox/keptbox/server/internal/db/dbtest"
)

// The mark tells a program that a backup was put back on the server, and only that.
func TestTheMarkSaysThatTheServerWentBack(t *testing.T) {
	e := setup(t)
	mark := func(known string, cursor int64) (string, bool) {
		t.Helper()
		now, back, err := e.d.Mark(e.ctx, known, cursor)
		if err != nil {
			t.Fatal(err)
		}
		return now, back
	}
	last := func() (n int64) {
		t.Helper()
		if err := e.db.QueryRow(`SELECT COALESCE(max(seq), 0) FROM change_log`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for _, odd := range []string{"", "x", "-", "0-", "-5-abc", "99999999999999999999-ab"} {
		if _, back := mark(odd, 0); back {
			t.Errorf("%q: went back", odd)
		}
	}
	e.upload(e.root, "a.txt", "a", "")
	before, _ := mark("", 0)
	at := last()
	e.upload(e.root, "b.txt", "b", "")
	now, back := mark(before, at)
	if now == before || now == "" || back {
		t.Fatalf("after another file: %q, %q, %v", before, now, back)
	}

	// An account that goes takes its entries along, also the newest of all.
	bob := addUser(t, e, "bob")
	root, _ := e.d.Root(e.ctx, bob.ID)
	if _, err := e.d.Mkdir(e.ctx, bob.ID, root.ID, "his", false); err != nil {
		t.Fatal(err)
	}
	his, _ := mark("", 0)
	upTo := last()
	if err := e.d.DeleteAccount(e.ctx, bob.ID, "bob"); err != nil {
		t.Fatal(err)
	}
	if last() >= upTo {
		t.Fatal("his entries are still there")
	}
	if _, back := mark(his, last()); back {
		t.Error("an account that was deleted looks like a backup put back")
	}

	// The backup of the time of before is put back.
	numbers := `UPDATE sqlite_sequence SET seq = ? WHERE name = 'change_log'`
	if dbtest.OnPostgres() {
		numbers = `SELECT setval(pg_get_serial_sequence('change_log', 'seq'), ?)`
	}
	for _, q := range []string{`DELETE FROM change_log WHERE seq > ?`, numbers} {
		if _, err := e.db.Exec(q, at); err != nil {
			t.Fatal(err)
		}
	}
	if _, back := mark(before, at); back {
		t.Error("what was known then is still there")
	}
	if _, back := mark(now, 0); !back {
		t.Error("not seen by the mark")
	}
	if _, back := mark("", at+1); !back {
		t.Error("not seen by the cursor")
	}
	for i := 0; last() < upTo; i++ {
		e.upload(e.root, fmt.Sprintf("c%d.txt", i), "c", "")
	}
	if _, back := mark(now, 0); !back {
		t.Error("not seen once other entries have the same numbers")
	}
	if _, back := mark(before, at); back {
		t.Error("what was known then is still there, and the server went on")
	}
}
