package drive

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand"
	"slices"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/db/dbtest"
	"github.com/keptbox/keptbox/server/internal/migrate"
)

type library struct {
	t   *testing.T
	d   *Drive
	ctx context.Context
	n   int
}

func newLibrary(t *testing.T) *library {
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
	l := &library{t: t, d: New(database, cfg, slog.New(slog.NewTextHandler(io.Discard, nil))), ctx: ctx}
	for _, u := range []string{"alice", "bob"} {
		l.exec(`INSERT INTO users (id, username, email, display_name, password_hash, created_at, updated_at) VALUES (?, ?, ?, ?, 'x', 0, 0)`, u, u, u+"@example.com", u)
		l.exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, mtime, created_at) VALUES (?, ?, NULL, '', '', 'dir', 0, 0)`, u+"-root", u)
	}
	return l
}

func (l *library) exec(q string, args ...any) {
	l.t.Helper()
	if _, err := l.d.db.ExecContext(l.ctx, q, args...); err != nil {
		l.t.Fatalf("%s: %v", q, err)
	}
}

func (l *library) add(owner, parent, kind, name string, size, mtime int64, mime any) string {
	l.t.Helper()
	l.n++
	id := fmt.Sprintf("n%06d", (l.n*7919)%1000000) // the IDs go in no order
	l.exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, mime, mtime, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, owner, parent, name, strings.ToLower(name)+id, kind, size, mime, mtime, l.n)
	return id
}

// The database works out a file's kind as Category does: every ending, in capitals too, and what has none.
func TestCategoryColumn(t *testing.T) {
	l := newLibrary(t)
	var names []string
	for _, c := range Categories {
		for ext := range categoryByExt[c] {
			names = append(names, "a."+ext, "B.tar."+strings.ToUpper(ext), "."+ext, ext, ext+".", "a."+ext+"x", "a."+ext+" ", "ü ş."+ext)
		}
	}
	names = append(names, "a", "a.", "..", "...jpg", "a.b.c", "no ending", "jpg.", "archive.zip.part", "%.%", "x.İ")
	mimes := []any{nil, "", "image/x-raw", "video/mp4", "audio/ogg", "text/plain", "application/pdf", "application/zip", "application/pdfx", "IMAGE/png", "imag"}
	type file struct {
		name string
		mime any
	}
	want := map[string]file{}
	var rowsOf []string
	var args []any
	store := func() { // many in one statement: one by one they took half a minute with the race detector
		if len(rowsOf) > 0 {
			l.exec(`INSERT INTO nodes (id, owner_id, parent_id, name, name_key, kind, size, mime, mtime, created_at) VALUES `+strings.Join(rowsOf, ", "), args...)
		}
		rowsOf, args = nil, nil
	}
	for i, name := range names {
		for j, m := range mimes {
			if j > 2 && i%7 != j%7 && i < len(names)-10 {
				continue // each ending with some, the odd names with all
			}
			l.n++
			id := fmt.Sprintf("n%06d", l.n)
			want[id] = file{name, m}
			rowsOf, args = append(rowsOf, `(?, 'alice', 'alice-root', ?, ?, 'file', 1, ?, 1, 1)`), append(args, id, name, id, m)
			if len(rowsOf) == 100 {
				store()
			}
		}
	}
	store()
	dir := l.add("alice", "alice-root", "dir", "Photos.jpg", 0, 1, nil)
	rows, err := l.d.db.QueryContext(l.ctx, `SELECT id, COALESCE(category, '-') FROM nodes WHERE parent_id IS NOT NULL`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var id, got string
		if err := rows.Scan(&id, &got); err != nil {
			t.Fatal(err)
		}
		if id == dir {
			if got != "-" {
				t.Errorf("a folder is of kind %q", got)
			}
			continue
		}
		seen++
		f := want[id]
		m, _ := f.mime.(string)
		if c := Category(m, f.name); got != c {
			t.Errorf("%q (%v): the database says %s, Category %s", f.name, f.mime, got, c)
		}
	}
	if seen != len(want) {
		t.Fatalf("%d of %d", seen, len(want))
	}
}

// Every list, in every order and in parts, is what one gets by going through all the files by hand: with
// folders in the trash, left out, kept to and shared, the vault, and many files alike in date, size and name.
func TestListsAreWhatGoingThroughAllGives(t *testing.T) {
	seeds := 6
	if testing.Short() {
		seeds = 2
	}
	least, most := leastRead, mostRead
	defer func() { leastRead, mostRead = least, most }()
	// Those of a group side by side: the size of the parts is the same for all of them.
	for group, size := range [][2]int{{2, 3}, {least, most}} { // first many parts, their edges among files alike
		leastRead, mostRead = size[0], size[1]
		t.Run(fmt.Sprintf("parts of %d", size[0]), func(t *testing.T) {
			for seed := group; seed < seeds; seed += 2 {
				t.Run(fmt.Sprintf("library %d", seed), func(t *testing.T) {
					t.Parallel()
					compareLists(t, seed)
				})
			}
		})
	}
}

func compareLists(t *testing.T, seed int) {
	r := rand.New(rand.NewSource(int64(seed)))
	l := newLibrary(t)
	type node struct {
		id, owner, parent, name string
		dir, trashed, vault     bool
		size, mtime, shown      int64
		category                string
	}
	nodes := map[string]*node{}
	folders := map[string][]string{}
	for _, u := range []string{"alice", "bob"} {
		nodes[u+"-root"] = &node{id: u + "-root", owner: u, dir: true}
		folders[u] = []string{u + "-root"}
		for i := range 14 {
			parent := folders[u][r.Intn(len(folders[u]))]
			n := &node{owner: u, parent: parent, name: fmt.Sprintf("Folder %d", i), dir: true}
			n.id = l.add(u, parent, "dir", n.name, 0, 1, nil)
			if r.Intn(7) == 0 {
				n.trashed = true
				l.exec(`UPDATE nodes SET trashed_at = 5 WHERE id = ?`, n.id)
			}
			nodes[n.id] = n
			folders[u] = append(folders[u], n.id)
		}
		endings := []string{"jpg", "mp4", "mp3", "pdf", "zip", "bin", "JPG", "png"}
		for range 160 {
			parent := folders[u][r.Intn(len(folders[u]))]
			n := &node{owner: u, parent: parent, size: int64(r.Intn(6)), mtime: int64(1000 + r.Intn(8))}
			n.name = fmt.Sprintf("%s %d.%s", []string{"a", "B", "file", "ç"}[r.Intn(4)], r.Intn(12), endings[r.Intn(len(endings))])
			n.id = l.add(u, parent, "file", n.name, n.size, n.mtime, nil)
			n.category, n.shown = Category("", n.name), n.mtime
			switch r.Intn(6) {
			case 0: // read at this revision
				n.shown = int64(900 + r.Intn(200))
				l.exec(`UPDATE nodes SET facts_rev = rev, taken_at = ? WHERE id = ?`, n.shown, n.id)
			case 1: // read, and changed since
				l.exec(`UPDATE nodes SET facts_rev = rev, taken_at = 5, rev = rev + 1 WHERE id = ?`, n.id)
			case 2: // read, with no date in it
				l.exec(`UPDATE nodes SET facts_rev = rev WHERE id = ?`, n.id)
			}
			if r.Intn(12) == 0 {
				n.trashed = true
				l.exec(`UPDATE nodes SET trashed_at = 6 WHERE id = ?`, n.id)
			}
			if r.Intn(20) == 0 {
				n.vault = true
				l.exec(`INSERT INTO vault_items (node_id, meta, created_at) VALUES (?, 'x', 0)`, n.id)
			}
			nodes[n.id] = n
		}
	}
	excluded, included := map[string]bool{}, map[string]bool{} // user, category and folder
	for _, u := range []string{"alice", "bob"} {
		for _, c := range Categories {
			for range r.Intn(3) {
				f := folders[u][1+r.Intn(len(folders[u])-1)]
				excluded[u+c+f] = true
				l.exec(`INSERT INTO type_exclusions (user_id, category, folder_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, u, c, f)
			}
			if r.Intn(3) == 0 {
				f := folders[u][1+r.Intn(len(folders[u])-1)]
				included[u+c], included[u+c+f] = true, true
				l.exec(`INSERT INTO type_inclusions (user_id, category, folder_id) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, u, c, f)
			}
		}
	}
	shared := map[string]bool{} // bob's folders in alice's Photos
	for range 2 {
		f := folders["bob"][1+r.Intn(len(folders["bob"])-1)]
		shared[f] = true
		l.exec(`INSERT INTO shared_folders (node_id, user_id, created_at, in_photos) VALUES (?, 'alice', 0, 1) ON CONFLICT DO NOTHING`, f)
	}
	// By hand: up from the file, a folder at a time.
	shows := func(n *node, category string) bool {
		if n.dir || n.trashed || n.vault || (category != "" && n.category != category) {
			return false
		}
		in := category == "" || !included["alice"+category]
		for f := nodes[n.parent]; ; f = nodes[f.parent] {
			if f.trashed {
				return false
			}
			if (category == CategoryImages || category == CategoryVideos) && shared[f.id] {
				for f.parent != "" { // with one above it in the trash, it is shared with nobody
					if f = nodes[f.parent]; f.trashed {
						return false
					}
				}
				return true
			}
			if f.parent == "" {
				return in && f.owner == "alice"
			}
			if category != "" && excluded["alice"+category+f.id] {
				return false
			}
			in = in || included["alice"+category+f.id]
		}
	}
	for _, category := range append([]string{""}, Categories...) {
		var all []*node
		for _, n := range nodes {
			if shows(n, category) {
				all = append(all, n)
			}
		}
		for _, sort := range []string{"", "date", "oldest", "size", "smallest", "taken", "name", "name-desc", "type", "type-desc"} {
			value := func(n *node) int64 {
				switch sort {
				case "size", "smallest":
					return n.size
				case "taken":
					return n.shown
				}
				return n.mtime
			}
			for _, q := range []BrowseQuery{{}, {MinSize: 3}, {ModifiedUntil: 1004}} {
				q.Category, q.Sort = category, sort
				want := map[string]bool{}
				for _, n := range all {
					if n.size >= q.MinSize && (q.ModifiedUntil == 0 || n.mtime <= q.ModifiedUntil) {
						want[n.id] = true
					}
				}
				var got []string
				for more := true; more; {
					q.Limit, q.Offset = 1+r.Intn(40), len(got)
					var page []Node
					var err error
					if page, more, err = l.d.BrowsePage(l.ctx, "alice", q); err != nil {
						t.Fatal(err)
					}
					if len(page) > q.Limit || (more && len(page) != q.Limit) {
						t.Fatalf("%+v: a page of %d, more %v", q, len(page), more)
					}
					for _, n := range page {
						got = append(got, n.ID)
					}
				}
				seen := map[string]bool{}
				for i, id := range got {
					if seen[id] || !want[id] {
						t.Fatalf("seed %d, %+v: %+v twice or not to be shown", seed, q, nodes[id])
					}
					seen[id] = true
					if i == 0 || byName[sort] {
						continue
					}
					a, b := nodes[got[i-1]], nodes[id]
					if up := sort == "oldest" || sort == "smallest"; value(a) != value(b) && (value(a) < value(b)) != up {
						t.Fatalf("seed %d, %+v: %d before %d", seed, q, value(a), value(b))
					}
				}
				if len(got) != len(want) {
					t.Fatalf("seed %d, %+v: %d files, not %d", seed, q, len(got), len(want))
				}
			}
		}
	}
	// The totals are of the same files, the vault's among them.
	for _, n := range nodes {
		n.vault = false
	}
	report, err := l.d.Report(l.ctx, "alice", 5)
	if err != nil {
		t.Fatal(err)
	}
	folderBytes := map[string]int64{}
	for _, c := range report.Categories {
		var files, bytes int64
		for _, n := range nodes {
			if n.category == c.Category && shows(n, "") {
				files++
				bytes += n.size
				for f := nodes[n.parent]; f.parent != ""; f = nodes[f.parent] {
					folderBytes[f.id] += n.size
				}
			}
		}
		if c.Files != files || c.Bytes != bytes {
			t.Fatalf("seed %d, %s: %+v, by hand %d files of %d bytes", seed, c.Category, c, files, bytes)
		}
	}
	for _, f := range report.LargestFolders {
		if f.Bytes != folderBytes[f.Node.ID] {
			t.Fatalf("seed %d: folder %+v, by hand %d", seed, f, folderBytes[f.Node.ID])
		}
	}
}

// The lists read their part from an index and sort nothing: the point of it all. SQLite says how it would go.
func TestListsAreReadFromAnIndex(t *testing.T) {
	l := newLibrary(t)
	if db.DialectOf(l.d.db) != db.SQLite {
		t.Skip("how SQLite goes about it")
	}
	plan := func(q string, args ...any) string {
		t.Helper()
		rows, err := l.d.db.QueryContext(l.ctx, `EXPLAIN QUERY PLAN `+q, args...)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		var out []string
		for rows.Next() {
			var a, b, c int
			var line string
			if err := rows.Scan(&a, &b, &c, &line); err != nil {
				t.Fatal(err)
			}
			out = append(out, line)
		}
		return strings.Join(out, "\n")
	}
	for sort, o := range browseOrder {
		for _, last := range []*listedFile{nil, {id: "x", name: "y", value: 5}} {
			s := &fileSource{d: l.d, owner: "alice", category: CategoryAudio, q: BrowseQuery{Sort: sort}, part: 100, last: last}
			query, args := s.query()
			index := map[string]string{"mtime": "nodes_by_date", "size": "nodes_by_size", "shown_at": "nodes_by_shown"}[o.column]
			if p := plan(query, args...); !strings.Contains(p, index+" (owner_id=? AND category=?") || strings.Contains(p, "TEMP B-TREE") {
				t.Errorf("%q, after %v:\n%s", sort, last, p)
			}
		}
	}
	tree := treeFor(CategoryAudio) + `SELECT n.id FROM t CROSS JOIN nodes n WHERE n.id = t.id`
	if p := plan(tree, treeArgs("alice", CategoryAudio)...); !strings.Contains(p, "nodes_folders (parent_id=?)") || strings.Contains(p, "SCAN n") {
		t.Errorf("the folders:\n%s", p)
	}
	if p := plan(photosWaiting, ""); !strings.Contains(p, "nodes_facts_waiting") {
		t.Errorf("what waits to be read:\n%s", p)
	}
	if p := plan(previewsWaiting, 50); !strings.Contains(p, "photo_facts_waiting") || strings.Contains(p, "SCAN n") {
		t.Errorf("what waits for a preview:\n%s", p)
	}
	// What lies in a folder in the trash is found from the trash, not from every folder there is.
	if p := plan(previewsWaiting, 50); !strings.Contains(p, "nodes_trashed") || !strings.Contains(p, "nodes_folders (parent_id=?)") {
		t.Errorf("what lies in the trash:\n%s", p)
	}
}

// Names are sorted as before, and files of one name come in one order every time.
func TestNamesAlikeKeepOneOrder(t *testing.T) {
	var list []listedFile
	for i := range 50 {
		list = append(list, listedFile{id: fmt.Sprintf("%02d", i), name: "Same.mp3"})
	}
	for _, how := range []string{"name", "name-desc", "type", "type-desc"} {
		a, b := slices.Clone(list), slices.Clone(list)
		rand.New(rand.NewSource(3)).Shuffle(len(b), func(i, j int) { b[i], b[j] = b[j], b[i] })
		sortByName(a, how)
		sortByName(b, how)
		if !slices.Equal(a, b) {
			t.Errorf("%s: another order the second time", how)
		}
	}
}
