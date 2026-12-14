package drive

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
)

// Lists that open at once (ADR 0052). What a list shows is said by folders: those in the trash, left out of a
// kind's list or shared with someone are folders, and there are few of them beside the files. So only the
// folders are walked, and the files come from an index that has them in the list's order already, a part at a
// time, those in other folders passed over. Nothing here may read every file of an account to show a screenful.
//
// CROSS JOIN is an ordinary join to PostgreSQL; SQLite keeps to the order written. Without it, SQLite at times
// started from all the files and looked each up among the few that were wanted.

// shownFolder is a folder whose files a list shows.
type shownFolder struct{ owner, parent, name string }

type shownFolders map[string]shownFolder

// owners are whose files are in them: the user, and those who share a folder with them.
func (s shownFolders) owners() []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range s {
		if !seen[f.owner] {
			seen[f.owner] = true
			out = append(out, f.owner)
		}
	}
	slices.Sort(out)
	return out
}

// withoutHidden leaves out the hidden folders, those whose names begin with a dot as a computer's file
// manager hides them, and every folder inside one (the owner, 2026-12-09): their files are not in a list
// that does not show hidden files, as a folder does not show them.
func (s shownFolders) withoutHidden() {
	hidden := map[string]bool{}
	var in func(id string, depth int) bool
	in = func(id string, depth int) bool {
		if v, ok := hidden[id]; ok {
			return v
		}
		f, ok := s[id]
		if !ok || depth > 4096 {
			return false
		}
		v := (f.parent != "" && strings.HasPrefix(f.name, ".")) || (f.parent != "" && in(f.parent, depth+1))
		hidden[id] = v
		return v
	}
	for id := range s {
		if in(id, 0) {
			delete(s, id)
		}
	}
}

// path is the names of the folders down to id, without the top one.
func (s shownFolders) path(id string) string {
	var names []string
	for f, ok := s[id]; ok && f.parent != ""; f, ok = s[f.parent] {
		names = append(names, f.name)
	}
	slices.Reverse(names)
	return strings.Join(names, "/")
}

func (d *Drive) folders(ctx context.Context, query string, args ...any) (shownFolders, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := shownFolders{}
	for rows.Next() {
		var id string
		var f shownFolder
		if err := rows.Scan(&id, &f.owner, &f.parent, &f.name); err != nil {
			return nil, err
		}
		out[id] = f
	}
	return out, rows.Err()
}

// shownFor is the folders a kind's list shows; with no category, all the user's live ones.
func (d *Drive) shownFor(ctx context.Context, userID, category string, noDisks bool) (shownFolders, error) {
	tree, args := treeFor(category), treeArgs(userID, category)
	if category == CategoryImages || category == CategoryVideos {
		tree, args = treeWithShared(), sharedTreeArgs(userID, category)
	}
	shown, err := d.folders(ctx, tree+`SELECT n.id, n.owner_id, COALESCE(n.parent_id, ''), n.name FROM t CROSS JOIN nodes n WHERE n.id = t.id`, args...)
	if err != nil || !noDisks {
		return shown, err
	}
	onDisks, err := d.diskFolders(ctx, userID)
	if err != nil {
		return nil, err
	}
	for id := range onDisks {
		delete(shown, id)
	}
	return shown, nil
}

// diskFolders are the folders on the user's attached disks, the disks' own among them.
func (d *Drive) diskFolders(ctx context.Context, userID string) (shownFolders, error) {
	if d.noDisks() {
		return shownFolders{}, nil
	}
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return nil, err
	}
	disks := d.disksOf(username)
	if len(disks) == 0 {
		return shownFolders{}, nil
	}
	args := []any{userID}
	for name := range disks {
		args = append(args, name)
	}
	return d.folders(ctx, `WITH RECURSIVE a(id) AS (
		SELECT c.id FROM nodes c JOIN nodes r ON c.parent_id = r.id
		WHERE r.owner_id = ? AND r.parent_id IS NULL AND c.kind = 'dir' AND c.trashed_at IS NULL AND c.name IN (?`+strings.Repeat(", ?", len(disks)-1)+`)
		UNION ALL
		SELECT k.id FROM nodes k JOIN a ON k.parent_id = a.id WHERE k.kind = 'dir' AND k.trashed_at IS NULL
	) SELECT n.id, n.owner_id, COALESCE(n.parent_id, ''), n.name FROM a CROSS JOIN nodes n WHERE n.id = a.id`, args...)
}

// browseOrder is the orders the database keeps: the column, whether it goes down, and whether files of the
// same value go by name before the ID. Files of the same date or size (a folder uploaded at once) come in one
// order every time, as the web and the app break such ties by name, and a list asked for in parts neither
// repeats nor skips one at a part's edge. Each has an index (migration 0040): another order needs its own.
var browseOrder = map[string]struct {
	column string
	down   bool
	named  bool
}{
	"":         {"mtime", true, true},
	"date":     {"mtime", true, true},
	"oldest":   {"mtime", false, true},
	"size":     {"size", true, true},
	"smallest": {"size", false, true},
	// By when it was taken, as far as the file says; otherwise its own date.
	"taken": {"shown_at", true, false},
}

// How many files are read from an index at a time; tests make them few, to have many parts.
var leastRead, mostRead = 100, 10000

// listedFile is a file in a list before its row is read.
type listedFile struct {
	id, parent, name string
	value            int64
}

// fileSource gives one owner's files of one kind in order, read from the index in parts.
type fileSource struct {
	d               *Drive
	owner, category string
	q               BrowseQuery
	shown           shownFolders
	part            int
	buf             []listedFile
	last            *listedFile // the last one read, shown or not: the next part starts after it
	done            bool
}

// head is the next file, or nil at the end.
func (s *fileSource) head(ctx context.Context) (*listedFile, error) {
	for len(s.buf) == 0 {
		if s.done {
			return nil, nil
		}
		if err := s.read(ctx); err != nil {
			return nil, err
		}
	}
	return &s.buf[0], nil
}

// query asks for the next part.
func (s *fileSource) query() (string, []any) {
	o := browseOrder[s.q.Sort]
	name, than, way := "n.name", "<", "DESC"
	if !o.down {
		than, way = ">", "ASC"
	}
	if !o.named {
		name = "''" // not in that index
	}
	where, args := s.q.where(s.owner, s.category)
	if s.last != nil {
		if o.named {
			where += ` AND (n.` + o.column + `, n.name, n.id) ` + than + ` (?, ?, ?)`
			args = append(args, s.last.value, s.last.name, s.last.id)
		} else {
			where += ` AND (n.` + o.column + `, n.id) ` + than + ` (?, ?)`
			args = append(args, s.last.value, s.last.id)
		}
	}
	order := `n.` + o.column + ` ` + way
	if o.named {
		order += `, n.name ` + way
	}
	return `SELECT n.id, n.parent_id, ` + name + `, n.` + o.column + ` FROM nodes n` + where + ` ORDER BY ` + order + `, n.id ` + way + ` LIMIT ?`, append(args, s.part)
}

func (s *fileSource) read(ctx context.Context) error {
	query, args := s.query()
	got, err := s.d.listedFiles(ctx, query, args...)
	if err != nil {
		return err
	}
	if len(got) < s.part {
		s.done = true
	}
	if len(got) > 0 {
		last := got[len(got)-1]
		s.last = &last
	}
	s.buf = slices.DeleteFunc(got, func(f listedFile) bool { _, ok := s.shown[f.parent]; return !ok })
	s.part = min(s.part*2, mostRead)
	return nil
}

// where is the condition on n for one owner's files of a kind.
func (q BrowseQuery) where(owner, category string) (string, []any) {
	where := ` WHERE n.owner_id = ? AND n.category = ? AND n.kind = 'file' AND n.trashed_at IS NULL`
	args := []any{owner, category}
	if !q.withVault {
		where += ` AND n.id NOT IN (SELECT node_id FROM vault_items)`
	}
	if q.NoHidden {
		where += ` AND n.name NOT LIKE '.%'`
	}
	if q.MinSize > 0 {
		where += ` AND n.size >= ?`
		args = append(args, q.MinSize)
	}
	if q.ModifiedUntil > 0 {
		where += ` AND n.mtime <= ?`
		args = append(args, q.ModifiedUntil)
	}
	return where, args
}

func (d *Drive) listedFiles(ctx context.Context, query string, args ...any) ([]listedFile, error) {
	rows, err := d.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []listedFile
	for rows.Next() {
		var f listedFile
		if err := rows.Scan(&f.id, &f.parent, &f.name, &f.value); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// Browse lists the user's files, wherever they are; nothing in the trash.
func (d *Drive) Browse(ctx context.Context, userID string, q BrowseQuery) ([]Node, error) {
	out, _, err := d.BrowsePage(ctx, userID, q)
	return out, err
}

// BrowsePage is Browse for a page, and says whether there is more after it.
func (d *Drive) BrowsePage(ctx context.Context, userID string, q BrowseQuery) ([]Node, bool, error) {
	if !ValidBrowseSort(q.Sort) {
		return nil, false, fmt.Errorf("unknown sort order %q", q.Sort)
	}
	// A kind's list leaves out the folders excluded from it (Audio without the recordings).
	shown, err := d.shownFor(ctx, userID, q.Category, q.NoDisks)
	if err != nil {
		return nil, false, err
	}
	if q.NoHidden {
		shown.withoutHidden()
	}
	kinds := Categories
	if q.Category != "" {
		kinds = []string{q.Category}
	}
	var ids []string
	var more bool
	if byName[q.Sort] {
		ids, more, err = d.pageByName(ctx, q, shown, kinds)
	} else {
		ids, more, err = d.pageInOrder(ctx, q, shown, kinds)
	}
	if err != nil {
		return nil, false, err
	}
	out, err := d.nodesInOrder(ctx, ids)
	return out, more, err
}

// pageInOrder takes a page from the indexes, one for each owner and kind, merged.
func (d *Drive) pageInOrder(ctx context.Context, q BrowseQuery, shown shownFolders, kinds []string) (ids []string, more bool, err error) {
	var sources []*fileSource
	for _, owner := range shown.owners() {
		for _, kind := range kinds {
			sources = append(sources, &fileSource{d: d, owner: owner, category: kind, q: q, shown: shown, part: min(max(q.Offset+q.Limit+1, leastRead), mostRead)})
		}
	}
	o := browseOrder[q.Sort]
	before := func(a, b *listedFile) bool {
		c := cmp.Or(cmp.Compare(a.value, b.value), cmp.Compare(a.name, b.name), cmp.Compare(a.id, b.id))
		if o.down {
			c = -c
		}
		return c < 0
	}
	for at := 0; ; at++ {
		var first *fileSource
		var best *listedFile
		for _, s := range sources {
			f, err := s.head(ctx)
			if err != nil {
				return nil, false, err
			}
			if f != nil && (best == nil || before(f, best)) {
				first, best = s, f
			}
		}
		if best == nil {
			return ids, false, nil
		}
		if at >= q.Offset {
			if q.Limit > 0 && len(ids) == q.Limit {
				return ids, true, nil
			}
			ids = append(ids, best.id)
		}
		first.buf = first.buf[1:]
	}
}

// byName are the orders the database cannot give as people read names (numbers by their value, "a" and
// "A" and "á" alike): those are sorted here by the names of all the kind's files, read from an index, and
// only the page's files are read whole.
var byName = map[string]bool{"name": true, "name-desc": true, "type": true, "type-desc": true}

func (d *Drive) pageByName(ctx context.Context, q BrowseQuery, shown shownFolders, kinds []string) (ids []string, more bool, err error) {
	var all []listedFile
	for _, owner := range shown.owners() {
		for _, kind := range kinds {
			where, args := q.where(owner, kind)
			// The size, 0 or more, says nothing of the file: it takes SQLite to an index that has the name.
			got, err := d.listedFiles(ctx, `SELECT n.id, n.parent_id, n.name, n.size FROM nodes n`+where+` AND n.size >= 0`, args...)
			if err != nil {
				return nil, false, err
			}
			all = append(all, slices.DeleteFunc(got, func(f listedFile) bool { _, ok := shown[f.parent]; return !ok })...)
		}
	}
	sortByName(all, q.Sort)
	all = all[min(q.Offset, len(all)):]
	if q.Limit > 0 && len(all) > q.Limit {
		all, more = all[:q.Limit], true
	}
	for _, f := range all {
		ids = append(ids, f.id)
	}
	return ids, more, nil
}

// nodesInOrder reads these nodes, in this order. One gone meanwhile is left out.
func (d *Drive) nodesInOrder(ctx context.Context, ids []string) ([]Node, error) {
	byID := make(map[string]Node, len(ids))
	for part := range slices.Chunk(ids, 500) { // SQLite takes a limited number of parameters
		args := make([]any, len(part))
		for i, id := range part {
			args[i] = id
		}
		got, err := scanNodes(d.db.QueryContext(ctx, `SELECT `+nodeCols+` FROM nodes WHERE id IN (?`+strings.Repeat(", ?", len(part)-1)+`)`, args...))
		if err != nil {
			return nil, err
		}
		for _, n := range got {
			byID[n.ID] = n
		}
	}
	out := make([]Node, 0, len(ids))
	for _, id := range ids {
		if n, ok := byID[id]; ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// usageIn adds up the user's own files by kind and folder, from the index alone.
func (d *Drive) usageIn(ctx context.Context, userID string, each func(category, folder string, files, bytes int64)) error {
	args := []any{userID}
	for _, c := range Categories {
		args = append(args, c)
	}
	rows, err := d.db.QueryContext(ctx, `SELECT n.category, n.parent_id, count(*), CAST(sum(n.size) AS BIGINT) FROM nodes n
		WHERE n.owner_id = ? AND n.category IN (?`+strings.Repeat(", ?", len(Categories)-1)+`) AND n.size >= 0 AND n.kind = 'file' AND n.trashed_at IS NULL
		GROUP BY n.category, n.parent_id`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var category, folder string
		var files, bytes int64
		if err := rows.Scan(&category, &folder, &files, &bytes); err != nil {
			return err
		}
		each(category, folder, files, bytes)
	}
	return rows.Err()
}
