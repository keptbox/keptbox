package drive

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/ids"
	"github.com/keptbox/keptbox/server/internal/names"
)

// MaxExtractEntries bounds what a zip may hold to be unpacked here: a zip of a million empty
// files costs little to send and a lot to unpack.
const MaxExtractEntries = 20000

var (
	ErrNotZip       = errors.New("only zip files can be unpacked here")
	ErrZipPassword  = errors.New("password-protected zips cannot be unpacked here; download it and open it on a computer")
	ErrZipTooMany   = fmt.Errorf("this zip holds more than %d items; download it and open it on a computer", MaxExtractEntries)
	ErrZipBadPath   = errors.New("this zip has an item whose path leaves its folder; it was not unpacked")
	ErrZipDishonest = errors.New("this zip holds more than it says; it was not unpacked")
	ErrZipTooDeep   = fmt.Errorf("this zip has folders more than %d deep, or more than %d of them; download it and open it on a computer", MaxExtractDepth, MaxExtractEntries)
)

// MaxExtractDepth bounds how deep a zip's folders go: folders cost no quota, and one path of a
// thousand levels would make a thousand of them (review F13).
const MaxExtractDepth = 64

// ErrExtractIntoVault: what a zip holds would lie open in the vault's folder.
var ErrExtractIntoVault = errors.New("a zip cannot be unpacked into the vault; unpack it, then move what you want into the vault from the app")

// Extract unpacks a zip into a new folder named after it, beside it or in the folder into when that is
// given, and returns that folder.
// Anyone can upload anything, so the zip is not trusted:
//   - the sizes it states are checked against the free space and the quota first, and while
//     unpacking every file is counted, so one that holds more than it says stops it (a zip bomb);
//   - a path that is absolute or climbs out with "..", a link or a device is refused or left out;
//   - nothing is overwritten: it goes into a new folder, "name (2)" if "name" is taken;
//   - if anything fails, the new folder goes to the trash, so nothing half unpacked is left.
func (d *Drive) Extract(ctx context.Context, userID, id, into string) (Node, error) {
	return d.extract(ctx, userID, id, into, false, nil)
}

// ExtractTakeout unpacks a Google Takeout zip into "Google Takeout" beside it (K1041): its top "Takeout"
// folder left out, and Google Photos' sidecar .json files read for when each photo was taken, which
// its file then keeps, instead of being unpacked themselves. progress hears of each file.
func (d *Drive) ExtractTakeout(ctx context.Context, userID, id string, progress func(files int, bytes int64)) (Node, error) {
	return d.extract(ctx, userID, id, "", true, progress)
}

func (d *Drive) extract(ctx context.Context, userID, id, into string, takeout bool, progress func(int, int64)) (Node, error) {
	f, n, err := d.Open(ctx, userID, id)
	if err != nil {
		return Node{}, err
	}
	defer f.Close()
	if n.ParentID == nil {
		return Node{}, ErrNotZip
	}
	if into == "" {
		into = *n.ParentID
	}
	var vault bool
	if err := d.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM nodes WHERE id = ? AND kind = 'dir' AND name_key = ?
		AND parent_id = (SELECT id FROM nodes WHERE owner_id = ? AND parent_id IS NULL AND kind = 'dir'))`, into, names.Key(VaultFolder), userID).Scan(&vault); err != nil {
		return Node{}, err
	}
	if vault {
		return Node{}, ErrExtractIntoVault
	}
	zr, err := openZipCapped(f, n.Size) // its list of contents read within a bound (K1790)
	if errors.Is(err, errZipDirTooBig) {
		return Node{}, ErrZipTooMany
	}
	if err != nil {
		return Node{}, ErrNotZip
	}
	if len(zr.File) > MaxExtractEntries {
		return Node{}, ErrZipTooMany
	}
	type item struct {
		f    *zip.File
		path string // cleaned, with forward slashes
	}
	var items []item
	var total uint64
	for _, zf := range zr.File {
		if zf.Flags&0x1 != 0 {
			return Node{}, ErrZipPassword
		}
		p, ok := zipPath(zf.Name)
		if !ok {
			return Node{}, ErrZipBadPath
		}
		if strings.Count(strings.TrimSuffix(p, "/"), "/") >= MaxExtractDepth {
			return Node{}, ErrZipTooDeep
		}
		mode := zf.Mode()
		if mode&os.ModeSymlink != 0 || mode&(os.ModeDevice|os.ModeNamedPipe|os.ModeSocket|os.ModeCharDevice) != 0 {
			continue // links and devices mean nothing here, and a link could point anywhere
		}
		if takeout {
			p = strings.TrimPrefix(p, "Takeout/")
			if p == "Takeout" {
				p = ""
			}
		}
		if p == "" {
			continue
		}
		// Compared before it is added: sizes near 2^64 would bring the sum round to a small one.
		if zf.UncompressedSize64 > maxExtractBytes-total {
			return Node{}, ErrZipDishonest
		}
		total += zf.UncompressedSize64
		items = append(items, item{zf, p})
	}
	h, err := d.HoldIn(ctx, userID, into, int64(total)) // a disk's limit too (K1785)
	if err != nil {
		return Node{}, err
	}
	defer h.Release()
	ctx = WithHold(ctx, h)

	// Google Photos' sidecars: when each photo was taken, kept on its file; the sidecars themselves stay out.
	taken := map[string]int64{}
	if takeout {
		kept := items[:0]
		for _, it := range items {
			if strings.Contains(it.path, "Google Photos/") && strings.HasSuffix(it.path, ".json") {
				if title, ms := takeoutSidecar(it.f); title != "" && ms > 0 {
					taken[path.Join(path.Dir(it.path), title)] = ms
				}
				continue
			}
			kept = append(kept, it)
		}
		items = kept
	}
	base := strings.TrimSuffix(n.Name, path.Ext(n.Name))
	if base == "" {
		base = n.Name
	}
	if takeout {
		base = "Google Takeout"
	}
	folder, err := d.newFolder(ctx, userID, into, base)
	if err != nil {
		return Node{}, err
	}
	dirs := map[string]string{"": folder.ID}
	// The folder at a path inside the zip ("a/b"), made with those above it when missing.
	var dir func(p string) (string, error)
	dir = func(p string) (string, error) {
		p = strings.TrimSuffix(p, "/")
		if p == "." {
			p = ""
		}
		if id, ok := dirs[p]; ok {
			return id, nil
		}
		parent, err := dir(path.Dir(p))
		if err != nil {
			return "", err
		}
		clean, err := names.Clean(path.Base(p))
		if err != nil {
			return "", ErrZipBadPath
		}
		if len(dirs) > MaxExtractEntries {
			return "", ErrZipTooDeep // all the folders the paths name, not only those listed
		}
		made, err := d.Mkdir(ctx, userID, parent, clean, true)
		if err != nil {
			return "", err
		}
		dirs[p] = made.ID
		return made.ID, nil
	}
	var written uint64
	fail := func(err error) (Node, error) {
		ctx := context.WithoutCancel(ctx) // given up: the folder begun still goes to the trash
		if fresh, gerr := d.Get(ctx, userID, folder.ID); gerr == nil {
			_ = d.Trash(ctx, userID, folder.ID, fresh.Rev)
		}
		return Node{}, err
	}
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if it.f.FileInfo().IsDir() {
			if _, err := dir(it.path); err != nil {
				return fail(err)
			}
			continue
		}
		parent, err := dir(path.Dir(it.path))
		if err != nil {
			return fail(err)
		}
		size, err := d.extractOne(ctx, userID, parent, path.Base(it.path), it.f, taken[it.path])
		if err != nil {
			return fail(err)
		}
		if progress != nil {
			progress(1, size)
		}
		written += uint64(size)
		if written > total {
			return fail(ErrZipDishonest)
		}
	}
	return d.Get(ctx, userID, folder.ID)
}

// maxExtractBytes is the most a zip may say it holds: more than any disk here, and far from where 64 bits end.
const maxExtractBytes = 1 << 50

// extractOne writes one file of the zip, refusing more bytes than the zip says it has.
func (d *Drive) extractOne(ctx context.Context, userID, parentID, name string, zf *zip.File, mtime int64) (int64, error) {
	clean, err := names.Clean(name)
	if err != nil {
		return 0, ErrZipBadPath
	}
	rc, err := zf.Open()
	if err != nil {
		return 0, ErrNotZip
	}
	defer rc.Close()
	tmp, err := d.tempFor(ctx, userID, parentID)
	if err != nil {
		return 0, err
	}
	defer d.remove(tmp.Name()) // does nothing once the file is in place
	var in io.Reader = rc
	if h := holdOf(ctx); h != nil {
		in = h.Reader(ctx, rc) // never more than there is room for, whatever the zip says
	}
	n, err := io.Copy(tmp, io.LimitReader(in, int64(zf.UncompressedSize64)+1))
	if err == nil && uint64(n) > zf.UncompressedSize64 {
		err = ErrZipDishonest
	}
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		if errors.Is(err, zip.ErrChecksum) || errors.Is(err, zip.ErrFormat) {
			return 0, ErrZipDishonest
		}
		return 0, err
	}
	sum, err := d.hashFile(tmp.Name())
	if err != nil {
		return 0, err
	}
	u := Upload{ID: ids.New(), UserID: userID, ParentID: parentID, Name: clean, Size: n, OnConflict: "rename", Mtime: mtime}
	if _, err := d.commitFile(ctx, u, tmp.Name(), sum, d.detectMime(tmp.Name(), clean)); err != nil {
		return 0, err
	}
	return n, nil
}

// zipPath cleans a path from a zip: forward slashes, no leading slash, nothing climbing out.
// "" is the zip's own top, which holds nothing to make.
func zipPath(name string) (string, bool) {
	name = strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return "", false // absolute, or a Windows drive
	}
	dirOnly := strings.HasSuffix(name, "/")
	clean := path.Clean("/" + name) // what climbs above the top stays at the top...
	for _, part := range strings.Split(name, "/") {
		if part == ".." {
			return "", false // ...but a zip that tries is refused, not quietly flattened
		}
	}
	clean = strings.TrimPrefix(clean, "/")
	if clean == "." {
		clean = ""
	}
	if dirOnly && clean != "" {
		clean += "/"
	}
	return clean, true
}

// newFolder makes a folder that is not there yet: name, then "name (2)", and so on.
func (d *Drive) newFolder(ctx context.Context, userID, parentID, name string) (Node, error) {
	for i := 1; i <= 100; i++ {
		try := name
		if i > 1 {
			try = fmt.Sprintf("%s (%d)", name, i)
		}
		if reserved, err := d.reservedVaultName(ctx, d.db, parentID, try); err != nil {
			return Node{}, err
		} else if reserved {
			continue
		}
		made, err := d.Mkdir(ctx, userID, parentID, try, false)
		if !errors.Is(err, ErrConflict) {
			return made, err
		}
	}
	return Node{}, ErrConflict
}

// takeoutSidecar reads a Google Photos sidecar: the photo's name and when it was taken, in ms. Small ones
// only: a sidecar is a few hundred bytes.
func takeoutSidecar(zf *zip.File) (string, int64) {
	if zf.UncompressedSize64 > 1<<20 {
		return "", 0
	}
	rc, err := zf.Open()
	if err != nil {
		return "", 0
	}
	defer rc.Close()
	var side struct {
		Title string `json:"title"`
		Taken struct {
			Timestamp string `json:"timestamp"`
		} `json:"photoTakenTime"`
	}
	if json.NewDecoder(io.LimitReader(rc, 1<<20)).Decode(&side) != nil {
		return "", 0
	}
	secs, err := strconv.ParseInt(side.Taken.Timestamp, 10, 64)
	if err != nil || secs <= 0 || secs > math.MaxInt64/1000 || strings.Contains(side.Title, "/") {
		return "", 0
	}
	if !believable(time.Unix(secs, 0).UTC(), time.Now()) {
		return "", 0
	}
	return side.Title, secs * 1000
}
