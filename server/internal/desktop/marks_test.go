package desktop_test

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// What each file and folder is, as the file manager shows it (K1815): only what a pass left both sides the
// same is "kept"; anything else is said for what it is.
func TestEachFileSaysWhetherItIsKept(t *testing.T) {
	w := newWorld(t)
	w.write("a.txt", "kept")
	w.write("docs/b.txt", "kept too")
	w.write("docs/deeper/c.txt", "and this")
	w.write("~$lock.docx", "office's lock")
	w.write("report (conflict, laptop, 2026-12-01 14.05).txt", "what was here")
	w.write("report (conflict, laptop, 2026-12-01 14.05) (2).txt", "the second one")
	w.write("odd/bad name ", "a name the server refuses")
	os.Symlink("/etc/hostname", filepath.Join(w.local, "link"))
	if m := w.e.Mark("a.txt"); m != desktop.MarkGoing {
		t.Fatalf("before any pass, a file is %q", m)
	}
	if m := w.e.Mark(""); m != desktop.MarkGoing {
		t.Fatalf("before any pass, the folder is %q", m)
	}
	if _, err := w.e.Sync(w.ctx); err != nil { // its problems are the two that cannot be kept
		t.Fatal(err)
	}
	for rel, want := range map[string]string{
		"a.txt": desktop.MarkKept, "docs": desktop.MarkKept, "docs/b.txt": desktop.MarkKept, "docs/deeper/c.txt": desktop.MarkKept,
		"~$lock.docx": desktop.MarkNone, ".keptbox": desktop.MarkNone, "nothing-here.txt": desktop.MarkNone,
		"report (conflict, laptop, 2026-12-01 14.05).txt":     desktop.MarkConflict,
		"report (conflict, laptop, 2026-12-01 14.05) (2).txt": desktop.MarkConflict,
		"link": desktop.MarkProblem, "odd/bad name ": desktop.MarkProblem,
		"odd": desktop.MarkProblem, // a folder holding what cannot be kept
		"":    desktop.MarkProblem, // and so the kept folder itself
	} {
		if m := w.e.Mark(rel); m != want {
			t.Errorf("%q is %q, not %q", rel, m, want)
		}
	}
	os.Remove(filepath.Join(w.local, "link"))
	os.RemoveAll(filepath.Join(w.local, "odd"))
	w.sync()
	if m := w.e.Mark(""); m != desktop.MarkKept {
		t.Fatalf("with nothing left that cannot be kept, the folder is %q", m)
	}
	// Changed here: going until a pass has sent it. Same size, other time too.
	w.write("a.txt", "changed!")
	if m := w.e.Mark("a.txt"); m != desktop.MarkGoing {
		t.Fatalf("a changed file is %q", m)
	}
	w.sync()
	if m := w.e.Mark("a.txt"); m != desktop.MarkKept {
		t.Fatalf("sent, it is %q", m)
	}
	later := time.Now().Add(time.Minute)
	os.Chtimes(filepath.Join(w.local, "docs", "b.txt"), later, later)
	if m := w.e.Mark("docs/b.txt"); m != desktop.MarkGoing {
		t.Fatalf("a file saved again is %q", m)
	}
	// New here, in a new folder: both going.
	w.write("new/n.txt", "new")
	if m, n := w.e.Mark("new"), w.e.Mark("new/n.txt"); m != desktop.MarkGoing || n != desktop.MarkGoing {
		t.Fatalf("a new folder is %q, its file %q", m, n)
	}
	// Brought from the server: kept once here.
	w.upload(w.synced, "from-there.txt", "brought")
	w.sync()
	if m := w.e.Mark("from-there.txt"); m != desktop.MarkKept {
		t.Fatalf("brought, it is %q", m)
	}
	// What a pass that failed leaves: the base as true as it was.
	w.write("a.txt", "changed again")
	w.e.R = desktop.NewRemote("http://127.0.0.1:1", "x", nil)
	if _, err := w.e.Sync(w.ctx); err == nil {
		t.Fatal("a pass with no server went well")
	}
	if m, d, f := w.e.Mark("a.txt"), w.e.Mark("docs/deeper/c.txt"), w.e.Mark("docs"); m != desktop.MarkGoing || d != desktop.MarkKept || f != desktop.MarkKept {
		t.Fatalf("after a failed pass, the changed file is %q, an untouched one %q, a folder %q", m, d, f)
	}
}

// The client's marks: by absolute path, nothing outside the kept folders, a folder going while something in
// it changed and no pass has looked, and "paused" when paused.
func TestTheClientMarksByPath(t *testing.T) {
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	w.write("docs/b.txt", "kept")
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	at := func(rel string) string { return filepath.Join(w.local, filepath.FromSlash(rel)) }
	eventually(t, "kept after the first pass", func() bool { return c.Mark(at("docs/b.txt")) == desktop.MarkKept })
	if files, size := c.Kept(); files != 1 || size != int64(len("kept")) {
		t.Fatalf("kept: %d files, %d bytes", files, size)
	}
	outside := filepath.Join(t.TempDir(), "elsewhere.txt")
	os.WriteFile(outside, []byte("x"), 0o600)
	for _, p := range []string{outside, "docs/b.txt", at("docs") + "/../../elsewhere.txt", filepath.Dir(w.local), ""} {
		if m := c.Mark(p); m != desktop.MarkNone {
			t.Errorf("%q is %q", p, m)
		}
	}
	if m := c.Mark(at("docs") + "/"); m != desktop.MarkKept {
		t.Fatalf("a folder named with a slash after is %q", m)
	}
	// Changed deep in: the folders above are going until a pass has sent it (the watcher said so), then kept.
	heard := make(chan string, 64)
	c.OnMarks(func(root string) { heard <- root })
	c.Pause(true) // so the pass waits and the folder can be seen going
	<-heard
	w.write("docs/b.txt", "changed in an editor")
	eventually(t, "said", func() bool {
		select {
		case r := <-heard:
			return r == filepath.Clean(w.local)
		default:
			return false
		}
	})
	if m := c.Mark(at("docs")); m != desktop.MarkPaused {
		t.Fatalf("a folder with a change in it, paused, is %q", m)
	}
	c.Pause(false)
	defer func() {
		if t.Failed() {
			t.Logf("touched %v; docs %q, b %q, root %q, there %q", c.Touched(), c.Mark(at("docs")), c.Mark(at("docs/b.txt")), c.Mark(w.local), w.there()["docs/b.txt"])
		}
	}()
	eventually(t, "kept once sent", func() bool {
		return c.Mark(at("docs")) == desktop.MarkKept && c.Mark(at("docs/b.txt")) == desktop.MarkKept && c.Mark(w.local) == desktop.MarkKept
	})
	if got := w.there()["docs/b.txt"]; got != "changed in an editor" {
		t.Fatalf("kept, but the server has %q", got)
	}
}

// Linux caps Unix socket paths at 108 bytes. t.TempDir includes the test name
// and can cross that limit when TMPDIR or GOTMPDIR is long.
func shortSocket(t *testing.T) string {
	t.Helper()
	var bases []string
	if d := os.TempDir(); d != "" {
		bases = append(bases, d)
	}
	if d := os.Getenv("GOTMPDIR"); d != "" && d != os.TempDir() {
		bases = append(bases, d)
	}
	if os.TempDir() != "/tmp" {
		bases = append(bases, "/tmp")
	}
	for _, base := range bases {
		dir, err := os.MkdirTemp(base, "kb-")
		if err != nil {
			continue
		}
		sock := filepath.Join(dir, "d", "s")
		if len(sock) < 104 {
			t.Cleanup(func() { os.RemoveAll(dir) })
			return sock
		}
		os.RemoveAll(dir)
	}
	return filepath.Join(t.TempDir(), "d", "s")
}

// The socket the file manager asks on (K1815): the person's own, one JSON line each way, told what changes,
// and none of what it is sent can stop the program or reach outside the kept folders.
func TestTheFileManagersSocket(t *testing.T) {
	desktop.MarksWhenAsked(t, false) // on a Mac the folders are told once marks are asked for: a test of its own
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	w.write("a.txt", "kept")
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	eventually(t, "the first pass", func() bool { return c.Mark(filepath.Join(w.local, "a.txt")) == desktop.MarkKept })

	var shown atomic.Bool
	c.Show = func() { shown.Store(true) }
	sock := shortSocket(t)
	served := make(chan error, 1)
	go func() { served <- c.ServeMarks(ctx, sock) }()
	eventually(t, "the socket", func() bool {
		select {
		case err := <-served:
			t.Fatalf("ServeMarks: %v", err)
		default:
		}
		_, err := os.Stat(sock)
		return err == nil
	})
	if fi, _ := os.Stat(sock); fi.Mode().Perm() != 0o600 {
		t.Fatalf("the socket is %v", fi.Mode())
	}
	if fi, _ := os.Stat(filepath.Dir(sock)); fi.Mode().Perm() != 0o700 {
		t.Fatalf("its folder is %v", fi.Mode())
	}
	// A second program does not take it over: it asks the first to show its window, and ends.
	if _, err := desktop.Listen(sock); !errors.Is(err, desktop.ErrRunning) {
		t.Fatalf("a second one: %v", err)
	}
	if err := desktop.Ask(sock, "show"); err != nil || !shown.Load() {
		t.Fatalf("show: %v %v", err, shown.Load())
	}
	if err := desktop.Ask(sock, "format the disk"); err == nil || err.Error() != "unknown op" {
		t.Fatalf("an unknown op: %v", err)
	}

	conn, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	lines := bufio.NewScanner(conn)
	next := func() map[string]any {
		t.Helper()
		conn.SetReadDeadline(time.Now().Add(10 * time.Second))
		if !lines.Scan() {
			t.Fatalf("no line: %v", lines.Err())
		}
		var m map[string]any
		if err := json.Unmarshal(lines.Bytes(), &m); err != nil {
			t.Fatalf("%q: %v", lines.Text(), err)
		}
		return m
	}
	ask := func(line string) { conn.Write([]byte(line + "\n")) }
	if m := next(); m["op"] != "folders" || len(m["folders"].([]any)) != 1 || m["folders"].([]any)[0] != filepath.Clean(w.local) {
		t.Fatalf("first: %v", m)
	}
	until := func(op string) map[string]any {
		t.Helper()
		for {
			if m := next(); m["op"] == op {
				return m
			}
		}
	}
	mark := func(p string) any {
		t.Helper()
		b, _ := json.Marshal(map[string]string{"op": "mark", "path": p})
		ask(string(b))
		for {
			m := until("mark")
			if got, _ := m["path"].(string); got == p {
				return m["mark"]
			}
		}
	}
	if m := mark(filepath.Join(w.local, "a.txt")); m != "kept" {
		t.Fatalf("a.txt: %v", m)
	}
	for _, p := range []string{"/etc/passwd", "a.txt", filepath.Join(w.local, "..", "x"), "", strings.Repeat("/x", 2000), w.local + "/\x00"} {
		if m := mark(p); m != "" {
			t.Fatalf("%q: %v", p, m)
		}
	}
	ask(`not json`)
	if m := until("error"); m["error"] != "not JSON" {
		t.Fatal(m)
	}
	ask(`{"op":"delete","path":"` + w.local + `"}`)
	if m := until("error"); m["error"] != "unknown op" {
		t.Fatal(m)
	}
	// Told when something changes, and asked again it says so.
	w.write("a.txt", "changed")
	if m := until("changed"); m["path"] != filepath.Clean(w.local) {
		t.Fatal(m)
	}
	eventually(t, "sent and kept", func() bool { return mark(filepath.Join(w.local, "a.txt")) == "kept" && w.there()["a.txt"] == "changed" })
	// A new kept folder is told.
	photos, _ := w.d.Mkdir(w.ctx, w.user.ID, w.root.ID, "Photos", false)
	other := t.TempDir()
	if err := c.Choose(other, photos.ID, "Photos"); err != nil {
		t.Fatal(err)
	}
	if m := until("folders"); len(m["folders"].([]any)) != 2 || m["folders"].([]any)[1] != filepath.Clean(other) {
		t.Fatal(m)
	}

	// Those who ask and never read are let go, and do not keep the places of those who come after.
	big := []byte(strings.Repeat(`{"op":"mark","path":"`+filepath.Join(w.local, "a.txt")+`"}`+"\n", 100))
	deafs := make(chan struct{}, 40)
	for range 40 {
		go func() {
			defer func() { deafs <- struct{}{} }()
			deaf, err := net.Dial("unix", sock)
			if err != nil {
				return
			}
			defer deaf.Close()
			deaf.SetWriteDeadline(time.Now().Add(30 * time.Second))
			for {
				if _, err := deaf.Write(big); err != nil {
					return // let go
				}
			}
		}()
	}
	for range 40 {
		select {
		case <-deafs:
		case <-time.After(40 * time.Second):
			t.Fatal("one who does not read was never let go")
		}
	}
	// Nor does the program wait for one of them. This connection goes on reading meanwhile, or it would be let go like them on a busy computer.
	silent, err := net.Dial("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer silent.Close()
	done := make(chan struct{})
	go func() {
		for i := 0; i < 2000; i++ {
			c.Pause(i%2 == 0) // each one says the marks changed, to everyone
		}
		c.Pause(false)
		close(done)
	}()
	for late, pausing := time.After(20*time.Second), true; pausing; {
		mark(filepath.Join(w.local, "a.txt"))
		select {
		case <-done:
			pausing = false
		case <-late:
			t.Fatal("the program waited for one who does not read")
		default:
		}
	}
	// A line too long ends that connection, not the socket.
	long, _ := net.Dial("unix", sock)
	long.Write([]byte(`{"op":"mark","path":"` + strings.Repeat("a", 2<<20)))
	long.SetReadDeadline(time.Now().Add(10 * time.Second))
	r := bufio.NewReader(long)
	for {
		if _, err := r.ReadString('\n'); err != nil {
			break
		}
	}
	long.Close()
	if m := mark(filepath.Join(w.local, "a.txt")); m != "kept" {
		t.Fatalf("after all that: %v", m)
	}
	// And one who comes now has a place (the first still open: its place is not the one freed).
	first := conn
	defer first.Close()
	if conn, err = net.Dial("unix", sock); err != nil {
		t.Fatal(err)
	}
	lines = bufio.NewScanner(conn)
	if m := mark(filepath.Join(w.local, "a.txt")); m != "kept" {
		t.Fatalf("one who came after them: %v", m)
	}

	// Ended, it takes its socket away; one left by a program that died is taken over.
	cancel()
	if err := <-served; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(sock); err == nil {
		t.Fatal("the socket is left behind")
	}
	l, _ := net.Listen("unix", sock)
	l.(*net.UnixListener).SetUnlinkOnClose(false)
	l.Close()
	ctx2, cancel2 := context.WithCancel(w.ctx)
	go func() { served <- c.ServeMarks(ctx2, sock) }()
	eventually(t, "a dead one's socket taken over", func() bool {
		conn, err := net.Dial("unix", sock)
		if err == nil {
			conn.Close()
		}
		return err == nil
	})
	cancel2()
	<-served
}

// The socket is never made where another could reach it: a folder not the person's alone, or a file that is
// not a socket in its place.
func TestTheSocketIsOnlyMadeInAFolderOfOnesOwn(t *testing.T) {
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	open := filepath.Join(t.TempDir(), "keptbox")
	os.Mkdir(open, 0o755)
	os.Chmod(open, 0o755)
	if err := c.ServeMarks(context.Background(), filepath.Join(open, "desktop.sock")); err == nil {
		t.Fatal("made in a folder others can enter")
	}
	link, target := filepath.Join(t.TempDir(), "keptbox"), t.TempDir()
	os.Chmod(target, 0o700) // the person's own, but reached through a link that could be changed
	os.Symlink(target, link)
	if err := c.ServeMarks(context.Background(), filepath.Join(link, "desktop.sock")); err == nil {
		t.Fatal("made in a folder through a link")
	}
	own := filepath.Join(t.TempDir(), "keptbox")
	os.Mkdir(own, 0o700)
	notSock := filepath.Join(own, "desktop.sock")
	os.WriteFile(notSock, []byte("a file"), 0o600)
	if err := c.ServeMarks(context.Background(), notSock); err == nil {
		t.Fatal("a file taken for a socket")
	}
	if b, _ := os.ReadFile(notSock); string(b) != "a file" {
		t.Fatal("the file in its place is gone")
	}
	if runtime.GOOS != "linux" {
		return // macOS has it beside the settings
	}
	t.Setenv("XDG_RUNTIME_DIR", "")
	if _, err := desktop.SocketPath(); err == nil {
		t.Fatal("a socket with no runtime folder")
	}
	t.Setenv("XDG_RUNTIME_DIR", "relative")
	if _, err := desktop.SocketPath(); err == nil {
		t.Fatal("a socket in a relative folder")
	}
}

// The file manager's menu (K1817): each file and folder shown on the web where it is, its share dialog or
// its versions; nothing for what the server does not have yet, or is outside.
func TestTheMenuOpensTheWebWhereTheFileIs(t *testing.T) {
	desktop.MarksWhenAsked(t, false) // on a Mac the folders are told once marks are asked for: a test of its own
	w := newWorld(t)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	w.write("a.txt", "a")
	w.write("docs/b.txt", "b")
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	at := func(rel string) string { return filepath.Join(w.local, filepath.FromSlash(rel)) }
	eventually(t, "the first pass", func() bool { return c.Mark(at("docs/b.txt")) == desktop.MarkKept })
	a, _ := child(w, w.synced.ID, "a.txt")
	docs, _ := child(w, w.synced.ID, "docs")
	b, _ := child(w, docs.ID, "b.txt")
	for _, k := range []struct{ rel, see, want string }{
		{"a.txt", desktop.SeeFolder, "/folder/" + w.synced.ID + "?open=&show=" + a.ID},
		{"a.txt", desktop.SeeShare, "/folder/" + w.synced.ID + "?do=share&show=" + a.ID},
		{"a.txt", desktop.SeeVersions, "/folder/" + w.synced.ID + "?do=versions&show=" + a.ID},
		{"docs/b.txt", desktop.SeeVersions, "/folder/" + docs.ID + "?do=versions&show=" + b.ID},
		{"docs", desktop.SeeFolder, "/folder/" + docs.ID},
		{"docs", desktop.SeeShare, "/folder/" + w.synced.ID + "?do=share&show=" + docs.ID},
		{"", desktop.SeeFolder, "/folder/" + w.synced.ID},
	} {
		if got, err := c.WebAddress(at(k.rel), k.see); err != nil || got != w.url+k.want {
			t.Errorf("%s %s: %s %v, not %s", k.rel, k.see, got, err, k.want)
		}
	}
	c.Pause(true)
	w.write("new.txt", "not sent")
	outside := filepath.Join(t.TempDir(), "x.txt")
	for _, k := range []struct{ p, see string }{
		{at("new.txt"), desktop.SeeFolder}, {outside, desktop.SeeFolder}, {"a.txt", desktop.SeeFolder},
		{at("docs") + "/../../x.txt", desktop.SeeFolder}, {at("docs"), desktop.SeeVersions}, {at(""), desktop.SeeShare},
		{at("a.txt"), "delete"}, {at("a.txt"), ""},
	} {
		if got, err := c.WebAddress(k.p, k.see); err == nil {
			t.Errorf("%s %s: %s", k.p, k.see, got)
		}
	}
	if _, err := c.WebAddress(at("new.txt"), desktop.SeeShare); !errors.Is(err, desktop.ErrNotThereYet) {
		t.Fatalf("not sent yet: %v", err)
	}

	// Asked on the socket: the browser opened there; a pass asked for.
	var opened atomic.Value
	c.OpenURL = func(u string) { opened.Store(u) }
	sock := shortSocket(t)
	served := make(chan error, 1)
	go func() { served <- c.ServeMarks(ctx, sock) }()
	eventually(t, "the socket", func() bool {
		select {
		case err := <-served:
			t.Fatalf("ServeMarks: %v", err)
		default:
		}
		_, err := os.Stat(sock)
		return err == nil
	})
	if err := desktop.AskAbout(sock, "open", at("docs/b.txt"), desktop.SeeShare); err != nil || opened.Load() != w.url+"/folder/"+docs.ID+"?do=share&show="+b.ID {
		t.Fatalf("open: %v %v", err, opened.Load())
	}
	if err := desktop.AskAbout(sock, "open", outside, desktop.SeeFolder); err == nil {
		t.Fatal("opened something outside")
	}
	if err := desktop.AskAbout(sock, "open", at("a.txt"), "https://elsewhere.example"); err == nil || opened.Load() != w.url+"/folder/"+docs.ID+"?do=share&show="+b.ID {
		t.Fatalf("opened %v: %v", opened.Load(), err)
	}
	c.Pause(false)
	if err := desktop.Ask(sock, "sync"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the pass asked for", func() bool { _, ok := w.there()["new.txt"]; return ok })
}
