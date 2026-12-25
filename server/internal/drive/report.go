package drive

import (
	"cmp"
	"context"
	"maps"
	"path"
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

// File categories, for browsing by type and for the storage report.
const (
	CategoryImages    = "images"
	CategoryVideos    = "videos"
	CategoryAudio     = "audio"
	CategoryDocuments = "documents"
	CategoryArchives  = "archives"
	CategoryOther     = "other"
)

// Categories lists them in the order they are shown.
var Categories = []string{CategoryImages, CategoryVideos, CategoryAudio, CategoryDocuments, CategoryArchives, CategoryOther}

func extensions(list string) map[string]bool {
	m := map[string]bool{}
	for _, e := range strings.Fields(list) {
		m[e] = true
	}
	return m
}

// By extension first: the type of a file found on disk may not be known yet,
// and Office files are zips inside.
var categoryByExt = map[string]map[string]bool{
	CategoryImages:    extensions("jpg jpeg png gif webp avif heic heif bmp tif tiff svg ico psd raw dng cr2 nef arw"),
	CategoryVideos:    extensions("mp4 m4v mkv mov webm avi wmv flv mpg mpeg 3gp"),
	CategoryAudio:     extensions("mp3 flac wav ogg oga m4a aac wma opus mid midi"),
	CategoryDocuments: extensions("pdf doc docx odt rtf txt md pages xls xlsx ods csv tsv numbers ppt pptx odp epub mobi azw3 fb2 djvu"),
	CategoryArchives:  extensions("zip rar 7z tar gz tgz bz2 xz zst lz4 cab"),
}

// Category says what kind of file this is, from its name and its type.
func Category(mimeType, name string) string {
	ext := strings.TrimPrefix(strings.ToLower(path.Ext(name)), ".")
	for _, c := range Categories {
		if categoryByExt[c][ext] {
			return c
		}
	}
	switch {
	case strings.HasPrefix(mimeType, "image/"):
		return CategoryImages
	case strings.HasPrefix(mimeType, "video/"):
		return CategoryVideos
	case strings.HasPrefix(mimeType, "audio/"):
		return CategoryAudio
	case strings.HasPrefix(mimeType, "text/"), mimeType == "application/pdf":
		return CategoryDocuments
	}
	return CategoryOther
}

// liveTree is a query prefix selecting in t the IDs of the user's folders that are not in the trash, nor
// inside a folder that is: a file is live when its own trashed_at is NULL and its parent is in t. Only the
// folders are walked (ADR 0052). It takes the owner's ID.
const liveTree = `WITH RECURSIVE t(id) AS (
	SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL
	UNION ALL
	SELECT n.id FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.kind = 'dir' AND n.trashed_at IS NULL
)
`

func nodeMime(n Node) string {
	if n.Mime == nil {
		return ""
	}
	return *n.Mime
}

// BrowseQuery says which of the user's files to list. Empty fields do not filter.
type BrowseQuery struct {
	Category      string // one of Categories
	MinSize       int64
	ModifiedUntil int64  // Unix milliseconds: only files not changed since then
	Sort          string // "" or "date" newest first, "oldest", "size" largest first
	Limit         int
	Offset        int  // how many of the matching files to pass over: the pages of a big library
	NoDisks       bool // leave out what is on attached disks: for suggestions of what to clean up
	NoHidden      bool // leave out what is hidden: a name beginning with a dot, or in a folder that has one
	withVault     bool // the vault's sealed files too: they take room as any other
}

// sortByName sorts as the web app's collator does (numeric, base letters): "file 2" before "file 10".
func sortByName(list []listedFile, how string) {
	c := collate.New(language.Und, collate.Loose)
	ending := func(name string) string {
		if dot := strings.LastIndexByte(name, '.'); dot > 0 {
			return strings.ToLower(name[dot+1:])
		}
		return ""
	}
	sign := 1
	if strings.HasSuffix(how, "-desc") {
		sign = -1
	}
	slices.SortFunc(list, func(a, b listedFile) int {
		r := 0
		if strings.HasPrefix(how, "type") {
			r = naturalCompare(c, ending(a.name), ending(b.name))
		}
		if r == 0 {
			r = naturalCompare(c, a.name, b.name)
		}
		if r == 0 {
			r = cmp.Compare(a.id, b.id) // one order every time, or a part's edge repeats or skips one
		}
		return sign * r
	})
}

// naturalCompare compares names as people read them: the letters by c, the numbers in them by their value.
// Not collate.Numeric: it put "file-00" after "file-03", and "a0" after "a1" (2026-12-06).
func naturalCompare(c *collate.Collator, a, b string) int {
	for a != "" && b != "" {
		da, db := isDigit(a[0]), isDigit(b[0])
		if da != db {
			break // a number against letters: as the letters compare
		}
		pa, pb := run(a, da), run(b, db)
		if da {
			na, nb := strings.TrimLeft(pa, "0"), strings.TrimLeft(pb, "0")
			if r := cmp.Compare(len(na), len(nb)); r != 0 {
				return r
			}
			if r := strings.Compare(na, nb); r != 0 {
				return r
			}
		} else if r := c.CompareString(pa, pb); r != 0 {
			return r
		}
		a, b = a[len(pa):], b[len(pb):]
	}
	if r := c.CompareString(a, b); r != 0 {
		return r
	}
	return 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// run is s's first part of digits, or of what is not a digit.
func run(s string, digits bool) string {
	i := 0
	for i < len(s) && isDigit(s[i]) == digits {
		i++
	}
	return s[:i]
}

// ValidBrowseSort reports whether Browse can sort this way.
func ValidBrowseSort(s string) bool {
	_, ok := browseOrder[s]
	return ok || byName[s]
}

type CategoryUsage struct {
	Category string `json:"category"`
	Files    int64  `json:"files"`
	Bytes    int64  `json:"bytes"`
}

type FolderUsage struct {
	Node  Node  `json:"node"`
	Bytes int64 `json:"bytes"`
}

// Report says where a user's storage goes.
type Report struct {
	Categories     []CategoryUsage `json:"categories"`
	LargestFiles   []Node          `json:"largest_files"`
	LargestFolders []FolderUsage   `json:"largest_folders"`
	TrashBytes     int64           `json:"trash_bytes"`
	LockedBytes    int64           `json:"locked_bytes"` // how much, and nothing of what (ADR 0064)
}

// Report adds up the user's files, with the top largest files and folders. The adding up, seconds with a big
// library on a slow disk, is kept until the person's files change (2026-12-23); what is listed is read anew.
func (d *Drive) Report(ctx context.Context, userID string, top int) (Report, error) {
	mark, err := d.changeMark(ctx, userID)
	if err != nil {
		return Report{}, err
	}
	var username string
	if err := d.db.QueryRowContext(ctx, `SELECT username FROM users WHERE id = ?`, userID).Scan(&username); err != nil {
		return Report{}, err
	}
	at := keptReport{mark: mark, top: top, disks: strings.Join(slices.Sorted(maps.Keys(d.disksOf(username))), "\x00")}
	if kept, ok := d.reports.Load(userID); ok && kept.(keptReport).is(at) {
		at = kept.(keptReport)
	} else {
		if at.report, at.folders, err = d.addUp(ctx, userID, top); err != nil {
			return Report{}, err
		}
		d.reports.Store(userID, at)
	}
	r := at.report
	r.Categories = slices.Clone(r.Categories)
	// What takes the most room is a suggestion of what to clean up, and a disk is not to be touched.
	if r.LargestFiles, err = d.Browse(ctx, userID, BrowseQuery{Sort: "size", Limit: top, NoDisks: true, withVault: true}); err != nil {
		return Report{}, err
	}
	ids := make([]string, len(at.folders))
	bytes := map[string]int64{}
	for i, f := range at.folders {
		ids[i], bytes[f.id] = f.id, f.bytes
	}
	folders, err := d.nodesInOrder(ctx, ids)
	if err != nil {
		return Report{}, err
	}
	r.LargestFolders = make([]FolderUsage, 0, len(folders))
	for _, n := range folders {
		r.LargestFolders = append(r.LargestFolders, FolderUsage{Node: n, Bytes: bytes[n.ID]})
	}
	return r, nil
}

type folderBytes struct {
	id    string
	bytes int64
}

// keptReport is what Report added up, and what it was when it did: another disk attached is not in change_log.
type keptReport struct {
	mark    int64
	top     int
	disks   string
	report  Report
	folders []folderBytes
}

func (k keptReport) is(now keptReport) bool {
	return k.mark == now.mark && k.top == now.top && k.disks == now.disks
}

// changeMark is the number of the person's last change: every change is in change_log, whose last number is read
// from its index at once.
func (d *Drive) changeMark(ctx context.Context, userID string) (mark int64, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT COALESCE(max(seq), 0) FROM change_log WHERE owner_id = ?`, userID).Scan(&mark)
	return mark, err
}

func (d *Drive) addUp(ctx context.Context, userID string, top int) (Report, []folderBytes, error) {
	shown, err := d.shownFor(ctx, userID, "", false)
	if err != nil {
		return Report{}, nil, err
	}
	in := map[string]int64{}
	r, err := d.usageReport(ctx, userID, shown, func(folder string, bytes int64) {
		for f, ok := shown[folder]; ok; f, ok = shown[folder] {
			in[folder] += bytes
			folder = f.parent
		}
	})
	if err != nil {
		return Report{}, nil, err
	}
	onDisk, err := d.diskFolders(ctx, userID)
	if err != nil {
		return Report{}, nil, err
	}
	var largest []folderBytes
	for id, bytes := range in {
		if _, disk := onDisk[id]; !disk && bytes > 0 && shown[id].parent != "" {
			largest = append(largest, folderBytes{id, bytes})
		}
	}
	slices.SortFunc(largest, func(a, b folderBytes) int {
		return cmp.Or(cmp.Compare(b.bytes, a.bytes), cmp.Compare(a.id, b.id))
	})
	if r.TrashBytes, err = d.trashBytes(ctx, userID); err != nil {
		return Report{}, nil, err
	}
	r.LockedBytes, err = d.lockedBytes(ctx, userID)
	return r, slices.Clone(largest[:min(top, len(largest))]), err
}

// usageReport is a Report with the kinds of what is in these folders only; each hears a folder's own bytes.
func (d *Drive) usageReport(ctx context.Context, userID string, in shownFolders, each func(folder string, bytes int64)) (Report, error) {
	r := Report{LargestFiles: []Node{}, LargestFolders: []FolderUsage{}}
	at := map[string]int{}
	for i, c := range Categories {
		at[c] = i
		r.Categories = append(r.Categories, CategoryUsage{Category: c})
	}
	err := d.usageIn(ctx, userID, func(category, folder string, files, bytes int64) {
		if _, ok := in[folder]; !ok {
			return
		}
		c := &r.Categories[at[category]]
		c.Files += files
		c.Bytes += bytes
		each(folder, bytes)
	})
	return r, err
}

// Added up from what is in the trash. It used to be all usage minus what is live, but what is on an
// attached disk counts as live and not as usage, which made it 0 for anyone with a disk.
func (d *Drive) trashBytes(ctx context.Context, userID string) (bytes int64, err error) {
	err = d.db.QueryRowContext(ctx, `WITH RECURSIVE gone(id, size) AS (
			SELECT id, size FROM nodes WHERE owner_id = ? AND trashed_at > 0
			UNION
			SELECT c.id, c.size FROM nodes c JOIN gone ON c.parent_id = gone.id WHERE c.trashed_at IS NULL OR c.trashed_at <> 0
		) SELECT COALESCE(SUM(size), 0) FROM gone`, userID).Scan(&bytes)
	return bytes, err
}

// Summary is Report without the largest files and folders: what kinds take how much, and the trash. It is
// what the app's home shows on opening (K1733): added up by kind and folder from an index, without reading
// a file's row.
func (d *Drive) Summary(ctx context.Context, userID string) (Report, error) {
	// Kept between asks until the person's files change (K1733). The home is opened far more often than that.
	mark, err := d.changeMark(ctx, userID)
	if err != nil {
		return Report{}, err
	}
	if kept, ok := d.summaries.Load(userID); ok && kept.(keptSummary).mark == mark {
		return kept.(keptSummary).report, nil
	}
	r, err := d.summary(ctx, userID)
	if err == nil {
		d.summaries.Store(userID, keptSummary{mark, r})
	}
	return r, err
}

type keptSummary struct {
	mark   int64
	report Report
}

func (d *Drive) summary(ctx context.Context, userID string) (Report, error) {
	// KeptBox's own disk only: each attached disk has its own summary (ADR 0044).
	shown, err := d.shownFor(ctx, userID, "", true)
	if err != nil {
		return Report{}, err
	}
	r, err := d.usageReport(ctx, userID, shown, func(string, int64) {})
	if err != nil {
		return Report{}, err
	}
	skip, skipArgs, err := d.notOnDisk(ctx, userID)
	if err != nil {
		return Report{}, err
	}
	err = d.db.QueryRowContext(ctx, `WITH RECURSIVE gone(id) AS (
			SELECT id FROM nodes WHERE owner_id = ? AND trashed_at > 0
			UNION
			SELECT c.id FROM nodes c JOIN gone ON c.parent_id = gone.id WHERE c.trashed_at IS NULL OR c.trashed_at <> 0
		) SELECT COALESCE(SUM(n.size), 0) FROM gone CROSS JOIN nodes n WHERE n.id = gone.id`+skip,
		append([]any{userID}, skipArgs...)...).Scan(&r.TrashBytes)
	if err != nil {
		return Report{}, err
	}
	r.LockedBytes, err = d.lockedBytes(ctx, userID)
	return r, err
}

// DiskSummary is Summary for one disk the person reaches (ADR 0044): its files by kind, what is in its
// own trash, and its free room. topID is the folder it shows as, theirs or one they were let into.
func (d *Drive) DiskSummary(ctx context.Context, userID, topID string) (r Report, free, total int64, err error) {
	disks, err := d.Disks(ctx, userID)
	if err != nil {
		return Report{}, 0, 0, err
	}
	i := slices.IndexFunc(disks, func(k DiskInfo) bool { return k.NodeID == topID })
	if i < 0 {
		return Report{}, 0, 0, ErrNotFound
	}
	usage := map[string]*CategoryUsage{}
	for _, c := range Categories {
		usage[c] = &CategoryUsage{Category: c}
	}
	rows, err := d.db.QueryContext(ctx, `WITH RECURSIVE t(id, gone) AS (
			SELECT id, 0 FROM nodes WHERE id = ?
			UNION ALL
			SELECT n.id, CASE WHEN t.gone = 1 OR n.trashed_at IS NOT NULL THEN 1 ELSE 0 END FROM nodes n JOIN t ON n.parent_id = t.id WHERE n.trashed_at IS NULL OR n.trashed_at <> 0
		) SELECT COALESCE(n.mime, ''), CASE WHEN n.name LIKE '%.%' THEN lower(substr(n.name, length(rtrim(n.name, replace(n.name, '.', ''))) + 1)) ELSE '' END,
			t.gone, count(*), COALESCE(sum(n.size), 0)
		FROM t CROSS JOIN nodes n WHERE n.id = t.id AND n.kind = 'file' GROUP BY 1, 2, 3`, topID)
	if err != nil {
		return Report{}, 0, 0, err
	}
	defer rows.Close()
	r = Report{LargestFiles: []Node{}, LargestFolders: []FolderUsage{}}
	for rows.Next() {
		var mime, ext string
		var gone int
		var files, bytes int64
		if err := rows.Scan(&mime, &ext, &gone, &files, &bytes); err != nil {
			return Report{}, 0, 0, err
		}
		if gone == 1 {
			r.TrashBytes += bytes
			continue
		}
		c := usage[Category(mime, "x."+ext)]
		c.Files += files
		c.Bytes += bytes
	}
	if err := rows.Err(); err != nil {
		return Report{}, 0, 0, err
	}
	for _, c := range Categories {
		r.Categories = append(r.Categories, *usage[c])
	}
	return r, disks[i].Free, disks[i].Total, nil
}

// DuplicateCopy is one of several files with the same content, and the folder it is in, from the
// root of My files ("" is the root itself).
type DuplicateCopy struct {
	Node   Node   `json:"node"`
	Folder string `json:"folder"`
}

// DuplicateGroup is a content the user has more than once. WastedBytes is what is freed by keeping
// one copy. The oldest arrival comes first: "a (2).jpg" came after "a.jpg".
type DuplicateGroup struct {
	Size        int64           `json:"size"`
	WastedBytes int64           `json:"wasted_bytes"`
	Copies      []DuplicateCopy `json:"copies"`
}

// Duplicates is the user's identical files, those wasting the most first.
type Duplicates struct {
	Groups      []DuplicateGroup `json:"groups"`
	TotalGroups int              `json:"total_groups"`
	WastedBytes int64            `json:"wasted_bytes"`
}

// Duplicates finds files with the same content among what the user can reach: nothing in the trash
// and nothing in the vault, whose files are sealed. Empty files are left out, being all alike and
// costing nothing, and so are files not hashed yet (found on disk a moment ago). The totals are of
// everything found, the groups the limit most wasteful.
func (d *Drive) Duplicates(ctx context.Context, userID string, limit int) (Duplicates, error) {
	shown, err := d.shownFor(ctx, userID, "", true)
	if err != nil {
		return Duplicates{}, err
	}
	// Contents had more than once by the index, and then only where they are in a folder that shows.
	const live = ` n.owner_id = ? AND n.kind = 'file' AND n.trashed_at IS NULL AND n.content_hash IS NOT NULL`
	rows, err := d.db.QueryContext(ctx, `SELECT n.content_hash, n.size, n.id, n.parent_id FROM
		(SELECT n.content_hash, n.size FROM nodes n WHERE`+live+` GROUP BY n.content_hash, n.size HAVING count(*) > 1) same
		JOIN nodes n ON n.content_hash = same.content_hash AND n.size = same.size
		WHERE`+live+` AND n.size > 0 AND n.id NOT IN (SELECT node_id FROM vault_items)
		ORDER BY n.content_hash, n.size`, userID, userID)
	if err != nil {
		return Duplicates{}, err
	}
	defer rows.Close()
	type group struct {
		hash string
		size int64
		ids  []string
	}
	var groups []group
	for rows.Next() {
		var hash, id, folder string
		var size int64
		if err := rows.Scan(&hash, &size, &id, &folder); err != nil {
			return Duplicates{}, err
		}
		if _, ok := shown[folder]; !ok {
			continue
		}
		if last := len(groups) - 1; last < 0 || groups[last].hash != hash || groups[last].size != size {
			groups = append(groups, group{hash: hash, size: size})
		}
		g := &groups[len(groups)-1]
		g.ids = append(g.ids, id)
	}
	if err := rows.Err(); err != nil {
		return Duplicates{}, err
	}
	rows.Close()
	out := Duplicates{Groups: []DuplicateGroup{}}
	groups = slices.DeleteFunc(groups, func(g group) bool { return len(g.ids) < 2 })
	wasted := func(g group) int64 { return g.size * int64(len(g.ids)-1) }
	for _, g := range groups {
		out.WastedBytes += wasted(g)
	}
	out.TotalGroups = len(groups)
	slices.SortStableFunc(groups, func(a, b group) int { return cmp.Compare(wasted(b), wasted(a)) })
	for _, g := range groups[:min(limit, len(groups))] {
		copies, err := d.nodesInOrder(ctx, g.ids)
		if err != nil {
			return Duplicates{}, err
		}
		slices.SortFunc(copies, func(a, b Node) int { return cmp.Or(cmp.Compare(a.CreatedAt, b.CreatedAt), cmp.Compare(a.ID, b.ID)) })
		one := DuplicateGroup{Size: g.size, WastedBytes: wasted(g)}
		for _, n := range copies {
			one.Copies = append(one.Copies, DuplicateCopy{Node: n, Folder: shown.path(*n.ParentID)})
		}
		out.Groups = append(out.Groups, one)
	}
	return out, nil
}

// ActivityEntry is something that happened to one of the user's items. Node
// is nil once the item is gone for good, and nothing then says what it was: deleting for good
// leaves no trace, its name included (TestDeletedForGoodLeavesNoTrace).
type ActivityEntry struct {
	Seq  int64  `json:"seq"`
	Op   string `json:"op"`
	At   int64  `json:"at"`
	Node *Node  `json:"node,omitempty"`
}

// ActivityOps are the kinds of entries Activity can be asked for.
var ActivityOps = []string{"create", "update", "move", "trash", "restore", "purge"}

// Activity lists what happened to the user's files, newest first: at most limit entries, those before
// the entry before (its seq) when it is above 0, so that a phone can ask a page at a time. With ops, only
// those kinds.
func (d *Drive) Activity(ctx context.Context, userID string, before int64, limit int, ops ...string) ([]ActivityEntry, error) {
	only, args := "", []any{userID, before, before}
	if len(ops) > 0 {
		only = ` AND c.op IN (?` + strings.Repeat(`, ?`, len(ops)-1) + `)`
		for _, o := range ops {
			args = append(args, o)
		}
	}
	rows, err := d.db.QueryContext(ctx, `SELECT c.seq, c.op, c.at, `+prefixed("n.", nodeCols)+`
		FROM change_log c LEFT JOIN nodes n ON n.id = c.node_id
		WHERE c.owner_id = ? AND c.quiet = 0 AND (? <= 0 OR c.seq < ?)`+only+` AND (n.id IS NULL OR (n.parent_id IS NOT NULL`+notVault("n.")+notLocked+`
			AND (c.op <> 'purge' OR n.trashed_at = 0)))
		ORDER BY c.seq DESC LIMIT ?`, append(args, limit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ActivityEntry{}
	for rows.Next() {
		var e ActivityEntry
		var nn nullableNode
		if err := rows.Scan(append([]any{&e.Seq, &e.Op, &e.At}, nn.dest()...)...); err != nil {
			return nil, err
		}
		e.Node = nn.node()
		out = append(out, e)
	}
	return out, rows.Err()
}
