package api_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// An account is deleted, and somebody else gets one with the same name. A plain copy on the backup disk is kept under that name: the new one
// must neither get the files of the one before, nor have them put aside to go after a month.
func TestAPlainCopyIsNotHandedToTheNextOfThatName(t *testing.T) {
	c, _, one, files := backupServer(t)
	first, bob, bobRoot := c.addUser("bob", "")
	bob.tusUpload(bobRoot, "diary.txt", "what only the first bob may read")
	bob.expect(bob.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":""}`), 204)
	bob.expect(bob.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	waitForBackup(t, bob, "first")
	diary := func() (at []string) {
		_ = filepath.WalkDir(one, func(p string, d os.DirEntry, err error) error {
			if err == nil && d.Name() == "diary.txt" {
				at = append(at, strings.TrimPrefix(p, one))
			}
			return nil
		})
		return at
	}
	was := diary()
	if len(was) != 1 {
		t.Fatalf("not copied: %v", was)
	}
	c.expect(c.do("DELETE", "/api/v1/admin/users/"+first.ID, `{"confirm":"bob","own_password":"correct horse battery"}`), 204)

	_, next, nextRoot := c.addUser("bob", "")
	next.tusUpload(nextRoot, "mine.txt", "the second bob's")
	next.expect(next.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":""}`), 204)
	r := next.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"current"}`)
	if r.StatusCode == 202 {
		waitForNote(t, next, "first")
	}
	if got, _ := filepath.Glob(filepath.Join(files, "bob", "*", "diary.txt")); len(got) > 0 {
		b, _ := os.ReadFile(got[0])
		t.Errorf("the second bob has it: %s: %q", strings.TrimPrefix(got[0], files), b)
	}
	next.expect(next.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
	if p := waitForBackup(t, next, "first"); p.Backup.LastError != nil {
		t.Errorf("the second bob has no backup: %s", *p.Backup.LastError)
	}
	if now := diary(); len(now) != 1 || now[0] != was[0] {
		t.Errorf("the first bob's was at %v, and is at %v", was, now)
	}
	if got, _ := filepath.Glob(filepath.Join(one, "*", "files", "mine.txt")); len(got) != 1 {
		t.Errorf("the second bob's is not copied: %v", got)
	}
}

// Backups turned on before 0.10.6 have a mark that says nobody. Whoever has been using it goes on with it; whoever got the name later does not,
// and a disk with another server's copies, or a folder of one's own, put in its place is left as it is.
func TestAPlainCopyFromBeforeStaysWithWhoMadeIt(t *testing.T) {
	c, _, one, files := backupServer(t)
	_, bob, bobRoot := c.addUser("bob", "")
	id := bob.tusUpload(bobRoot, "one.txt", "one")
	run := func() *string {
		bob.expect(bob.do("POST", "/api/v1/me/backup/run", `{"target":"first"}`), 202)
		return waitForBackup(t, bob, "first").Backup.LastError
	}
	read := func(name string) string { b, _ := os.ReadFile(filepath.Join(one, name)); return string(b) }
	write := func(name, text string, at time.Time) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(one, name)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(one, name), []byte(text), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(filepath.Join(one, name), at, at); err != nil {
			t.Fatal(err)
		}
	}
	on := func() { bob.expect(bob.do("PUT", "/api/v1/me/backup", `{"target":"first","passphrase":""}`), 204) }
	on()
	if err := run(); err != nil {
		t.Fatal(*err)
	}
	old, long := "KeptBox copy\n", time.Now().AddDate(-1, 0, 0)

	write("bob/.keptbox-copy", old, long) // as an older version left it, however old: his backup goes there
	bob.expect(bob.do("DELETE", "/api/v1/nodes/"+id, "", "If-Match", bob.rev(id)), 204)
	bob.tusUpload(bobRoot, "two.txt", "two")
	if err := run(); err != nil || read("bob/files/two.txt") != "two" {
		t.Fatalf("his own is not gone on with: %v", err)
	}
	if read("bob/.keptbox-copy") == old {
		t.Error("the mark still says nobody")
	}
	on() // once more: still the same one
	if err := run(); err != nil || read("bob-2/files/two.txt") != "" {
		t.Fatalf("turned on again it went elsewhere: %v", err)
	}

	write("bob/.keptbox-copy", old+"SOMEBODYELSE\n", time.Now()) // the disk of another server is at the place now
	if err := run(); err == nil || !strings.Contains(*err, "another account") {
		t.Errorf("into somebody else's: %v", err)
	}
	bob.expect(bob.do("POST", "/api/v1/me/backup/restore", `{"target":"first","snapshot":"current"}`), 202)
	if note := waitForNote(t, bob, "first"); !strings.Contains(note, "another account") {
		t.Errorf("out of somebody else's: %s", note)
	}
	if got, _ := filepath.Glob(filepath.Join(files, "bob", "Restored*")); len(got) > 0 {
		t.Errorf("a folder for nothing: %v", got)
	}
	bob.expect(bob.do("POST", "/api/v1/me/backup/off", `{"target":"first"}`), 204)
	write("bob-2/.keptbox-copy", old, long)          // from before he had an account
	write("bob-2/files/theirs.txt", "theirs", long)  //
	write("bob-3/holiday.jpg", "not a backup", long) // no backup at all
	on()
	if err := run(); err != nil {
		t.Fatal(*err)
	}
	for name, want := range map[string]string{"bob/files/two.txt": "two", "bob-2/files/theirs.txt": "theirs", "bob-3/holiday.jpg": "not a backup", "bob-2/files/two.txt": "", "bob-3/files/two.txt": "", "bob-4/files/two.txt": "two"} {
		if got := read(name); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}
