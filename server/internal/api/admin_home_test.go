package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/config"
)

// The main disk (ADR 0054): folders in the home folder of the server's user, and nothing hidden there.

type homeFixture struct {
	*client
	home, root string
}

func newHome(t *testing.T) homeFixture {
	t.Helper()
	base := t.TempDir()
	home, root := filepath.Join(base, "home"), filepath.Join(base, "mnt")
	for _, p := range []string{filepath.Join(home, ".ssh", "keys"), filepath.Join(home, "Films"), filepath.Join(home, "Empty"), filepath.Join(home, "Work", ".git"), root, filepath.Join(base, "secret")} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	os.WriteFile(filepath.Join(home, "Films", "a.txt"), []byte("a film"), 0o644)
	os.Symlink(filepath.Join(home, ".ssh"), filepath.Join(home, "way-in"))
	os.Symlink(filepath.Join(base, "secret"), filepath.Join(home, "way-out"))
	t.Setenv("HOME", home)
	srv := newServerWith(t, func(c *config.Config) { c.DiskRoots = []string{root, "~"} })
	jar, _ := cookiejar.New(nil)
	c := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	c.setup()
	return homeFixture{c, home, root}
}

type folderList struct {
	Items []struct {
		Path string `json:"path"`
		Name string `json:"name"`
		Kind string `json:"kind"`
	} `json:"items"`
	Here *struct {
		Choose bool   `json:"choose"`
		Why    string `json:"why"`
		Write  bool   `json:"write"`
	} `json:"here"`
}

func (f homeFixture) look(path string, status int) folderList {
	f.t.Helper()
	var l folderList
	r := f.expect(f.do("GET", "/api/v1/admin/folders?path="+url.QueryEscape(path), ""), status)
	if status == 200 {
		r.json(&l)
	}
	return l
}

func (f homeFixture) attach(more map[string]any) resp {
	in := map[string]any{"name": "X", "layout": "shared", "password": adminPassword}
	var me struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	f.expect(f.do("GET", "/api/v1/me", ""), 200).json(&me)
	in["people"] = []map[string]any{{"user_id": me.User.ID, "write": true}}
	for k, v := range more {
		in[k] = v
	}
	b, _ := json.Marshal(in)
	return f.do("POST", "/api/v1/admin/disks", string(b))
}

func TestTheMainDiskIsOfferedWithoutWhatIsHiddenThere(t *testing.T) {
	f := newHome(t)
	start := f.look("", 200)
	if len(start.Items) == 0 || start.Items[0].Kind != "main" || start.Items[0].Path != f.home || start.Here != nil {
		t.Fatalf("the main disk is not first: %+v", start)
	}
	in := f.look(f.home, 200)
	var got []string
	for _, i := range in.Items {
		got = append(got, i.Name)
	}
	if len(got) != 3 || got[0] != "Empty" || got[1] != "Films" || got[2] != "Work" {
		t.Fatalf("in the home folder: %v", got)
	}
	if in.Here == nil || in.Here.Choose || in.Here.Why == "" || !in.Here.Write {
		t.Fatalf("the home folder itself is not for choosing, a new folder in it is: %+v", in.Here)
	}
	if h := f.look(filepath.Join(f.home, "Films"), 200).Here; h == nil || !h.Choose || !h.Write {
		t.Fatalf("a folder in it: %+v", h)
	}
	for _, p := range []string{filepath.Join(f.home, ".ssh"), filepath.Join(f.home, ".ssh", "keys"), filepath.Join(f.home, "way-in"), filepath.Join(f.home, "way-out"), filepath.Join(f.home, "Work", ".git"), filepath.Dir(f.home), "/etc", "/"} {
		f.look(p, 403)
	}
}

func TestWhatCannotBeAttachedOnTheMainDisk(t *testing.T) {
	f := newHome(t)
	for _, tc := range []struct {
		path, folder string
		status       int
	}{
		{f.home, "", 400},
		{filepath.Join(f.home, ".ssh"), "", 403},
		{filepath.Join(f.home, "way-in"), "", 403},
		{filepath.Join(f.home, ".ssh"), "New", 403},
		{f.home, ".hidden", 400},
		{f.home, "../out", 400},
	} {
		if r := f.attach(map[string]any{"path": tc.path, "new_folder": tc.folder}); r.StatusCode != tc.status {
			t.Errorf("%s + %q: %d, want %d: %s", tc.path, tc.folder, r.StatusCode, tc.status, r.body)
		}
	}
	for _, p := range []string{filepath.Join(f.home, ".ssh", "New"), filepath.Join(f.home, ".hidden"), filepath.Join(filepath.Dir(f.home), "out")} {
		if _, err := os.Lstat(p); err == nil {
			t.Errorf("%s was made", p)
		}
	}
}

func TestAFolderIsMadeForANewDisk(t *testing.T) {
	f := newHome(t)
	films := filepath.Join(f.home, "New films")
	// Not without the password.
	f.expect(f.attach(map[string]any{"path": f.home, "new_folder": "New films", "password": "wrong"}), 403)
	if _, err := os.Lstat(films); err == nil {
		t.Fatal("made without the password")
	}
	var disk struct {
		Path   string `json:"path"`
		Online bool   `json:"online"`
	}
	f.expect(f.attach(map[string]any{"path": f.home, "new_folder": "New films", "name": "Films here"}), 201).json(&disk)
	if disk.Path != films || !disk.Online {
		t.Fatalf("empty, and there all the same: %+v", disk)
	}
	// It takes files at once.
	var mine struct {
		Items []struct {
			NodeID string `json:"node_id"`
			Online bool   `json:"online"`
		} `json:"items"`
	}
	for end := time.Now().Add(5 * time.Second); len(mine.Items) == 0 || mine.Items[0].NodeID == ""; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not among the disks: %+v", mine)
		}
		f.expect(f.do("GET", "/api/v1/me/disks", ""), 200).json(&mine)
	}
	f.mkdir(mine.Items[0].NodeID, "First")
	if _, err := os.Stat(filepath.Join(films, "First")); err != nil {
		t.Fatal(err)
	}
	// One that is there already is said to be, and left as it is.
	f.expect(f.attach(map[string]any{"path": f.home, "new_folder": "Films"}), 409)
	// What it was made for failing takes it away again: the disk's name is taken.
	f.expect(f.attach(map[string]any{"path": f.home, "new_folder": "Again", "name": "Films here"}), 409)
	if _, err := os.Lstat(filepath.Join(f.home, "Again")); err == nil {
		t.Fatal("the folder stayed")
	}
}

func TestAnEmptyFolderOfTheMainDiskIsThere(t *testing.T) {
	f := newHome(t)
	var disk struct {
		Online bool `json:"online"`
	}
	f.expect(f.attach(map[string]any{"path": filepath.Join(f.home, "Empty"), "name": "A folder each", "layout": "each"}), 201).json(&disk)
	if !disk.Online {
		t.Fatal("counts as away")
	}
}

func TestAFolderIsMadeForABackupPlace(t *testing.T) {
	f := newHome(t)
	add := func(name, folder string) resp {
		b, _ := json.Marshal(map[string]string{"name": name, "path": f.root, "new_folder": folder, "password": adminPassword})
		return f.do("POST", "/api/v1/admin/backup-places", string(b))
	}
	var place struct {
		Spec string `json:"spec"`
	}
	f.expect(add("second copy", "Backups"), 201).json(&place)
	if place.Spec != filepath.Join(f.root, "Backups") {
		t.Fatalf("%+v", place)
	}
	f.expect(add("second copy", "More"), 409) // the name is taken
	if _, err := os.Lstat(filepath.Join(f.root, "More")); err == nil {
		t.Fatal("the folder stayed")
	}
	// A disk's new folder may not be inside a backup place, and is not left there.
	f.expect(f.attach(map[string]any{"path": place.Spec, "new_folder": "Disk"}), 409)
	if _, err := os.Lstat(filepath.Join(place.Spec, "Disk")); err == nil {
		t.Fatal("the folder stayed in the backup")
	}
}

func TestAFolderThatMayNotBeWrittenSaysSo(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root writes everywhere")
	}
	f := newHome(t)
	if err := os.Chmod(f.root, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(f.root, 0o755) })
	if h := f.look(f.root, 200).Here; h == nil || h.Write {
		t.Fatalf("%+v", h)
	}
	f.expect(f.attach(map[string]any{"path": f.root, "new_folder": "New"}), 403)
}
