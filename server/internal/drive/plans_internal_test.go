package drive

import (
	"context"
	"fmt"
	"math/rand"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/names"
)

// What is asked for often, or while everything that writes waits, goes by an index: a folder's size used to read every
// file of the server, however small the folder, and so did the way up to an item once SQLite knew its tables' sizes
// (2026-12-25). The very statements are listened to and SQLite says how it would go about each.
func TestNothingCommonReadsEveryFile(t *testing.T) {
	l := newLibrary(t)
	if db.DialectOf(l.d.db) != db.SQLite {
		t.Skip("how SQLite goes about it")
	}
	photos := l.add("alice", "alice-root", "dir", "Photos", 0, 5, nil)
	trip := l.add("alice", photos, "dir", "Trip", 0, 5, nil)
	var last string
	for i := range 60 {
		last = l.add("alice", trip, "file", fmt.Sprintf("p%d.jpg", i), int64(i), int64(i), "image/jpeg")
	}
	gone := l.add("alice", photos, "dir", "Gone", 0, 5, nil)
	l.add("alice", gone, "file", "g.jpg", 5, 5, "image/jpeg")
	l.exec(`UPDATE nodes SET trashed_at = 7 WHERE id = ?`, gone)
	l.exec(`INSERT INTO shared_folders (node_id, user_id, created_at) VALUES (?, 'bob', 1)`, photos)
	l.exec(`INSERT INTO node_versions (id, node_id, rev, size, content_hash, created_at) VALUES ('v1', ?, 1, 1, 'abcd', 1)`, last)
	common := []struct {
		name string
		do   func() error
	}{
		{"the sizes of folders", func() error { _, err := l.d.FolderSizes(l.ctx, "alice", []string{photos, trip}); return err }},
		{"the way up to an item", func() error { _, err := l.d.Path(l.ctx, "alice", last); return err }},
		{"whether a folder is shared", func() error { _, _, _, _, err := l.d.SharedScopeRole(l.ctx, "bob", last); return err }},
		{"what I share", func() error { _, err := l.d.SharedByMe(l.ctx, "alice"); return err }},
		{"what a stored content is for", func() error { l.d.removeUnreferenced(l.ctx, []string{"abcd"}); return nil }},
		{"what a person has on a disk", func() error { _, err := l.d.diskUsed(l.ctx, trip, "alice"); return err }},
	}
	for _, known := range []bool{false, true} { // whether SQLite has counted the tables
		if known {
			l.exec(`ANALYZE`)
		}
		for _, c := range common {
			var mu sync.Mutex
			var asked []string
			stop := db.Hear(func(q string) {
				mu.Lock()
				defer mu.Unlock()
				asked = append(asked, q)
			})
			err := c.do()
			stop()
			if err != nil {
				t.Fatalf("%s: %v", c.name, err)
			}
			if len(asked) == 0 {
				t.Fatalf("%s: nothing was asked of the database", c.name)
			}
			for _, q := range asked {
				if table := readsWhole(t, l, q); table != "" {
					t.Errorf("%s (tables counted: %v) reads all of %s:\n%s", c.name, known, table, q)
				}
			}
		}
	}
}

var (
	bigTable = regexp.MustCompile(`\b(nodes|node_versions|photo_facts|change_log)(?: (?:AS )?([a-z_]\w*))?`)
	scanned  = regexp.MustCompile(`^SCAN (\w+)`)
)

// readsWhole is the big table SQLite would go through from end to end for q, or "".
func readsWhole(t *testing.T, l *library, q string) string {
	t.Helper()
	if w := strings.ToUpper(strings.TrimSpace(q)); !strings.HasPrefix(w, "SELECT") && !strings.HasPrefix(w, "WITH") {
		return ""
	}
	rows, err := l.d.db.QueryContext(l.ctx, `EXPLAIN QUERY PLAN `+q, make([]any, strings.Count(q, "?"))...)
	if err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	defer rows.Close()
	names := map[string]string{}
	for _, m := range bigTable.FindAllStringSubmatch(q, -1) {
		names[m[1]] = m[1]
		if m[2] != "" {
			names[m[2]] = m[1]
		}
	}
	for rows.Next() {
		var a, b, c int
		var line string
		if err := rows.Scan(&a, &b, &c, &line); err != nil {
			t.Fatal(err)
		}
		if m := scanned.FindStringSubmatch(line); m != nil && names[m[1]] != "" {
			return names[m[1]]
		}
	}
	return ""
}

// The search answers what going through the whole library by hand does, whatever is asked: names with signs that mean
// something in a pattern, endings in any case, folders in the trash or hidden above an item, several filters at once.
func TestSearchMatchesByHand(t *testing.T) {
	for seed := range int64(12) {
		r := rand.New(rand.NewSource(seed))
		l := newLibrary(t)
		type item struct {
			id, parent, name, kind, mime string
			size, mtime                  int64
			trashed, hidden              bool // it, or a folder above it
		}
		items := []item{}
		folders := []item{{id: "alice-root"}}
		words := []string{"beach", "Beach", "100%", "a_b", "a.b", "İzin", "ızgara", "straße", ".note", "übung", `back\slash`, "x"}
		ends := []string{".jpg", ".JPG", ".pdf", ".Pdf", ".mp3", "", ".", ".tar.gz", ".conf", ".ŞŞ", ".%"}
		mimes := []string{"", "image/png", "text/plain", "application/x-thing"}
		for i := range 160 {
			up := folders[r.Intn(len(folders))]
			it := item{parent: up.id, kind: "file", size: int64(r.Intn(2000)), mtime: int64(r.Intn(100)), trashed: up.trashed, hidden: up.hidden}
			it.name = words[r.Intn(len(words))] + fmt.Sprint(i) + ends[r.Intn(len(ends))]
			if r.Intn(8) == 0 {
				it.name = "." + it.name
			}
			it.hidden = it.hidden || strings.HasPrefix(it.name, ".")
			if r.Intn(5) == 0 {
				it.kind, it.size = "dir", 0
			}
			var mime any
			if it.mime = mimes[r.Intn(len(mimes))]; it.mime != "" && it.kind == "file" {
				mime = it.mime
			}
			it.id = l.add("alice", it.parent, it.kind, it.name, it.size, it.mtime, mime)
			l.exec(`UPDATE nodes SET name_key = ? WHERE id = ?`, names.Key(it.name), it.id)
			if r.Intn(12) == 0 {
				it.trashed = true
				l.exec(`UPDATE nodes SET trashed_at = 9 WHERE id = ?`, it.id)
			}
			items = append(items, it)
			if it.kind == "dir" {
				folders = append(folders, it)
			}
		}
		l.add("bob", "bob-root", "file", "beach of bob.jpg", 1999, 99, nil)
		for range 60 {
			q := SearchQuery{NoHidden: r.Intn(3) == 0}
			if r.Intn(3) > 0 {
				q.Q = []string{"beach", "BEACH", "%", "_", "\\", ".", "izin", "ız", "strasse", "ÜB", "1", "a.b", "zzz"}[r.Intn(13)]
			}
			if r.Intn(3) == 0 {
				q.Category = append([]string{SearchFolders}, Categories...)[r.Intn(len(Categories)+1)]
			}
			if r.Intn(3) == 0 {
				q.Ext = [][]string{{"jpg"}, {".PDF", "mp3"}, {" gz "}, {"şş"}, {"%"}, {"nope"}}[r.Intn(6)]
			}
			if r.Intn(4) == 0 {
				q.MinSize = int64(r.Intn(2000))
			}
			if r.Intn(4) == 0 {
				q.ModifiedSince = int64(r.Intn(100))
			}
			if q.Q == "" && !q.Filtered() {
				continue
			}
			var want []string
			for _, it := range items {
				ext := ""
				if i := strings.LastIndex(it.name, "."); i >= 0 {
					ext = strings.ToLower(it.name[i+1:])
				}
				files := q.Category != "" && q.Category != SearchFolders || len(q.Ext) > 0 || q.MinSize > 0
				switch {
				case it.trashed, q.NoHidden && it.hidden:
				case !strings.Contains(names.Key(it.name), names.Key(q.Q)):
				case q.Category == SearchFolders && it.kind != "dir", files && it.kind != "file":
				case files && q.Category != "" && q.Category != SearchFolders && Category(it.mime, it.name) != q.Category:
				case len(q.Ext) > 0 && !slices.ContainsFunc(q.Ext, func(x string) bool { return strings.ToLower(strings.TrimPrefix(strings.TrimSpace(x), ".")) == ext }):
				case it.size < q.MinSize, it.mtime < q.ModifiedSince:
				default:
					want = append(want, it.id)
				}
			}
			for _, limit := range []int{500, 3} {
				found, err := l.d.SearchWith(l.ctx, "alice", q, limit)
				if err != nil {
					t.Fatalf("seed %d, %+v: %v", seed, q, err)
				}
				var got []string
				for i, n := range found {
					got = append(got, n.ID)
					if i > 0 && found[i-1].Kind > n.Kind {
						t.Fatalf("seed %d, %+v: a file before a folder", seed, q)
					}
				}
				if limit == 500 {
					slices.Sort(got)
					slices.Sort(want)
					if !slices.Equal(got, want) {
						t.Fatalf("seed %d, %+v:\nfound   %v\nby hand %v", seed, q, got, want)
					}
				} else if len(got) != min(limit, len(want)) {
					t.Fatalf("seed %d, %+v: %d found with room for %d, by hand %d", seed, q, len(got), limit, len(want))
				}
			}
		}
	}
}

// A search nothing passes, in a big library, asks the database once: it went through it 25 times, sorted each time.
func TestASearchThatFindsNothingAsksOnce(t *testing.T) {
	l := newLibrary(t)
	if db.DialectOf(l.d.db) != db.SQLite {
		t.Skip("told of SQLite's connection only")
	}
	folder := l.add("alice", "alice-root", "dir", "Many", 0, 5, nil)
	l.exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, mtime, created_at)
		WITH RECURSIVE i(n) AS (SELECT 1 UNION ALL SELECT n + 1 FROM i WHERE n < 9000)
		SELECT 'm' || n, 'alice', ?, 'f' || n || '.bin', 'f' || n || '.bin', 'file', 5, 5, 5 FROM i`, folder)
	asked := 0
	var mu sync.Mutex
	stop := db.Hear(func(string) { mu.Lock(); asked++; mu.Unlock() })
	defer stop()
	ctx, cancel := context.WithTimeout(l.ctx, 30*time.Second)
	defer cancel()
	found, err := l.d.SearchWith(ctx, "alice", SearchQuery{Ext: []string{"pdf"}}, 50)
	if err != nil || len(found) != 0 || asked != 1 {
		t.Fatalf("found %d, asked %d times: %v", len(found), asked, err)
	}
}
