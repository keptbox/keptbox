package drive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/names"
)

// Photos put into folders by album and by date (ADR 0107): what a phone sent before its layout was changed goes where it
// would go now. Only photos and videos go, with what belongs to them, out of the folders named and out of those by date
// below them: a folder somebody made by hand stays as it is. Nothing is written over and nothing is deleted.

// ErrArrangeDate is a way of dating folders nobody makes.
var ErrArrangeDate = errors.New("date is a way of naming folders, like yyyy/MM")

// ArrangeFrom is one folder whose photos go, and where to.
type ArrangeFrom struct {
	ID    string `json:"id"`
	Album string `json:"album"` // the phone's album they are of; "" when the folder does not say it
	Into  string `json:"into"`
	// Own: the album has the folder Into to itself, and gets none by its name in there.
	Own bool `json:"own"`
	// Flat: only what lies in it, not what is in the folders by date below it.
	Flat bool `json:"flat"`
}

// Arrangement is what is asked for.
type Arrangement struct {
	From []ArrangeFrom `json:"from"`
	// Albums are the names of all the phone's albums: a folder called so among those by date is one.
	Albums []string `json:"albums"`
	Album  bool     `json:"album"` // a folder for each album
	// Date names the folders by date: yyyy, MM and dd stand for the numbers, a / begins the next one.
	Date      string `json:"date"`
	DateFirst bool   `json:"date_first"` // those by date, and in them those of the albums
	// Offset is how many minutes the person's clock is ahead of UTC: a film says when it was taken in UTC.
	Offset int `json:"offset"`
}

// ArrangeFolder is how much of one folder would go.
type ArrangeFolder struct {
	ID      string `json:"id"`
	Files   int    `json:"files"`   // that go
	There   int    `json:"there"`   // that are where they belong
	Unknown int    `json:"unknown"` // that stay, for nothing says which album they are of
	Shared  bool   `json:"shared"`  // others reach it, or a link does: they would lose sight of what goes
	Across  int64  `json:"across"`  // bytes that go to another disk, and are copied
}

// ArrangeExample is one photo's way, for people to see.
type ArrangeExample struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// ArrangePlan is what would go.
type ArrangePlan struct {
	Folders  []ArrangeFolder  `json:"folders"`
	Examples []ArrangeExample `json:"examples"`
}

// arranged is a photo with what belongs to it, on its way.
type arranged struct {
	nodes []Node   // the photo first
	stem  string   // the name they share, without its ending
	album string   // of the folder it was in, "" when that does not say
	into  string   // the folder everything goes to
	parts []string // the folders below it
	entry int      // of Arrangement.From
}

func (a arranged) target() string { return a.into + "/" + names.Key(strings.Join(a.parts, "/")) }

// arrangeWalk is one look through the folders.
type arrangeWalk struct {
	d      *Drive
	userID string
	in     Arrangement
	albums map[string]bool            // by names.Key
	seen   map[string]bool            // files, each once
	went   [][]string                 // the folders looked through, by entry
	places map[string]string          // target to its folder's ID, "" when there is none yet
	stems  map[string]map[string]bool // by folder: the names in there, without their endings
	out    []arranged
	plan   ArrangePlan
}

var (
	datesOK   = regexp.MustCompile(`^(|yyyy|yyyy-MM|yyyy-MM-dd|yyyy/MM|yyyy/yyyy-MM|yyyy/MM/dd|yyyy/yyyy-MM-dd|yyyy/MM/yyyy-MM-dd|yyyy/yyyy-MM/yyyy-MM-dd|yyyy/yyyy-MM/dd)$`)
	byDate    = regexp.MustCompile(`^(19|20|21)\d\d(-(0[1-9]|1[0-2])(-(0[1-9]|[12]\d|3[01]))?)?$`)
	twoDigits = regexp.MustCompile(`^(0[1-9]|[12]\d|3[01])$`)
)

// maxArranged is how many folders one request may name.
const maxArranged = 2000

func (d *Drive) look(ctx context.Context, userID string, in Arrangement) (*arrangeWalk, error) {
	if !datesOK.MatchString(in.Date) {
		return nil, ErrArrangeDate
	}
	if len(in.From) > maxArranged || len(in.Albums) > maxArranged || in.Offset < -14*60 || in.Offset > 14*60 {
		return nil, fmt.Errorf("%w: too many folders, or no such clock", names.ErrInvalid)
	}
	w := &arrangeWalk{d: d, userID: userID, in: in, albums: map[string]bool{}, seen: map[string]bool{}, places: map[string]string{}, stems: map[string]map[string]bool{}, went: make([][]string, len(in.From))}
	for _, a := range in.Albums {
		w.albums[names.Key(a)] = true
	}
	w.plan = ArrangePlan{Folders: []ArrangeFolder{}, Examples: []ArrangeExample{}}
	for i, from := range in.From {
		if from.Album != "" {
			var err error
			if from.Album, err = names.Clean(from.Album); err != nil {
				return nil, err
			}
			in.From[i].Album = from.Album
		}
		for _, id := range []string{from.ID, from.Into} {
			if vault, err := d.IsVaultFolder(ctx, userID, id); err != nil {
				return nil, err
			} else if vault {
				return nil, ErrVaultFolder
			}
		}
		if _, _, err := d.liveDir(ctx, d.db, userID, from.Into); err != nil {
			return nil, err
		}
		n, _, err := d.liveDir(ctx, d.db, userID, from.ID)
		if err != nil {
			return nil, err
		}
		shared, err := d.reachedByOthers(ctx, n.ID)
		if err != nil {
			return nil, err
		}
		w.plan.Folders = append(w.plan.Folders, ArrangeFolder{ID: n.ID, Shared: shared})
		if err := w.folder(ctx, i, n, from.Album, n.Name, byDate.MatchString(n.Name)); err != nil {
			return nil, err
		}
	}
	return w, nil
}

// reachedByOthers says whether a folder is shared with someone or open to a link.
func (d *Drive) reachedByOthers(ctx context.Context, id string) (is bool, err error) {
	err = d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM shared_folders WHERE node_id = ?)
		OR EXISTS (SELECT 1 FROM share_links WHERE node_id = ? AND revoked_at IS NULL)
		OR EXISTS (SELECT 1 FROM share_link_items i JOIN share_links l ON l.id = i.link_id WHERE i.node_id = ? AND l.revoked_at IS NULL)`, id, id, id).Scan(&is)
	return is, err
}

// lying is a file as the walk reads it.
type lying struct {
	Node
	category, album string
	taken           int64
}

func (w *arrangeWalk) folder(ctx context.Context, entry int, dir Node, album, shown string, dated bool) error {
	w.went[entry] = append(w.went[entry], dir.ID)
	rows, err := w.d.db.QueryContext(ctx, `SELECT n.id, n.name, n.kind, n.rev, n.size, n.mtime, COALESCE(n.category, ''), COALESCE(p.taken_at, 0), COALESCE(a.album, '')
		FROM nodes n LEFT JOIN photo_facts p ON p.node_id = n.id AND p.rev = n.rev LEFT JOIN photo_albums a ON a.node_id = n.id
		WHERE n.parent_id = ? AND n.trashed_at IS NULL`+notVault("n.")+` ORDER BY n.name_key`, dir.ID)
	if err != nil {
		return err
	}
	var files []lying
	var dirs []Node
	for rows.Next() {
		l := lying{Node: Node{ParentID: &dir.ID}}
		if err := rows.Scan(&l.ID, &l.Name, &l.Kind, &l.Rev, &l.Size, &l.Mtime, &l.category, &l.taken, &l.album); err != nil {
			rows.Close()
			return err
		}
		if l.IsDir() {
			dirs = append(dirs, l.Node)
		} else if !w.seen[l.ID] {
			w.seen[l.ID] = true
			files = append(files, l)
		}
	}
	if err := cmpErr(rows.Err(), rows.Close()); err != nil {
		return err
	}
	if err := w.files(ctx, entry, dir, album, shown, files); err != nil {
		return err
	}
	if w.in.From[entry].Flat {
		return nil
	}
	for _, sub := range dirs {
		date := byDate.MatchString(sub.Name) || dated && twoDigits.MatchString(sub.Name)
		in := album
		if !date {
			// Among the folders by date one with the name of an album is that album's.
			if album != "" || !w.albums[names.Key(sub.Name)] {
				continue
			}
			in = sub.Name
		}
		if err := w.folder(ctx, entry, sub, in, path.Join(shown, sub.Name), date); err != nil {
			return err
		}
	}
	return nil
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}

// stem is a file's name without its ending, as names are compared, and the ending.
func stem(name string) (string, string) {
	ext := path.Ext(name)
	if ext == name { // ".jpg"
		ext = ""
	}
	return names.Key(strings.TrimSuffix(name, ext)), strings.ToLower(ext)
}

// aside says whether a file of this ending tells something of the photo it lies beside.
func aside(ext string) bool { return ext == ".xmp" || ext == ".aae" || ext == ".json" }

// sameName is the files of a folder that have one name, whatever its ending.
type sameName struct {
	photos, films, notes []lying
	about                map[string][]Node // by a photo's or film's whole name: what lies beside it as IMG_1.jpg.json
}

// files puts what belongs together together and says where it goes. A phone's moving photo is a photo and a film of one name,
// a camera's raw file lies beside its JPEG, and what another program wrote about a photo beside that: they go together, where
// the photo goes. Where photos of one name were taken at different times, each goes its own way, and so does the film.
func (w *arrangeWalk) files(ctx context.Context, entry int, dir Node, album, shown string, files []lying) error {
	whole, by, order := map[string]string{}, map[string]*sameName{}, []string{}
	of := func(s string) *sameName {
		if by[s] == nil {
			by[s] = &sameName{about: map[string][]Node{}}
			order = append(order, s)
		}
		return by[s]
	}
	for _, f := range files {
		switch s, _ := stem(f.Name); f.category {
		case "images":
			of(s).photos = append(of(s).photos, f)
			whole[names.Key(f.Name)] = s
		case "videos":
			of(s).films = append(of(s).films, f)
			whole[names.Key(f.Name)] = s
		}
	}
	for _, f := range files {
		s, ext := stem(f.Name)
		if f.category == "images" || f.category == "videos" || !aside(ext) {
			continue
		}
		if up, ok := whole[s]; ok {
			by[up].about[s] = append(by[up].about[s], f.Node)
		} else if g := by[s]; g != nil {
			g.notes = append(g.notes, f)
		}
	}
	for _, s := range order {
		g := by[s]
		lead := g.photos
		if len(lead) == 0 {
			lead = g.films
		}
		parts, known := w.parts(entry, album, lead[0])
		one := !slices.ContainsFunc(lead[1:], func(f lying) bool {
			p, k := w.parts(entry, album, f)
			return k != known || !slices.Equal(p, parts)
		})
		all := append(slices.Clone(g.photos), g.films...)
		if !one {
			for _, f := range all {
				parts, known := w.parts(entry, album, f)
				if err := w.goes(ctx, entry, dir, album, shown, s, parts, known, append([]Node{f.Node}, g.about[names.Key(f.Name)]...)); err != nil {
					return err
				}
			}
			continue // what was written about one of them, and does not say which, stays
		}
		var nodes []Node
		for _, f := range all {
			nodes = append(append(nodes, f.Node), g.about[names.Key(f.Name)]...)
		}
		for _, f := range g.notes {
			nodes = append(nodes, f.Node)
		}
		if err := w.goes(ctx, entry, dir, album, shown, s, parts, known, nodes); err != nil {
			return err
		}
	}
	return nil
}

// parts are the folders one belongs in, below the one everything goes to. Not known: nothing says which album it is of.
func (w *arrangeWalk) parts(entry int, album string, f lying) (parts []string, known bool) {
	var folders []string
	if w.in.Album && !w.in.From[entry].Own {
		if album == "" {
			album = f.album
		}
		if album == "" {
			return nil, false
		}
		folders = []string{album}
	}
	dates := dateFolders(w.in.Date, f, w.in.Offset)
	if w.in.DateFirst {
		return append(dates, folders...), true
	}
	return append(folders, dates...), true
}

// goes notes that these go there, if that is not where they are.
func (w *arrangeWalk) goes(ctx context.Context, entry int, dir Node, album, shown, s string, parts []string, known bool, nodes []Node) error {
	plan := &w.plan.Folders[entry]
	if !known {
		plan.Unknown += len(nodes)
		return nil
	}
	a := arranged{nodes: nodes, stem: s, album: album, into: w.in.From[entry].Into, parts: parts, entry: entry}
	to, err := w.place(ctx, a)
	if err != nil {
		return err
	}
	if to == dir.ID {
		plan.There += len(nodes)
		return nil
	}
	plan.Files += len(nodes)
	if len(w.plan.Examples) < 3 && (len(w.out) == 0 || w.out[len(w.out)-1].entry != entry) {
		w.plan.Examples = append(w.plan.Examples, ArrangeExample{From: path.Join(shown, nodes[0].Name), To: strings.Join(append(slices.Clone(parts), nodes[0].Name), "/")})
	}
	w.out = append(w.out, a)
	return nil
}

// dateFolders are the folders for one taken then. A photo has the clock of its camera, a film UTC, and what says
// nothing the date of its file, as the Photos page has them.
func dateFolders(how string, f lying, offset int) []string {
	if how == "" {
		return nil
	}
	at := time.UnixMilli(f.taken).UTC()
	if f.taken == 0 {
		at = time.UnixMilli(f.Mtime).UTC()
	}
	if f.taken == 0 || f.category == "videos" {
		at = at.Add(time.Duration(offset) * time.Minute)
	}
	if at.Year() < 1900 || at.Year() > 2199 {
		return nil
	}
	return strings.Split(strings.NewReplacer("yyyy", at.Format("2006"), "MM", at.Format("01"), "dd", at.Format("02")).Replace(how), "/")
}

// place is the folder something goes to, "" when it is not there yet.
func (w *arrangeWalk) place(ctx context.Context, a arranged) (string, error) {
	key := a.target()
	if id, ok := w.places[key]; ok {
		return id, nil
	}
	id := a.into
	for _, part := range a.parts {
		n, err := w.d.sibling(ctx, w.d.db, id, part)
		if errors.Is(err, ErrNotFound) || err == nil && !n.IsDir() {
			id = ""
			break
		} else if err != nil {
			return "", err
		}
		id = n.ID
	}
	w.places[key] = id
	return id, nil
}

// PlanArrange says how much would go where, and changes nothing.
func (d *Drive) PlanArrange(ctx context.Context, userID string, in Arrangement) (ArrangePlan, error) {
	w, err := d.look(ctx, userID, in)
	if err != nil {
		return ArrangePlan{}, err
	}
	if !d.noDisks() {
		disk := map[string]string{} // by folder
		for _, a := range w.out {
			for _, id := range []string{a.into, *a.nodes[0].ParentID} {
				if _, ok := disk[id]; ok {
					continue
				}
				if disk[id], err = d.diskOf(ctx, userID, id); err != nil {
					return ArrangePlan{}, err
				}
			}
			if disk[a.into] != disk[*a.nodes[0].ParentID] {
				for _, n := range a.nodes {
					w.plan.Folders[a.entry].Across += n.Size
				}
			}
		}
	}
	return w.plan, nil
}

// diskOf is the disk what lies in a folder is on.
func (d *Drive) diskOf(ctx context.Context, userID, id string) (string, error) {
	_, anc, err := d.liveDir(ctx, d.db, userID, id)
	if err != nil {
		return "", err
	}
	p, err := d.diskPath(ctx, d.db, anc)
	return d.diskKey(filepath.Join(p, "x")), err
}

// Arrange moves the photos where they belong, and answers which went. What cannot go stays and is said. A folder that has
// nothing left in it goes to the trash, unless somebody reaches it through a share or it is where things go.
func (d *Drive) Arrange(ctx context.Context, userID string, in Arrangement) ([]Node, []TrashRefusal, error) {
	w, err := d.look(ctx, userID, in)
	if err != nil {
		return nil, nil, err
	}
	refused := []TrashRefusal{}
	refuse := func(a arranged, err error) {
		for _, n := range a.nodes {
			refused = append(refused, TrashRefusal{ID: n.ID, Err: err})
		}
	}
	var near, far []arranged
	disk := map[string]bool{} // from a folder to a target: whether that is another disk
	for _, a := range w.out {
		to, err := w.make(ctx, a)
		if known := storageStops(err); known != nil {
			return nil, refused, err
		}
		if err != nil {
			refuse(a, err)
			continue
		}
		key := *a.nodes[0].ParentID + " " + to
		across, ok := disk[key]
		if !ok {
			if across, err = d.acrossDisks(ctx, userID, a.nodes[0].ID, to); err != nil {
				refuse(a, err)
				continue
			}
			disk[key] = across
		}
		if across {
			far = append(far, a)
		} else {
			near = append(near, a)
		}
	}
	p := progressOf(ctx)
	if len(far) == 0 { // nothing is copied: how many files says how far it is
		for _, a := range near {
			p.files.Add(int64(len(a.nodes)))
		}
	}
	moved := make([][]Node, len(near))
	done, not, err := d.inParts(ctx, len(near), func(tx *sql.Tx, i int) (func(), string, error) {
		now, undo, dir, err := w.arrangeTx(ctx, tx, near[i], w.places[near[i].target()])
		moved[i] = now
		if err == nil && len(far) == 0 {
			p.doneFiles.Add(int64(len(now)))
		}
		return undo, dir, err
	})
	went := []Node{}
	for _, i := range done {
		went = append(went, moved[i]...)
	}
	for i := range near {
		if e, ok := not[i]; ok {
			refuse(near[i], e)
		}
	}
	if err != nil {
		return went, refused, err
	}
	var ids []string
	for _, a := range far {
		for _, n := range a.nodes {
			ids = append(ids, n.ID)
		}
	}
	d.Expect(ctx, userID, ids)
	for _, a := range far {
		now, err := w.arrangeAcross(ctx, a, w.places[a.target()])
		went = append(went, now...)
		if err == nil {
			continue
		}
		if ctx.Err() != nil {
			return went, refused, ctx.Err()
		}
		if storageStops(err) != nil {
			return went, refused, err
		}
		a.nodes = a.nodes[len(now):]
		refuse(a, err)
	}
	for i, from := range in.From {
		if err := d.trashHollow(ctx, userID, from.ID, w.went[i], in.From); err != nil {
			d.log.Warn("an emptied folder stays", "node", from.ID, "err", err)
		}
	}
	return went, refused, nil
}

// storageStops is err when the storage takes nothing now: the next one would fail the same way.
func storageStops(err error) error {
	if err == nil {
		return nil
	}
	if known := StorageError(err); errors.Is(known, ErrDiskFull) || errors.Is(known, ErrStorageReadOnly) || errors.Is(known, ErrStorageOffline) {
		return known
	}
	return nil
}

// make is place, with the folders that are missing made.
func (w *arrangeWalk) make(ctx context.Context, a arranged) (string, error) {
	if id, err := w.place(ctx, a); err != nil || id != "" {
		return id, err
	}
	id := a.into
	for _, part := range a.parts {
		n, err := w.d.Mkdir(ctx, w.userID, id, part, true)
		if err != nil {
			return "", err
		}
		id = n.ID
	}
	w.places[a.target()] = id
	return id, nil
}

// numbered is a name with a number, for one of several that share a stem: IMG_1.jpg.json stays beside IMG_1 (2).jpg.
func numbered(name, shared string, n int) string {
	ext := path.Ext(name)
	if s, _ := stem(strings.TrimSuffix(name, ext)); ext != "" && s == shared {
		if own, _ := stem(name); own != shared {
			return names.Numbered(strings.TrimSuffix(name, ext), n, false) + ext
		}
	}
	return names.Numbered(name, n, false)
}

// freeNames are names for what goes together that are all free in a folder: as they are, or each with the same number. No
// other file there has their name with another ending either, or a film would come to lie beside a photo it is not of.
func (w *arrangeWalk) freeNames(ctx context.Context, q querier, to, dir string, a arranged) ([]string, error) {
	taken := w.stems[to]
	if taken == nil {
		taken = map[string]bool{}
		rows, err := q.QueryContext(ctx, `SELECT name FROM nodes WHERE parent_id = ? AND kind = 'file' AND trashed_at IS NULL`, to)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var name string
			if err := rows.Scan(&name); err != nil {
				rows.Close()
				return nil, err
			}
			s, _ := stem(name)
			taken[s] = true
		}
		if err := cmpErr(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
		w.stems[to] = taken
	}
	out := make([]string, len(a.nodes))
next:
	for i := 1; i < 10_000; i++ {
		s := a.stem
		if i > 1 {
			s = names.Key(fmt.Sprintf("%s (%d)", a.stem, i))
		}
		if taken[s] {
			continue
		}
		for k, n := range a.nodes {
			out[k] = n.Name
			if i > 1 {
				out[k] = numbered(n.Name, a.stem, i)
			}
			if free, err := w.d.freeName(ctx, q, to, dir, out[k], false); err != nil {
				return nil, err
			} else if free != out[k] {
				continue next
			}
		}
		taken[s] = true
		return out, nil
	}
	return nil, ErrConflict
}

func (w *arrangeWalk) arrangeTx(ctx context.Context, tx *sql.Tx, a arranged, to string) ([]Node, func(), string, error) {
	d, userID := w.d, w.userID
	_, anc, err := d.liveDir(ctx, tx, userID, to)
	if err != nil {
		return nil, nil, "", err
	}
	dir, err := d.diskPath(ctx, tx, anc)
	if err != nil {
		return nil, nil, "", err
	}
	free, err := w.freeNames(ctx, tx, to, dir, a)
	if err != nil {
		return nil, nil, "", err
	}
	var undos []func()
	undo := func() {
		for i := len(undos) - 1; i >= 0; i-- {
			undos[i]()
		}
	}
	var out []Node
	for i, n := range a.nodes {
		now, back, _, err := d.updateTx(ctx, tx, userID, n.ID, n.Rev, Change{Name: &free[i], ParentID: &to}, false)
		if back != nil {
			undos = append(undos, back)
		}
		if err == nil {
			err = d.ofAlbum(ctx, tx, n.ID, a.album)
		}
		if err != nil {
			undo()
			return nil, nil, "", err
		}
		out = append(out, now)
	}
	return out, undo, dir, nil
}

// arrangeAcross moves to another disk: copied, compared, and only then taken from its place.
func (w *arrangeWalk) arrangeAcross(ctx context.Context, a arranged, to string) ([]Node, error) {
	d, userID := w.d, w.userID
	_, anc, err := d.liveDir(ctx, d.db, userID, to)
	if err != nil {
		return nil, err
	}
	dir, err := d.diskPath(ctx, d.db, anc)
	if err != nil {
		return nil, err
	}
	free, err := w.freeNames(ctx, d.db, to, dir, a)
	if err != nil {
		return nil, err
	}
	var out []Node
	for i, n := range a.nodes {
		now, err := d.moveAcross(ctx, userID, n.ID, n.Rev, to, &free[i])
		if err != nil {
			return out, err
		}
		now.Was = n.ID
		out = append(out, now)
		if err := d.write(context.WithoutCancel(ctx), func(tx *sql.Tx) (func(), error) { return nil, d.ofAlbum(ctx, tx, now.ID, a.album) }); err != nil {
			return out, err
		}
	}
	return out, nil
}

// ofAlbum remembers which album of the phone a photo is of: its folder may not say so any more.
func (d *Drive) ofAlbum(ctx context.Context, q querier, id, album string) error {
	if album == "" {
		return nil
	}
	_, err := q.ExecContext(ctx, `INSERT INTO photo_albums (node_id, album) VALUES (?, ?) ON CONFLICT (node_id) DO UPDATE SET album = excluded.album`, id, album)
	return err
}

// trashHollow takes a folder away that has nothing in it any more but empty folders which were looked through ([walked]):
// to the trash, from where it comes back with all it had. When it has to stay, those of them that are hollow go.
func (d *Drive) trashHollow(ctx context.Context, userID, id string, walked []string, from []ArrangeFrom) error {
	n, _, err := d.liveDir(ctx, d.db, userID, id)
	if err != nil {
		return err
	}
	keep := n.ParentID == nil
	for _, f := range from {
		if keep {
			break
		}
		_, up, err := d.liveDir(ctx, d.db, userID, f.Into)
		if err != nil {
			return err
		}
		keep = slices.ContainsFunc(up, func(a Node) bool { return a.ID == id })
	}
	if !keep {
		if keep, err = d.reachedByOthers(ctx, id); err != nil {
			return err
		}
	}
	if !keep {
		err := d.trashIf(ctx, userID, id, n.Rev, func(tx *sql.Tx) (bool, error) { return hollow(ctx, tx, id, walked) })
		if !errors.Is(err, ErrStale) {
			return err
		}
	}
	rows, err := d.db.QueryContext(ctx, `SELECT id FROM nodes WHERE parent_id = ? AND kind = 'dir' AND trashed_at IS NULL`, id)
	if err != nil {
		return err
	}
	var below []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return err
		}
		if slices.Contains(walked, s) {
			below = append(below, s)
		}
	}
	if err := cmpErr(rows.Err(), rows.Close()); err != nil {
		return err
	}
	for _, s := range below {
		if err := d.trashHollow(ctx, userID, s, walked, from); err != nil {
			return err
		}
	}
	return nil
}

// hollow says whether nothing lives below id but folders that were looked through.
func hollow(ctx context.Context, tx *sql.Tx, id string, walked []string) (bool, error) {
	rows, err := tx.QueryContext(ctx, `WITH RECURSIVE t (id, kind) AS (
			SELECT id, kind FROM nodes WHERE parent_id = ? AND trashed_at IS NULL
			UNION ALL SELECT n.id, n.kind FROM t JOIN nodes n ON n.parent_id = t.id WHERE n.trashed_at IS NULL)
		SELECT id, kind FROM t`, id)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var s, kind string
		if err := rows.Scan(&s, &kind); err != nil {
			return false, err
		}
		if kind != "dir" || !slices.Contains(walked, s) {
			return false, nil
		}
	}
	return true, rows.Err()
}
