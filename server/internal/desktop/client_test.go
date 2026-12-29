package desktop_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// The client as the window uses it: signed in, a folder chosen, passes on their own when something
// changes, paused, and stopping to ask when many are gone.

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	// Long, for a machine busy with other things: what is right is there at once, and only what is wrong waits.
	for end := time.Now().Add(time.Minute); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("never: %s", what)
}

func TestTheClientSyncsOnItsOwn(t *testing.T) {
	w := newWorld(t)
	settings := filepath.Join(t.TempDir(), "KeptBox", "desktop.json")
	c, err := desktop.Open(settings)
	if err != nil || c.Status().State != desktop.SignedOut {
		t.Fatalf("%v %v", c.Status(), err)
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "not the password", ""); err == nil {
		t.Fatal("signed in with a wrong password")
	}
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	if c.Status().State != desktop.Choosing {
		t.Fatalf("%v", c.Status())
	}
	// Named for the person's list of devices, and not as the phone app, whose sessions may do more.
	var agent string
	var app bool
	if err := w.db.QueryRowContext(w.ctx, `SELECT user_agent, app FROM sessions ORDER BY created_at DESC LIMIT 1`).Scan(&agent, &app); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(agent, "KeptBox-Desktop (") || !strings.HasSuffix(agent, "; "+map[string]string{"linux": "Linux", "darwin": "macOS"}[runtime.GOOS]+")") || app {
		t.Fatalf("the session is %q, the app's: %v", agent, app)
	}
	if fi, err := os.Stat(settings); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("the session's file is not the person's alone: %v %v", fi.Mode(), err)
	}
	c.Interval = time.Hour // only what is heard makes a pass here
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	w.write("before.txt", "there before")
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first pass", func() bool { _, ok := w.there()["before.txt"]; return ok })
	// A file saved here goes up by itself, a moment after.
	w.write("saved.txt", "saved in an editor")
	eventually(t, "a saved file sent", func() bool { return w.there()["saved.txt"] == "saved in an editor" })
	eventually(t, "it is the newest of what happened", func() bool {
		r := c.Status().Recent
		return len(r) >= 2 && r[0].Event == desktop.Event{What: desktop.Sent, Path: "saved.txt"} && r[0].Local == w.local &&
			r[1].Path == "before.txt" && !r[0].At.IsZero()
	})
	eventually(t, "up to date", func() bool { return c.Status().State == desktop.Idle })

	// Paused: nothing goes.
	c.Pause(true)
	w.write("while-paused.txt", "waits")
	time.Sleep(2500 * time.Millisecond)
	if _, ok := w.there()["while-paused.txt"]; ok {
		t.Fatal("sent while paused")
	}
	c.Pause(false)
	eventually(t, "sent once resumed", func() bool { _, ok := w.there()["while-paused.txt"]; return ok })

	// Started again from its settings, it goes on where it was.
	c2, err := desktop.Open(settings)
	if err != nil || c2.Status().State != desktop.Idle || len(c2.Settings().Folders) != 1 || c2.Settings().Folders[0].RemotePath != "Laptop" {
		t.Fatalf("%v %+v %v", c2.Status(), c2.Settings(), err)
	}
}

func TestTheClientAsksWhenManyAreGone(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	for i := 0; i < 60; i++ {
		w.write(filepath.Join("box", string(rune('a'+i%26))+string(rune('a'+i/26))+".txt"), "x")
	}
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	c.Choose(w.local, w.synced.ID, "Laptop")
	var most atomic.Int64
	c.OnChange(func(st desktop.Status) {
		if st.State == desktop.Syncing && st.Total > 0 && st.Doing == w.local && int64(st.Done) > most.Load() {
			most.Store(int64(st.Done))
		}
	})
	eventually(t, "the first pass", func() bool { return len(w.there()) == 61 })
	eventually(t, "how far it was said", func() bool { return most.Load() >= 61 && c.Status().Total == 0 })
	os.RemoveAll(filepath.Join(w.local, "box"))
	c.SyncNow()
	eventually(t, "asked", func() bool { return c.Status().State == desktop.NeedsYou })
	if len(w.there()) != 61 {
		t.Fatal("deleted before asking")
	}
	if err := c.ResolveDeletions(w.synced.ID, c.Status().Folders[0].Review, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "gone once allowed", func() bool { return len(w.there()) == 0 })
}

func TestASessionEndedAsksToSignInAgain(t *testing.T) {
	w := newWorld(t)
	path := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(path)
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c.Choose(w.local, w.synced.ID, "Laptop")
	// The session is ended elsewhere (signed out of all devices, say).
	if _, err := w.db.ExecContext(w.ctx, `DELETE FROM sessions`); err != nil {
		t.Fatal(err)
	}
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	c.SyncNow()
	eventually(t, "signed out", func() bool { return c.Status().State == desktop.SignedOut })
	if c2, _ := desktop.Open(path); c2.Settings().Token != "" {
		t.Fatal("the dead session is kept")
	}
}

// Several pairs (K1806): each kept the same as its own server folder, none in another, each forgotten
// alone, with nothing deleted on either side.
func TestSeveralFoldersAreKeptEachAlone(t *testing.T) {
	w := newWorld(t)
	settings := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(settings)
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	phone, err := w.d.Mkdir(w.ctx, w.user.ID, w.root.ID, "Phone", false)
	if err != nil {
		t.Fatal(err)
	}
	inLaptop, err := w.d.Mkdir(w.ctx, w.user.ID, w.synced.ID, "Inside", false)
	if err != nil {
		t.Fatal(err)
	}
	second, third := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(w.local, "sub"), 0o755)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(w.local, link); err != nil {
		t.Fatal(err)
	}
	if err := c.Choose(w.local, w.synced.ID, "Laptop"); err != nil {
		t.Fatal(err)
	}
	// With files of it here, one folder is not taken out of the other (nested_test.go has the rest).
	w.write("Inside/here.txt", "in the first")
	os.MkdirAll(filepath.Join(third, "Laptop"), 0o755)
	os.WriteFile(filepath.Join(third, "Laptop", "here.txt"), []byte("in the third"), 0o644)
	var also *desktop.AlsoHereError
	for id, name := range map[string]string{inLaptop.ID: "Inside", w.root.ID: "Laptop"} {
		if err := c.Choose(third, id, "x"); !errors.As(err, &also) || also.Name != name {
			t.Errorf("%s: %v", name, err)
		}
	}
	for _, bad := range []struct {
		local, remote string
		want          error
	}{
		{filepath.Join(w.local, "sub"), phone.ID, desktop.ErrOverlapHere}, // in the first
		{filepath.Dir(w.local), phone.ID, desktop.ErrOverlapHere},         // holds the first
		{w.local + "/.", phone.ID, desktop.ErrOverlapHere},                // the first, written otherwise
		{link, phone.ID, desktop.ErrOverlapHere},                          // the first, through a link
		{third, w.synced.ID, desktop.ErrOverlapThere},                     // the same server folder
		{filepath.Join(third, "nothing"), phone.ID, desktop.ErrNoFolder},
	} {
		if err := c.Choose(bad.local, bad.remote, "x"); !errors.Is(err, bad.want) {
			t.Errorf("%s, %s: %v, want %v", bad.local, bad.remote, err, bad.want)
		}
	}
	if err := c.Choose(second, phone.ID, "Phone"); err != nil {
		t.Fatal(err)
	}
	if n := len(c.Settings().Folders); n != 2 {
		t.Fatalf("%d pairs", n)
	}
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	inPhone := func(name string) bool {
		kids, err := w.r.Children(w.ctx, phone.ID)
		if err != nil {
			return false
		}
		for _, k := range kids {
			if k.Name == name {
				return true
			}
		}
		return false
	}
	w.write("a.txt", "laptop")
	os.WriteFile(filepath.Join(second, "b.txt"), []byte("phone"), 0o644)
	eventually(t, "both sent", func() bool { return w.there()["a.txt"] == "laptop" && inPhone("b.txt") })
	if _, ok := w.there()["b.txt"]; ok || inPhone("a.txt") {
		t.Fatal("a file went to the other pair's folder")
	}
	eventually(t, "each pair said", func() bool {
		st := c.Status()
		return st.State == desktop.Idle && len(st.Folders) == 2
	})

	// Forgotten: nothing deleted on either side, its state gone, its files no longer sent.
	statePhone := filepath.Join(filepath.Dir(settings), "state-"+phone.ID+".json")
	if _, err := os.Stat(statePhone); err != nil {
		t.Fatalf("no state for the pair: %v", err)
	}
	if err := c.Forget(phone.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(statePhone); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("its state kept: %v", err)
	}
	os.WriteFile(filepath.Join(second, "later.txt"), []byte("stays here"), 0o644)
	w.write("c.txt", "still kept")
	eventually(t, "the other pair goes on", func() bool { return w.there()["c.txt"] == "still kept" })
	c.SyncNow()
	time.Sleep(500 * time.Millisecond)
	if inPhone("later.txt") || !inPhone("b.txt") {
		t.Fatal("a forgotten pair is still synced, or lost its files")
	}
	if _, err := os.Stat(filepath.Join(second, "b.txt")); err != nil {
		t.Fatal("a forgotten pair's files are gone here")
	}
	c2, _ := desktop.Open(settings)
	if f := c2.Settings().Folders; len(f) != 1 || f[0].RemoteID != w.synced.ID {
		t.Fatalf("%+v", f)
	}
}

// The one folder of the first alphas' settings is read as the first pair, and written back as one.
func TestTheFirstAlphasFolderIsKept(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	os.WriteFile(path, []byte(`{"server":"https://box.example","token":"t","local":"/home/a/KeptBox","remote_id":"n1","remote_path":"My files / laptop"}`), 0o600)
	c, err := desktop.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if f := c.Settings().Folders; len(f) != 1 || f[0] != (desktop.Pair{Local: "/home/a/KeptBox", RemoteID: "n1", RemotePath: "My files / laptop"}) {
		t.Fatalf("%+v", f)
	}
	if c.Status().State != desktop.Idle {
		t.Fatalf("%v", c.Status().State)
	}
	c.Pause(true) // writes the settings
	var raw map[string]any
	b, _ := os.ReadFile(path)
	json.Unmarshal(b, &raw)
	if _, old := raw["remote_id"]; old || raw["folders"] == nil {
		t.Fatalf("%s", b)
	}
}

// The session is in the system's keyring, not in the file; without a keyring, in the file (the person's
// alone); gone from the keyring when signed out, or when the server ended it (K1807).
func TestTheSessionIsKeptInTheKeyring(t *testing.T) {
	w := newWorld(t)
	k := &desktop.MemoryKeyring{Kept: map[string]string{}}
	desktop.UseKeyring(k)
	defer desktop.UseKeyring(&desktop.MemoryKeyring{Kept: map[string]string{}})
	path := filepath.Join(t.TempDir(), "desktop.json")
	c, _ := desktop.Open(path)
	if err := c.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	tok := c.Settings().Token
	if tok == "" || bytes.Contains(b, []byte(tok)) || len(k.Kept) != 1 {
		t.Fatalf("the session is in the file, or not in the keyring: %s %v", b, k.Kept)
	}
	c.Choose(w.local, w.synced.ID, "Laptop") // saved again: still not in the file
	if b, _ := os.ReadFile(path); bytes.Contains(b, []byte(tok)) {
		t.Fatalf("%s", b)
	}
	c2, _ := desktop.Open(path)
	if c2.Settings().Token != tok || c2.Status().State != desktop.Idle {
		t.Fatalf("not read back from the keyring: %+v", c2.Status())
	}
	// The keyring cannot be read at this start: signed out, the file not trusted for it.
	k.Broken = true
	if c3, _ := desktop.Open(path); c3.Status().State != desktop.SignedOut {
		t.Fatalf("%+v", c3.Status())
	}
	k.Broken = false
	if err := c2.SignOut(); err != nil {
		t.Fatal(err)
	}
	if len(k.Kept) != 0 {
		t.Fatalf("kept after signing out: %v", k.Kept)
	}

	// Without a keyring: in the file, which is the person's alone.
	k.Broken = true
	c4, _ := desktop.Open(path)
	if err := c4.SignIn(w.ctx, w.url, "alice", "correct horse battery", ""); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(path)
	if !bytes.Contains(b, []byte(c4.Settings().Token)) {
		t.Fatalf("lost without a keyring: %s", b)
	}
	if c5, _ := desktop.Open(path); c5.Settings().Token != c4.Settings().Token {
		t.Fatal("not read back from the file")
	}

	// The server ends the session: gone from the keyring too.
	k.Broken = false
	c6, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c6.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c6.Choose(t.TempDir(), w.synced.ID, "Laptop")
	if len(k.Kept) != 1 {
		t.Fatalf("%v", k.Kept)
	}
	w.db.ExecContext(w.ctx, `DELETE FROM sessions`)
	c6.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c6.Run(ctx)
	c6.SyncNow()
	eventually(t, "signed out", func() bool { return c6.Status().State == desktop.SignedOut })
	eventually(t, "out of the keyring", func() bool { k2, _ := k.Get(w.url + " alice"); return k2 == "" })
}

// With several pairs, "yes, I deleted them" is for the pair that asked, not for the others.
func TestAllowingDeletionsIsForThePairThatAsked(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	other, err := w.d.Mkdir(w.ctx, w.user.ID, w.root.ID, "Other", false)
	if err != nil {
		t.Fatal(err)
	}
	second := t.TempDir()
	for i := 0; i < 60; i++ {
		name := string(rune('a'+i%26)) + string(rune('a'+i/26)) + ".txt"
		w.write(filepath.Join("box", name), "x")
		os.MkdirAll(filepath.Join(second, "box"), 0o755)
		os.WriteFile(filepath.Join(second, "box", name), []byte("y"), 0o644)
	}
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.Choose(second, other.ID, "Other")
	count := func(id string) int {
		box, err := w.r.Children(w.ctx, id)
		if err != nil || len(box) != 1 {
			return -1
		}
		kids, _ := w.r.Children(w.ctx, box[0].ID)
		return len(kids)
	}
	eventually(t, "both sent", func() bool { return count(w.synced.ID) == 60 && count(other.ID) == 60 })
	eventually(t, "up to date", func() bool { return c.Status().State == desktop.Idle })
	os.RemoveAll(filepath.Join(w.local, "box"))
	c.SyncNow()
	eventually(t, "asked", func() bool { return c.Status().State == desktop.NeedsYou })
	// Meanwhile many go from the second pair too, unasked yet: the answer is not for them.
	os.RemoveAll(filepath.Join(second, "box"))
	if err := c.ResolveDeletions(w.synced.ID, c.Status().Folders[0].Review, false); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the first pair's gone", func() bool { return len(w.there()) == 0 })
	eventually(t, "the second pair asks for itself", func() bool {
		st := c.Status()
		return st.State == desktop.NeedsYou && len(st.Folders) == 2 && !st.Folders[0].ManyGone && st.Folders[1].ManyGone
	})
	if count(other.ID) != 60 {
		t.Fatal("deleted on the strength of the other pair's answer")
	}
}
