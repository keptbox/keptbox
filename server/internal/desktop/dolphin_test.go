package desktop_test

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

// Dolphin's plugins, built by tools/dolphin.sh, against the program's real socket, loaded as Dolphin loads
// them. The marks (K1816): asked for files as Dolphin asks, they mark them, mark them again when they
// change, come off when the program ends and come back when it is there again. The menu (K1817): only in a
// kept folder, saying what the file is, each item doing what it says.
//
// KEPT_DOLPHIN_PROBE is a shell command that starts the probe with the plugin, the runtime folder in
// $KEPT_RUN (tools/dolphin.sh sets it). Without it the test is skipped: the gate has no KDE to build it.
func TestDolphinsPlugin(t *testing.T) {
	probe := os.Getenv("KEPT_DOLPHIN_PROBE")
	if probe == "" {
		t.Skip("KEPT_DOLPHIN_PROBE is not set: tools/dolphin.sh runs this")
	}
	w := newWorld(t)
	// The kept folder and the socket where the probe, on the machine itself, can reach them: under the home
	// folder (the menu looks at the file, as Dolphin does).
	home, _ := os.UserHomeDir()
	run, err := os.MkdirTemp(filepath.Join(home, ".cache"), "keptbox-probe-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(run)
	w.local = filepath.Join(run, "KeptBox")
	os.Mkdir(w.local, 0o700)
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	w.write("a.txt", "kept")
	w.write("docs/b.txt", "kept")
	w.write("odd/bad name ", "cannot be kept")
	c.Choose(w.local, w.synced.ID, "Laptop")
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	go c.Run(ctx)
	at := func(rel string) string { return filepath.Join(w.local, filepath.FromSlash(rel)) }
	eventually(t, "the first pass", func() bool { return c.Mark(at("a.txt")) == desktop.MarkKept })

	sock := filepath.Join(run, "keptbox", "desktop.sock")
	serve := func() context.CancelFunc {
		sctx, stop := context.WithCancel(ctx)
		l, err := desktop.Listen(sock)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() { c.Serve(sctx, l); close(done) }()
		return func() { stop(); <-done }
	}
	stopServing := serve()

	cmd := exec.Command("sh", "-c", probe)
	cmd.Env = append(os.Environ(), "KEPT_RUN="+run)
	cmd.Stderr = os.Stderr
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		fmt.Fprintln(in, "quit")
		in.Close()
		cmd.Wait()
	}()
	said := make(chan [3]string, 1024)
	go func() {
		lines := bufio.NewScanner(out)
		for lines.Scan() {
			f := strings.SplitN(lines.Text(), "\t", 3)
			if len(f) == 3 {
				said <- [3]string{f[0], f[1], f[2]}
			}
		}
		close(said)
	}()
	// now asks for p once, as Dolphin does when it draws it: what the plugin answers at once.
	now := func(p string) string {
		t.Helper()
		fmt.Fprintln(in, p)
		for {
			select {
			case l, ok := <-said:
				if !ok {
					t.Fatal("the probe ended")
				}
				if l[0] == "now" && l[1] == p {
					return l[2]
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("the probe said nothing of %s", p)
			}
		}
	}
	// shows asks for p until the plugin answers want at once: the first time it asks the program.
	shows := func(p, want string) {
		t.Helper()
		for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			if now(p) == want {
				return
			}
		}
		t.Fatalf("%s is never shown with %q", p, want)
	}
	// toldOf waits for the plugin to tell Dolphin that p is now drawn with want.
	toldOf := func(p, want string) {
		t.Helper()
		for {
			select {
			case l, ok := <-said:
				if !ok {
					t.Fatal("the probe ended")
				}
				if l[0] == "changed" && l[1] == p && l[2] == want {
					return
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("Dolphin is never told %s is %q", p, want)
			}
		}
	}

	shows(at("a.txt"), "emblem-success")
	shows(at("docs"), "emblem-success")
	shows(w.local, "emblem-error") // it holds a name that cannot be kept
	shows(at("odd/bad name "), "emblem-error")
	shows(filepath.Dir(w.local), "") // outside: asked of nobody
	shows("/etc/hostname", "")

	// The menu, as the right click opens it.
	menu := func(p string) string {
		t.Helper()
		fmt.Fprintln(in, "menu "+p)
		for {
			select {
			case l := <-said:
				if l[0] == "menu" && l[1] == p {
					return l[2]
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("no menu for %s", p)
			}
		}
	}
	press := func(p string, n int) {
		t.Helper()
		fmt.Fprintf(in, "press %s %d\n", p, n)
		for {
			select {
			case l := <-said:
				if l[0] == "pressed" && l[1] == p {
					return
				}
			case <-time.After(15 * time.Second):
				t.Fatalf("%s's item %d never pressed", p, n)
			}
		}
	}
	for p, want := range map[string]string{
		at("a.txt"):           "Kept on the server (off)|Open on the web|Share…|Version history…|Sync now",
		at("docs"):            "Kept on the server (off)|Open on the web|Share…|Sync now",
		w.local:               "Cannot be kept: a link, or a name the server refuses (off)|Open on the web|Sync now",
		at("odd/bad name "):   "Cannot be kept: a link, or a name the server refuses (off)|Open on the web (off)|Share… (off)|Version history… (off)|Sync now",
		filepath.Dir(w.local): "",
		"/etc/hostname":       "",
	} {
		if got := menu(p); got != want {
			t.Errorf("the menu of %s is %q, not %q", p, got, want)
		}
	}
	opened := make(chan string, 4)
	c.OpenURL = func(u string) { opened <- u }
	press(at("docs/b.txt"), 2) // Share…
	docs, _ := child(w, w.synced.ID, "docs")
	b, _ := child(w, docs.ID, "b.txt")
	select {
	case u := <-opened:
		if u != w.url+"/folder/"+docs.ID+"?do=share&show="+b.ID {
			t.Fatalf("Share… opened %s", u)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("Share… opened nothing")
	}

	// Changed here while paused: Dolphin told, without asking again.
	c.Pause(true)
	w.write("a.txt", "changed while paused")
	toldOf(at("a.txt"), "emblem-pause")
	shows(at("a.txt"), "emblem-pause")
	if got := menu(at("a.txt")); got != "Waiting: the sync is paused (off)|Open on the web (off)|Share… (off)|Version history… (off)|Sync now" {
		t.Errorf("paused, the menu is %q", got)
	}
	c.Pause(false)
	toldOf(at("a.txt"), "emblem-success")

	// The program gone: the marks come off. Back: they come back.
	stopServing()
	toldOf(at("a.txt"), "")
	shows(at("a.txt"), "")
	if got := menu(at("a.txt")); got != "" {
		t.Errorf("with no program, a menu: %q", got)
	}
	stopServing = serve()
	defer stopServing()
	shows(at("a.txt"), "emblem-success")
}

// A kept folder with a file in each state, served for KEPT_DOLPHIN_LOOK (a shell command, run with the
// folder in $KEPT_FOLDER and the runtime folder in $KEPT_RUN): tools/dolphin.sh --look draws Dolphin with it.
func TestDolphinLook(t *testing.T) {
	look := os.Getenv("KEPT_DOLPHIN_LOOK")
	if look == "" {
		t.Skip("KEPT_DOLPHIN_LOOK is not set: tools/dolphin.sh --look runs this")
	}
	w := newWorld(t)
	home, _ := os.UserHomeDir()
	base, err := os.MkdirTemp(filepath.Join(home, ".cache"), "keptbox-look-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(base)
	local, run := filepath.Join(base, "KeptBox"), filepath.Join(base, "run")
	os.Mkdir(local, 0o755)
	os.Mkdir(run, 0o700)
	put := func(rel, content string) {
		p := filepath.Join(local, filepath.FromSlash(rel))
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put("Documents/Thesis.odt", "kept")
	put("Documents/Budget.ods", "kept")
	put("Photos/Holiday.jpg", "kept")
	put("Notes.txt", "kept")
	put("Report.pdf", "kept")
	put("Report (conflict, laptop, 2026-12-05 14.05).pdf", "the other one")
	c, _ := desktop.Open(filepath.Join(t.TempDir(), "desktop.json"))
	c.SignIn(w.ctx, w.url, "alice", "correct horse battery", "")
	c.Choose(local, w.synced.ID, "Laptop")
	c.Interval = time.Hour
	ctx, cancel := context.WithCancel(w.ctx)
	defer cancel()
	runCtx, stopRun := context.WithCancel(ctx)
	go c.Run(runCtx)
	eventually(t, "the first pass", func() bool { return c.Mark(filepath.Join(local, "Notes.txt")) == desktop.MarkKept })
	stopRun() // what comes now is not sent: going
	time.Sleep(200 * time.Millisecond)
	put("Draft.txt", "not sent yet")
	put("Photos/New.jpg", "not sent yet")
	os.Symlink("/etc/hostname", filepath.Join(local, "A link"))
	l, err := desktop.Listen(filepath.Join(run, "keptbox", "desktop.sock"))
	if err != nil {
		t.Fatal(err)
	}
	go c.Serve(ctx, l)
	cmd := exec.Command("sh", "-c", look)
	cmd.Env = append(os.Environ(), "KEPT_FOLDER="+local, "KEPT_RUN="+run)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
