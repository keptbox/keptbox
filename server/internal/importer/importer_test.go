package importer

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

// A WebDAV server with a folder, a file in it and one beside it; and an href that tries to leave.
func fakeDAV(t *testing.T, user, pass string) *httptest.Server {
	files := map[string]string{"/dav/a.txt": "alpha", "/dav/sub/b.txt": "beta in a folder", "/secret.txt": "not to be taken"}
	listing := map[string]string{
		"/dav/": `<d:response><d:href>/dav/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
<d:response><d:href>/dav/a.txt</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>5</d:getcontentlength><d:getlastmodified>Mon, 12 Jan 2026 10:00:00 GMT</d:getlastmodified></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
<d:response><d:href>/dav/sub/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
<d:response><d:href>/secret.txt</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>15</d:getcontentlength></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
<d:response><d:href>http://elsewhere.example/dav/x.txt</d:href><d:propstat><d:prop><d:resourcetype/></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
		"/dav/sub/": `<d:response><d:href>/dav/sub/</d:href><d:propstat><d:prop><d:resourcetype><d:collection/></d:resourcetype></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>
<d:response><d:href>/dav/sub/b.txt</d:href><d:propstat><d:prop><d:resourcetype/><d:getcontentlength>16</d:getcontentlength></d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response>`,
	}
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != user || p != pass {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.Method {
		case "PROPFIND":
			body, ok := listing[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.WriteHeader(http.StatusMultiStatus)
			fmt.Fprintf(w, `<?xml version="1.0"?><d:multistatus xmlns:d="DAV:">%s</d:multistatus>`, body)
		case http.MethodGet:
			body, ok := files[r.URL.Path]
			if !ok {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(body))
		}
	}))
}

func setup(t *testing.T) (*Manager, *drive.Drive, string, string) {
	t.Helper()
	ctx := context.Background()
	cfg := config.Config{DataDir: t.TempDir()}
	if err := cfg.EnsureDirs(); err != nil {
		t.Fatal(err)
	}
	database := dbtest.Open(t, cfg.DBPath())
	if _, err := migrate.Run(ctx, database, migrate.Embedded(), cfg.BackupDir()); err != nil {
		t.Fatal(err)
	}
	d := drive.New(database, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	u, err := auth.New(database).Setup(ctx, auth.NewUser{Username: "bea", Email: "bea@example.com", Password: "correct horse battery"},
		func(tx *sql.Tx, u auth.User) error { _, err := d.CreateRoot(ctx, tx, u.ID, u.Username); return err })
	if err != nil {
		t.Fatal(err)
	}
	root, err := d.Root(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.WaitSizes)
	return &Manager{Drive: d, AllowLocal: true}, d, u.ID, root.ID
}

func wait(t *testing.T, m *Manager, user string) *Job {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if j := m.Status(user); j != nil && j.State != "running" {
			return j
		}
	}
	t.Fatal("still running")
	return nil
}

func TestAWebDAVFolderComesOverWithItsFoldersAndDatesAndNothingElse(t *testing.T) {
	srv := fakeDAV(t, "bea", "pw")
	defer srv.Close()
	m, d, user, root := setup(t)
	ctx := context.Background()
	if err := m.WebDAV(ctx, user, root, srv.URL+"/dav", "bea", "wrong"); !errors.Is(err, ErrRefused) {
		t.Fatalf("a wrong password is said at once: %v", err)
	}
	if err := m.WebDAV(ctx, user, root, srv.URL+"/dav", "bea", "pw"); err != nil {
		t.Fatal(err)
	}
	j := wait(t, m, user)
	if j.State != "done" || j.Files != 2 || j.Bytes != 21 || j.Folders != 1 || j.Phase != "files" {
		t.Fatalf("%+v", j)
	}
	top, _ := d.List(ctx, user, j.Folder)
	var names []string
	for _, n := range top {
		names = append(names, n.Name)
		if n.Name == "a.txt" && n.Mtime != time.Date(2026, 1, 12, 10, 0, 0, 0, time.UTC).UnixMilli() {
			t.Fatalf("its date: %d", n.Mtime)
		}
	}
	slices.Sort(names)
	if strings.Join(names, " ") != "a.txt sub" {
		t.Fatalf("only what is below the folder: %v", names)
	}
}

func TestItReachesNeitherThisServerNorTheLinkLocalOnes(t *testing.T) {
	srv := fakeDAV(t, "bea", "pw")
	defer srv.Close()
	m, _, user, root := setup(t)
	m.AllowLocal = false
	if err := m.WebDAV(context.Background(), user, root, srv.URL+"/dav", "bea", "pw"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("127.0.0.1 is this server: %v", err)
	}
	if err := m.WebDAV(context.Background(), user, root, "http://169.254.169.254/latest/", "a", "b"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("link-local: %v", err)
	}
	for _, bad := range []string{"ftp://x/", "x", "http://user:pw@host/"} {
		if err := m.WebDAV(context.Background(), user, root, bad, "a", "b"); !errors.Is(err, ErrBadAddress) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}
