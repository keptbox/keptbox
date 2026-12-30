package api_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/api"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"

	"github.com/keptbox/keptbox/server/internal/backup"
)

const adminPassword = "correct horse battery"

type disksFixture struct {
	admin *client
	root  string // the allowed root
	data  string
}

// A server whose allowed root holds a folder of photos, with secrets beside it.
func newDisks(t *testing.T) disksFixture {
	t.Helper()
	base := t.TempDir()
	root := filepath.Join(base, "mnt")
	if err := os.MkdirAll(filepath.Join(root, "d", "Photos"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(root, "d", "Photos", "a.txt"), []byte("on the disk"), 0o644)
	os.MkdirAll(filepath.Join(base, "secret"), 0o755)
	os.WriteFile(filepath.Join(base, "secret", "key"), []byte("not for you"), 0o600)
	os.Symlink(filepath.Join(base, "secret"), filepath.Join(root, "d", "way-out"))
	var data string
	srv := newServerWith(t, func(c *config.Config) {
		c.DiskRoots = []string{root}
		data = c.DataDir
	})
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	return disksFixture{admin, root, data}
}

func (f disksFixture) adminID(t *testing.T) string {
	t.Helper()
	var me struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/me", ""), 200).json(&me)
	return me.User.ID
}

func addDisk(user, name, path, password string) string {
	b, _ := json.Marshal(map[string]string{"user_id": user, "name": name, "path": path, "password": password})
	return string(b)
}

func TestAttachingADiskInTheWebApp(t *testing.T) {
	f := newDisks(t)
	id := f.adminID(t)
	photos := filepath.Join(f.root, "d", "Photos")

	var folders struct {
		Items []struct {
			Path string `json:"path"`
			Name string `json:"name"`
		} `json:"items"`
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/admin/folders", ""), 200).json(&folders)
	if len(folders.Items) != 1 {
		t.Fatalf("roots: %+v", folders)
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/admin/folders?path="+filepath.Join(f.root, "d"), ""), 200).json(&folders)
	if len(folders.Items) != 1 || folders.Items[0].Name != "Photos" {
		t.Fatalf("a link leading out must not be offered: %+v", folders)
	}

	var disk struct {
		ID string `json:"id"`
	}
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, "Old photos", photos, adminPassword)), 201).json(&disk)

	// It appears as a folder, by itself, and can be read.
	var items struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	deadline := time.Now().Add(5 * time.Second)
	var me struct {
		RootID string `json:"root_id"`
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/me", ""), 200).json(&me)
	for {
		f.admin.expect(f.admin.do("GET", "/api/v1/nodes/"+me.RootID+"/children", ""), 200).json(&items)
		if len(items.Items) == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(items.Items) != 1 || items.Items[0].Name != "Old photos" {
		t.Fatalf("not listed: %+v", items)
	}
	folder := items.Items[0].ID
	for {
		f.admin.expect(f.admin.do("GET", "/api/v1/nodes/"+folder+"/children", ""), 200).json(&items)
		if len(items.Items) == 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if len(items.Items) != 1 {
		t.Fatalf("empty: %+v", items)
	}
	if got := string(f.admin.expect(f.admin.do("GET", "/api/v1/nodes/"+items.Items[0].ID+"/content", ""), 200).body); got != "on the disk" {
		t.Fatalf("content: %q", got)
	}
	user, secret, _ := f.admin.appPassword("player")
	d, inDav := davClient{t, f.admin.url, user, secret}, "/Old%20photos/"+items.Items[0].Name
	d.expect(200, "GET", inDav, "")
	// Unplugged, the file is away and not gone: "not found" is what a program that keeps a copy deletes it for.
	if err := os.Rename(photos, photos+"-away"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(photos, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := string(f.admin.expect(f.admin.do("GET", "/api/v1/nodes/"+items.Items[0].ID+"/content", ""), 409).body); !strings.Contains(got, `"disk_away"`) {
		t.Errorf("on a disk that is away: %s", got)
	}
	d.expect(503, "GET", inDav, "")
	if err := errors.Join(os.Remove(photos), os.Rename(photos+"-away", photos)); err != nil {
		t.Fatal(err)
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/nodes/"+items.Items[0].ID+"/content", ""), 200)

	// Read-only, like one from the settings.
	f.admin.expect(f.admin.do("DELETE", "/api/v1/nodes/"+items.Items[0].ID, "", "If-Match", `"1"`), 403)

	// Taking it away forgets it, and the disk is as it was.
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks/"+disk.ID+"/remove", `{"password":"wrong"}`), 403)
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks/"+disk.ID+"/remove", fmt.Sprintf(`{"password":%q}`, adminPassword)), 204)
	time.Sleep(200 * time.Millisecond)
	if b, err := os.ReadFile(filepath.Join(photos, "a.txt")); err != nil || string(b) != "on the disk" {
		t.Fatalf("the disk changed: %q %v", b, err)
	}
}

func TestAttachingADiskCannotReachWhatItShouldNot(t *testing.T) {
	f := newDisks(t)
	id := f.adminID(t)
	photos := filepath.Join(f.root, "d", "Photos")
	base := filepath.Dir(f.root)

	for _, tc := range []struct {
		name, path string
		status     int
	}{
		{"outside the root", filepath.Join(base, "secret"), 403},
		{"the system", "/etc", 403},
		{"through ..", filepath.Join(f.root, "..", "secret"), 403},
		{"a link leading out", filepath.Join(f.root, "d", "way-out"), 403},
		{"relative", "mnt/d", 403},
		{"nothing there", filepath.Join(f.root, "d", "gone"), 400},
		{"a file", filepath.Join(photos, "a.txt"), 400},
	} {
		f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, "X", tc.path, adminPassword)), tc.status)
		_ = tc.name
	}
	for _, p := range []string{filepath.Join(base, "secret"), "/etc", filepath.Join(f.root, "d", "way-out"), "relative"} {
		f.admin.expect(f.admin.do("GET", "/api/v1/admin/folders?path="+p, ""), 403)
	}
	// Followed from the server's own folder, each step looked at the whole way again: ten seconds of the processor.
	began := time.Now()
	f.admin.expect(f.admin.do("GET", "/api/v1/admin/folders?path="+strings.Repeat("../", 100_000), ""), 403)
	if took := time.Since(began); took > time.Second {
		t.Errorf("a long way up took %v", took)
	}
}

func TestAttachingADiskAsksAndChecks(t *testing.T) {
	f := newDisks(t)
	id := f.adminID(t)
	photos := filepath.Join(f.root, "d", "Photos")
	for _, name := range []string{"", "..", "a/b"} {
		r := f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, name, photos, adminPassword))
		if r.StatusCode < 400 {
			t.Fatalf("name %q: %d", name, r.StatusCode)
		}
	}

	// The password, every time.
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, "X", photos, "wrong")), 403)
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, "X", photos, "")), 403)

	// Only administrators.
	_, bob, _ := f.admin.addUser("bob", "")
	bob.expect(bob.do("GET", "/api/v1/admin/folders", ""), 403)
	bob.expect(bob.do("GET", "/api/v1/admin/storage", ""), 403)
	bob.expect(bob.do("POST", "/api/v1/admin/disks", addDisk(id, "X", photos, "another good password")), 403)
	bob.anon().expect(bob.anon().do("GET", "/api/v1/admin/folders", ""), 401)

	// A name in use would hide the disk or the folder.
	var me struct {
		RootID string `json:"root_id"`
	}
	f.admin.expect(f.admin.do("GET", "/api/v1/me", ""), 200).json(&me)
	f.admin.mkdir(me.RootID, "Taken")
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/disks", addDisk(id, "Taken", photos, adminPassword)), 409)
}

// The data folder, and anything in it, is never a disk. The disk it is on is, whole (the owner, 2026-12-12:
// an archive disk that also holds KeptBox's data); its folder with the data is left out.
func TestTheDataFolderCannotBeAttachedButItsDiskCan(t *testing.T) {
	base := t.TempDir()
	var data string
	srv := newServerWith(t, func(c *config.Config) {
		c.DiskRoots = []string{base}
		c.DataDir = filepath.Join(base, "kept", "data")
		data = c.DataDir
	})
	jar, _ := cookiejar.New(nil)
	admin := &client{t: t, url: srv.URL, c: &http.Client{Jar: jar}}
	admin.setup()
	f := disksFixture{admin, base, data}
	id := f.adminID(t)
	for _, p := range []string{data, filepath.Join(data, "files")} {
		admin.expect(admin.do("POST", "/api/v1/admin/disks", addDisk(id, "X", p, adminPassword)), 400)
	}
	if err := os.WriteFile(filepath.Join(base, "old.txt"), []byte("archived"), 0o640); err != nil {
		t.Fatal(err)
	}
	admin.expect(admin.do("POST", "/api/v1/admin/disks", addDisk(id, "Archive", base, adminPassword)), 201)
	var me struct {
		RootID string `json:"root_id"`
	}
	admin.expect(admin.do("GET", "/api/v1/me", ""), 200).json(&me)
	var items struct {
		Items []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"items"`
	}
	find := func(parent string, want int) {
		deadline := time.Now().Add(5 * time.Second)
		for {
			admin.expect(admin.do("GET", "/api/v1/nodes/"+parent+"/children", ""), 200).json(&items)
			if len(items.Items) >= want || time.Now().After(deadline) {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	find(me.RootID, 1)
	if len(items.Items) != 1 || items.Items[0].Name != "Archive" {
		t.Fatalf("not listed: %+v", items)
	}
	disk := items.Items[0].ID
	find(disk, 1)
	time.Sleep(100 * time.Millisecond) // a second look, for anything listed late
	find(disk, 1)
	if len(items.Items) != 1 || items.Items[0].Name != "old.txt" {
		t.Fatalf("the archive, without the data: %+v", items)
	}
}

func TestBackupPlacesInTheWebApp(t *testing.T) {
	f := newDisks(t)
	// Sign-ins and password checks are limited to a few a minute: one by one here would hit it.
	add := func(body map[string]string) resp {
		body["password"] = adminPassword
		b, _ := json.Marshal(body)
		return f.admin.do("POST", "/api/v1/admin/backup-places", string(b))
	}
	folder := filepath.Join(f.root, "d")
	f.admin.expect(add(map[string]string{"name": "second disk", "path": folder}), 201)
	f.admin.expect(add(map[string]string{"name": "second disk", "path": folder}), 409)
	f.admin.expect(add(map[string]string{"name": "away", "path": filepath.Dir(f.root)}), 403)
	f.admin.expect(add(map[string]string{"name": "cloud", "remote": "gdrive:KeptBox"}), 201)
	for _, bad := range []string{"--config=/etc/passwd:x", "no-colon"} {
		f.admin.expect(add(map[string]string{"name": "bad", "remote": bad}), 400)
	}

	// Users see them at once, and the disk one can be a plain copy.
	var status backup.Status
	shown := func() string {
		f.admin.expect(f.admin.do("GET", "/api/v1/me/backup", ""), 200).json(&status)
		var out []string
		for _, p := range status.Places {
			out = append(out, p.Name+":"+p.Kind)
		}
		return strings.Join(out, ",")
	}
	if got := shown(); got != "second disk:folder,cloud:cloud" {
		t.Fatal(got)
	}

	// In use it says whose backups stop, and only then goes. What is on it stays.
	f.admin.expect(f.admin.do("PUT", "/api/v1/me/backup", `{"target":"second disk","passphrase":""}`), 204)
	pw := fmt.Sprintf(`{"password":%q}`, adminPassword)
	r := f.admin.expect(f.admin.do("POST", "/api/v1/admin/backup-places/second%20disk/remove", pw), 409)
	if !strings.Contains(string(r.body), `"users":["alice"]`) && !strings.Contains(string(r.body), "place_in_use") {
		t.Fatalf("%s", r.body)
	}
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/backup-places/cloud/remove", `{"password":"wrong","force":true}`), 403) // force changes nothing about that
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/backup-places/cloud/remove", pw), 204)
	if got := shown(); got != "second disk:folder" {
		t.Fatal(got)
	}
	f.admin.expect(f.admin.do("POST", "/api/v1/admin/backup-places/second%20disk/remove", fmt.Sprintf(`{"password":%q,"force":true}`, adminPassword)), 204)
	if got := shown(); got != "" {
		t.Fatal(got)
	}
}

func TestGoogleDrivePlacesFromTheWebAppGoAtStart(t *testing.T) {
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	d, err := db.Open(context.Background(), cfg.DBPath())
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := migrate.Run(context.Background(), d, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	for _, p := range [][2]string{{"Google Drive", "rclone:keptbox-gdrive:KeptBox"}, {"Google Drive 2", "rclone:keptbox-gdrive-2:KeptBox"}, {"Other cloud", "rclone:mycloud:KeptBox"}, {"Disk", "folder:/mnt/disk"}} {
		if _, err := d.Exec(`INSERT INTO backup_places (name, spec, created_at) VALUES (?, ?, 0)`, p[0], p[1]); err != nil {
			t.Fatal(err)
		}
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := api.NewBackup(api.Deps{DB: d, Config: cfg, Log: log, Drive: drive.New(d, cfg, log)})
	if got := strings.Join(m.TargetNames(), ","); got != "Other cloud,Disk" {
		t.Fatalf("places: %s", got)
	}
	var n int
	d.QueryRow(`SELECT count(*) FROM backup_places WHERE spec LIKE 'rclone:keptbox-gdrive%'`).Scan(&n)
	if n != 0 {
		t.Fatalf("%d Google Drive places left in the database", n)
	}
}

// A disk and a backup place are never one inside the other, whichever came first: whoever writes to the disk could change the backups.
func TestADiskAndABackupPlaceStayApart(t *testing.T) {
	f := newDisks(t)
	for _, d := range []string{"disk/inside", "place/inside", "apart"} {
		if err := os.MkdirAll(filepath.Join(f.root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(f.root, "disk"), filepath.Join(f.root, "link")); err != nil {
		t.Fatal(err)
	}
	me := f.adminID(t)
	place := func(name, path string) resp {
		b, _ := json.Marshal(map[string]string{"name": name, "path": filepath.Join(f.root, path), "password": adminPassword})
		return f.admin.do("POST", "/api/v1/admin/backup-places", string(b))
	}
	disk := func(name, path string) resp {
		return f.admin.do("POST", "/api/v1/admin/disks", addDisk(me, name, filepath.Join(f.root, path), adminPassword))
	}
	f.admin.expect(disk("Disk", "disk/inside"), 201)
	f.admin.expect(place("p", "place/inside"), 201)
	for _, p := range []string{"disk/inside", "disk", "link", "link/inside"} {
		if r := place("on "+p, p); r.StatusCode != 409 || !strings.Contains(string(r.body), "overlaps_backup") {
			t.Errorf("a place at %s: %d %s", p, r.StatusCode, r.body)
		}
	}
	for _, p := range []string{"place", "place/inside"} {
		if r := disk("On "+strings.ReplaceAll(p, "/", " "), p); r.StatusCode != 409 || !strings.Contains(string(r.body), "overlaps_backup") {
			t.Errorf("a disk at %s: %d %s", p, r.StatusCode, r.body)
		}
	}
	f.admin.expect(place("fine", "apart"), 201)
}
