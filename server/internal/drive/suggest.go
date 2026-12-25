package drive

import (
	"context"
	"database/sql"
	"sort"
)

// FolderSuggestion is a folder Photos could be kept to: where it is (the names of the folders above it, from
// the top, without the user's own top folder), and how many photos and videos are in it and below it, and
// of those how many say when they were taken.
type FolderSuggestion struct {
	Node  Node     `json:"node"`
	Path  []string `json:"path"`
	Above []string `json:"above"` // the IDs of those folders, in the same order
	Items int      `json:"items"`
	Dated int      `json:"dated"`
}

// maxSuggestions is how many folders are suggested at most, the fullest first.
const maxSuggestions = 12

// SuggestedFolders finds the folders Photos could be kept to (2026-12-05, the owner: "the album backups
// should show; the other folders added to Files sometimes hold pictures that are a program's"). A photo or
// a video a camera made says when it was taken, in itself or in its name (IMG_20240101…, a phone's
// WhatsApp names), and a program's icons and pictures do not. So a folder is suggested when it and every
// folder below it is mostly such: at least 60% of the photos and videos directly in each have a date,
// a folder with one or two of them counting as fine either way. Of those the topmost is suggested, not
// each one below it, and only with three or more in all. A folder with a program's pictures in it, or
// below it, is not suggested; the folders beside it still are.
//
// Only the user's own tree, less the folders left out of Photos, and never the vault: a folder shared with
// one has its own switch for Photos. Only Photos' list (media) has suggestions: another kind's files say
// nothing of who made them.
func (d *Drive) SuggestedFolders(ctx context.Context, userID, category string) ([]FolderSuggestion, error) {
	kinds, err := listKinds(category)
	if err != nil {
		return nil, err
	}
	out := []FolderSuggestion{}
	if category != CategoryMedia {
		return out, nil
	}
	rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE t(id) AS (
	SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL
	UNION ALL
	SELECT n.id FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL
		AND n.id NOT IN (SELECT folder_id FROM type_exclusions x WHERE x.user_id = ? AND x.category IN (?, ?))`+notVault("n.")+`
)
SELECT n.id, n.parent_id, n.kind, n.name, n.mime, CASE WHEN p.taken_at IS NOT NULL THEN 1 ELSE 0 END
	FROM t CROSS JOIN nodes n LEFT JOIN photo_facts p ON p.node_id = n.id AND p.rev = n.rev WHERE n.id = t.id`,
		userID, userID, kinds[0], kinds[1])
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type folder struct {
		parent, name  string
		items, dated  int // directly in it
		all, allDated int // in it and below it
		clean         bool
		children      []string
		top           bool // the user's own top folder
	}
	folders := map[string]*folder{}
	type file struct {
		parent string
		dated  bool
	}
	var files []file
	for rows.Next() {
		var id, kind, name string
		var parent, mime sql.NullString
		var dated int
		if err := rows.Scan(&id, &parent, &kind, &name, &mime, &dated); err != nil {
			return nil, err
		}
		if kind == "dir" {
			f := folders[id]
			if f == nil {
				f = &folder{}
				folders[id] = f
			}
			f.parent, f.name, f.top = parent.String, name, !parent.Valid
			continue
		}
		if c := Category(mime.String, name); parent.Valid && (c == CategoryImages || c == CategoryVideos) {
			files = append(files, file{parent.String, dated == 1})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, f := range files {
		if p := folders[f.parent]; p != nil {
			p.items++
			if f.dated {
				p.dated++
			}
		}
	}
	var roots []string
	for id, f := range folders {
		if p := folders[f.parent]; p != nil && !f.top {
			p.children = append(p.children, id)
		} else if f.top {
			roots = append(roots, id)
		}
	}
	// Bottom up: how many in each folder and below it, and whether all of it is a camera's.
	var count func(id string)
	count = func(id string) {
		f := folders[id]
		f.all, f.allDated = f.items, f.dated
		f.clean = f.items <= 2 || f.dated*10 >= f.items*6
		for _, c := range f.children {
			count(c)
			k := folders[c]
			f.all += k.all
			f.allDated += k.allDated
			f.clean = f.clean && k.clean
		}
	}
	// Top down: the topmost clean folders, below the user's own top folder.
	var picked []string
	var pick func(id string)
	pick = func(id string) {
		f := folders[id]
		if !f.top && f.clean {
			if f.all >= 3 {
				picked = append(picked, id)
			}
			return
		}
		for _, c := range f.children {
			pick(c)
		}
	}
	for _, r := range roots {
		count(r)
		pick(r)
	}
	sort.Slice(picked, func(i, j int) bool {
		a, b := folders[picked[i]], folders[picked[j]]
		if a.allDated != b.allDated {
			return a.allDated > b.allDated
		}
		return a.name < b.name
	})
	for _, id := range picked {
		if len(out) == maxSuggestions {
			break
		}
		n, err := d.Get(ctx, userID, id)
		if err != nil {
			continue // gone meanwhile
		}
		f := folders[id]
		path, above := []string{}, []string{}
		for pid := f.parent; folders[pid] != nil && !folders[pid].top; pid = folders[pid].parent {
			path = append([]string{folders[pid].name}, path...)
			above = append([]string{pid}, above...)
		}
		out = append(out, FolderSuggestion{Node: n, Path: path, Above: above, Items: f.all, Dated: f.allDated})
	}
	return out, nil
}
