package drive

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/keptbox/keptbox/server/internal/config"
	"github.com/keptbox/keptbox/server/internal/disks"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Places on the server's disks that an administrator can choose in the web app (ADR 0014).
// Whoever holds an administrator's session must not be able to read anything the server can, so
// a choice stays below the allowed roots, which only whoever runs the server can change, and
// is checked after following symbolic links: a link in /mnt must not lead to /etc.

var (
	ErrPlaceNotAllowed = errors.New("this place is not one that can be chosen here")
	ErrPlaceNotFolder  = errors.New("this is not a folder that can be read")
	ErrPlaceDataFolder = errors.New("this place holds the data folder, or is inside it")
	ErrPlaceHome       = errors.New("this folder also holds the system's own settings: choose a folder in it, or make a new one")
	ErrPlaceProgram    = errors.New("the KeptBox program is in this folder: choose another one, or make a new one")
	ErrPlaceExists     = errors.New("a folder of this name is already there")
	ErrPlaceNoWrite    = errors.New("KeptBox may not write in this folder")
	ErrDiskNameTaken   = errors.New("this account already has something of that name")
)

// ErrKeptBoxOwn is a change to the folder on a disk that holds KeptBox's own data, or in its place.
var ErrKeptBoxOwn = errors.New("KeptBox keeps its own data in a folder of this name here; choose another name")

// homeIn takes "~" out of the allowed roots and returns the home folder it stands for (ADR 0054), or ""
// where there is none to offer: the system's administrator has none for this, and in a container it
// would be gone with the container.
func homeIn(roots []string) (rest []string, home string) {
	for _, r := range roots {
		if r != "~" {
			rest = append(rest, r)
			continue
		}
		h, err := os.UserHomeDir()
		if err != nil || !filepath.IsAbs(h) {
			continue
		}
		if h, err = filepath.EvalSymlinks(h); err != nil || h == "/" || h == "/root" || disks.Check(h).Type == "overlay" {
			continue
		}
		home = h
	}
	return rest, home
}

func programPath() string {
	p, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// CheckPlace returns the real path of a folder an administrator chose for a backup place.
func (d *Drive) CheckPlace(path string) (string, error) { return d.checkPlace(path, false) }

// CheckDiskPlace returns the real path of a folder an administrator chose for a disk. Unlike a backup
// place, it may hold the data folder: the folder on it that does is left out (the owner, 2026-12-12).
func (d *Drive) CheckDiskPlace(path string) (string, error) { return d.checkPlace(path, true) }

func (d *Drive) checkPlace(path string, disk bool) (string, error) {
	if !filepath.IsAbs(path) {
		return "", ErrPlaceNotAllowed
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", ErrPlaceNotFolder
	}
	if !d.mayLookAt(real) {
		return "", ErrPlaceNotAllowed
	}
	if fi, err := os.Stat(real); err != nil || !fi.IsDir() {
		return "", ErrPlaceNotFolder
	}
	if err := d.mayChoose(real, disk); err != nil {
		return "", err
	}
	return real, nil
}

// mayChoose says why a real path may not be a disk or a backup place, or nil. It need not exist yet. A
// disk may hold the data folder below it, not be it nor be in it; a backup place neither.
func (d *Drive) mayChoose(real string, disk bool) error {
	if !d.mayLookAt(real) {
		return ErrPlaceNotAllowed
	}
	for _, own := range d.ownFolders() {
		if inside(real, own) || (!disk && inside(own, real)) {
			return ErrPlaceDataFolder
		}
	}
	if d.belowRoot(real) {
		return nil
	}
	// In the home folder. Whoever could write to all of it, or to the program, could run what they like
	// as the server's user.
	if real == d.home {
		return ErrPlaceHome
	}
	if d.program != "" && inside(d.program, real) {
		return ErrPlaceProgram
	}
	return nil
}

func (d *Drive) realDataDir() string { return realOr(d.dataDir) }

func realOr(dir string) string {
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		return real
	}
	return dir
}

// ownFolders are the folders that are KeptBox's alone, as real paths: the data folder, and the one with the database where that is elsewhere.
func (d *Drive) ownFolders() []string {
	if d.quickDir == d.stateDir {
		return []string{d.realDataDir()}
	}
	return []string{d.realDataDir(), realOr(d.quickDir)}
}

// inOwnFolder reports whether a real path is in one of them.
func (d *Drive) inOwnFolder(real string) bool {
	return slices.ContainsFunc(d.ownFolders(), func(own string) bool { return inside(real, own) })
}

// inside reports whether path is parent or below it.
func inside(path, parent string) bool {
	rel, err := filepath.Rel(parent, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// mayLookAt reports whether a real path is where choosing is allowed: below a root, or in the home
// folder and not in anything hidden there (.ssh, .config).
func (d *Drive) mayLookAt(real string) bool { return d.belowRoot(real) || d.inHome(real) }

func (d *Drive) inHome(real string) bool {
	if d.home == "" || !inside(real, d.home) {
		return false
	}
	rel, err := filepath.Rel(d.home, real)
	if err != nil {
		return false
	}
	return rel == "." || !slices.ContainsFunc(strings.Split(rel, string(filepath.Separator)), func(n string) bool { return strings.HasPrefix(n, ".") })
}

func (d *Drive) belowRoot(path string) bool {
	for _, root := range d.placeRoots() {
		if inside(path, root) {
			return true
		}
	}
	return false
}

// placeRoots are the allowed roots that exist, as real paths.
func (d *Drive) placeRoots() []string {
	var out []string
	for _, r := range d.diskRoots {
		if real, err := filepath.EvalSymlinks(r); err == nil {
			out = append(out, real)
		}
	}
	return out
}

// Place is a folder offered for choosing.
type Place struct {
	Path  string `json:"path"`
	Name  string `json:"name"`
	Kind  string `json:"kind,omitempty"` // PlaceMain or PlaceDisk where choosing starts; "" for a folder
	Data  bool   `json:"data,omitempty"` // KeptBox's own data is on this disk
	Free  int64  `json:"free,omitempty"`
	Total int64  `json:"total,omitempty"`
}

// The kinds of place choosing starts from.
const (
	PlaceMain = "main" // the home folder, on the disk the system is on
	PlaceDisk = "disk"
)

// PlaceHere is what can be done with the folder being looked at.
type PlaceHere struct {
	Choose bool   `json:"choose"`
	Why    string `json:"why,omitempty"`   // why it cannot be chosen
	Write  bool   `json:"write"`           // the server may write in it, so a folder can be made there
	Hides  string `json:"hides,omitempty"` // as a disk: its folder that holds the data, which is left out
}

// LookAtPlace says what can be done with a folder that BrowsePlaces lists, for a backup place.
func (d *Drive) LookAtPlace(path string) PlaceHere { return d.lookAtPlace(path, false) }

// LookAtDiskPlace is LookAtPlace for a disk, which may hold the data folder.
func (d *Drive) LookAtDiskPlace(path string) PlaceHere { return d.lookAtPlace(path, true) }

func (d *Drive) lookAtPlace(path string, disk bool) PlaceHere {
	real, err := d.checkPlace(path, disk)
	if err != nil {
		h := PlaceHere{Why: err.Error()}
		// A folder that cannot be chosen whole may still get a new one, unless it is the data's.
		if at, e := filepath.EvalSymlinks(filepath.Clean(path)); e == nil && d.mayLookAt(at) && !d.inOwnFolder(at) {
			h.Write = disks.CanWrite(at)
		}
		return h
	}
	hides := slices.DeleteFunc(d.ownIn(real), func(name string) bool { return name == stateFolder }) // no folder of anybody's
	return PlaceHere{Choose: true, Write: disks.CanWrite(real), Hides: strings.Join(hides, ", ")}
}

// ownIn are the names of the folders in real that hold one of KeptBox's own, at any depth below it.
func (d *Drive) ownIn(real string) []string {
	var out []string
	for _, own := range d.ownFolders() {
		rel, err := filepath.Rel(real, own)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if first, _, _ := strings.Cut(rel, string(filepath.Separator)); !slices.Contains(out, first) {
			out = append(out, first)
		}
	}
	return out
}

// stateFolder is where a server keeps its database and what else is its own, in its data folder.
const stateFolder = ".kept"

// holdsData reports whether p, below files/ and on a disk, is the data folder, in it, or holds it: KeptBox's
// own, never listed, read or changed through the disk. The disk itself, which may hold it, is not.
func (d *Drive) holdsData(p string) bool {
	m, ok := d.diskAt(p)
	if !ok {
		return false
	}
	r, err := filepath.Rel(d.filesDir, p)
	if err != nil {
		return false
	}
	parts := strings.Split(r, string(filepath.Separator))
	if len(parts) < 3 {
		return false
	}
	real := filepath.Join(append([]string{m.Path}, parts[2:]...)...)
	for _, own := range d.ownFolders() {
		if inside(real, own) || inside(own, real) {
			return true
		}
	}
	// Another server's, or this one's from before: its files are there to be had, its database is not.
	for dir := real; len(dir) > len(m.Path); dir = filepath.Dir(dir) {
		if filepath.Base(dir) == stateFolder && config.HasData(filepath.Dir(dir)) {
			return true
		}
	}
	// Its name in another case: the same folder where case does not count, and a twin where it does.
	return slices.ContainsFunc(d.ownIn(filepath.Dir(real)), func(own string) bool { return names.Key(own) == names.Key(filepath.Base(real)) })
}

// BrowsePlaces lists the folders in path, or where to start if path is empty.
func (d *Drive) BrowsePlaces(path string) ([]Place, error) {
	out := []Place{}
	if path == "" {
		raw, _ := os.ReadFile("/proc/self/mountinfo") // off Linux there is none, and folders are chosen
		return d.startPlaces(mountsIn(string(raw))), nil
	}
	if !filepath.IsAbs(path) { // before following it: a hundred thousand times "../" kept the processor busy for ten seconds
		return nil, ErrPlaceNotAllowed
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil || !d.mayLookAt(real) {
		return nil, ErrPlaceNotAllowed
	}
	entries, err := os.ReadDir(real)
	if err != nil {
		return nil, ErrPlaceNotFolder
	}
	for _, e := range entries {
		full := filepath.Join(real, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		// A link is offered only if it stays where choosing is allowed.
		target, err := filepath.EvalSymlinks(full)
		if err != nil || !d.mayLookAt(target) {
			continue
		}
		if fi, err := os.Stat(target); err == nil && fi.IsDir() {
			out = append(out, d.place(full, e.Name()))
		}
	}
	return out, nil
}

func (d *Drive) place(path, name string) Place {
	p := Place{Path: path, Name: name}
	if free, total, ok := d.statfs(path); ok {
		p.Free, p.Total = free, total
	}
	return p
}

// NewPlace makes a folder called name in parent, for a disk or a backup place, and returns its path.
// undo takes it away again if what it was made for fails; it removes nothing that has files in it.
func (d *Drive) NewPlace(parent, name string) (path string, undo func(), err error) {
	clean, err := names.Clean(name)
	if err != nil {
		return "", nil, err
	}
	if strings.HasPrefix(clean, ".") {
		return "", nil, names.ErrInvalid
	}
	if !filepath.IsAbs(parent) {
		return "", nil, ErrPlaceNotAllowed
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(parent))
	if err != nil {
		return "", nil, ErrPlaceNotFolder
	}
	path = filepath.Join(real, clean)
	if !d.mayLookAt(real) {
		return "", nil, ErrPlaceNotAllowed
	}
	if err := d.mayChoose(path, false); err != nil {
		return "", nil, err
	}
	if err := os.Mkdir(path, 0o750); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return "", nil, ErrPlaceExists
		}
		return "", nil, noWrite(err)
	}
	return path, func() {
		os.Remove(filepath.Join(path, keptOnDisk, diskMark))
		os.Remove(filepath.Join(path, keptOnDisk))
		os.Remove(path)
	}, nil
}

// noWrite says in words that the server may not write somewhere.
func noWrite(err error) error {
	if errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.EROFS) {
		return ErrPlaceNoWrite
	}
	return err
}

// AttachedDisk is a disk as an administrator sees it. Fixed ones come from the server's
// settings and cannot be taken away here.
type AttachedDisk struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Name     string `json:"name"`
	Path     string `json:"path"`
	Fixed    bool   `json:"fixed"`
	Online   bool   `json:"online"`
}

// LoadDisks reads the disks added in the web app. Call it at start and after a change.
func (d *Drive) LoadDisks(ctx context.Context) error {
	rows, err := d.db.QueryContext(ctx, `SELECT u.username, a.name, a.path, a.writable, COALESCE(a.disk_id, ''), COALESCE(k.path, '')
		FROM attached_disks a JOIN users u ON u.id = a.user_id LEFT JOIN disks k ON k.id = a.disk_id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	all := map[string]map[string]mountPoint{}
	for user, disks := range d.fixedDisks {
		all[user] = map[string]mountPoint{}
		for name, m := range disks {
			all[user][name] = m
		}
	}
	for rows.Next() {
		var user string
		var name string
		var m mountPoint
		if err := rows.Scan(&user, &name, &m.Path, &m.Writable, &m.DiskID, &m.Root); err != nil {
			return err
		}
		if all[user] == nil {
			all[user] = map[string]mountPoint{}
		}
		if _, fixed := all[user][name]; !fixed {
			all[user][name] = m
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	d.disksMu.Lock()
	d.disks = all
	d.disksMu.Unlock()
	select {
	case d.disksChanged <- struct{}{}: // the scanner watches them (ADR 0096)
	default:
	}
	return nil
}

// ListDisks returns the disks of the server's settings (KEPT_DISKS): read-only, and taken away only
// there. Those attached in the web app are ManagedDisks.
func (d *Drive) ListDisks(ctx context.Context) ([]AttachedDisk, error) {
	out := []AttachedDisk{}
	for user, disks := range d.fixedDisks {
		for name, m := range disks {
			out = append(out, AttachedDisk{Username: user, Name: name, Path: m.Path, Fixed: true, Online: diskReady(m.Path)})
		}
	}
	slices.SortFunc(out, func(a, b AttachedDisk) int { return strings.Compare(a.Username+"/"+a.Name, b.Username+"/"+b.Name) })
	return out, nil
}

func (d *Drive) rescan(userID string) {
	go func() {
		if _, err := d.ScanUser(context.Background(), userID); err != nil {
			d.log.Warn("scan after a disk change failed", "err", err)
		}
	}()
}
