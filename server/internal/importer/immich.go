package importer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Immich (ADR 0055): a person's photos and videos from an Immich server, with an API key they made there.
// The key is used for this one run and kept nowhere. What comes goes into "From Immich", a folder a year;
// run again, what is there already (the same name and size) is not brought twice, so a stopped import
// goes on where it was. Albums become albums of the same names, hearts stay hearts, and the people named
// in Immich are named here too (ADR 0057).

var (
	ErrNotImmich   = errors.New("no Immich server answers at that address")
	ErrImmichKey   = errors.New("Immich refused the API key; make one in Immich under Account settings, API keys, that may read assets, albums and the user, and download assets")
	ErrImmichNoKey = errors.New("give an API key from Immich")
	// ErrImmichNothing: neither the photos nor the videos were wanted, so nothing would come.
	ErrImmichNothing = errors.New("choose the photos, the videos or both")
)

const (
	immichFolder      = "From Immich"
	maxPeoplePerAsset = 512
	maxJSONDepth      = 64
)

var (
	maxAssetBytes = 64 << 20 // total asset metadata kept across an Immich listing
	maxAlbumBytes = 4 << 20  // total album metadata kept across an Immich listing
)

type immich struct {
	client *http.Client
	api    string // the address of its API, ending in /api
	key    string
}

type immichAsset struct {
	ID               string `json:"id"`
	OriginalFileName string `json:"originalFileName"`
	FileCreatedAt    string `json:"fileCreatedAt"`
	LocalDateTime    string `json:"localDateTime"`
	Type             string `json:"type"`
	IsFavorite       bool   `json:"isFavorite"`
	IsTrashed        bool   `json:"isTrashed"`
	IsOffline        bool   `json:"isOffline"`
	LivePhotoVideoID string `json:"livePhotoVideoId"`
	Visibility       string `json:"visibility"`
	Exif             *struct {
		Size int64 `json:"fileSizeInByte"`
	} `json:"exifInfo"`
	People []immichPerson `json:"people"`

	// Live photo moving clip linked by another asset's livePhotoVideoId: kept in the
	// same year folder as its photo and controlled by NoPhotos rather than NoVideos.
	livePhoto     bool
	livePhotoYear string
	livePhotoWhen int64
}

// memSize approximates the heap memory kept for an asset across the import run.
func (a immichAsset) memSize() int {
	n := 256 + len(a.ID) + len(a.OriginalFileName) + len(a.FileCreatedAt) + len(a.LocalDateTime) + len(a.Type) + len(a.LivePhotoVideoID) + len(a.Visibility)
	for _, p := range a.People {
		n += 64 + len(p.ID) + len(p.Name)
	}
	return n
}

// sane is whether its texts are as long as such texts are. They are kept for the whole run.
func (a immichAsset) sane() bool {
	return a.memSize() <= (32<<10)+256
}

type immichPerson struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	IsHidden bool   `json:"isHidden"`
}

// named is whether someone in it has a name in Immich that is to come along: not one hidden there.
func (a immichAsset) named() bool {
	for _, p := range a.People {
		if strings.TrimSpace(p.Name) != "" && !p.IsHidden {
			return true
		}
	}
	return false
}

// immichFace is a face Immich found in a photo: where, in the picture it read, and whose.
type immichFace struct {
	X1          float64       `json:"boundingBoxX1"`
	Y1          float64       `json:"boundingBoxY1"`
	X2          float64       `json:"boundingBoxX2"`
	Y2          float64       `json:"boundingBoxY2"`
	ImageWidth  float64       `json:"imageWidth"`
	ImageHeight float64       `json:"imageHeight"`
	Person      *immichPerson `json:"person"`
}

// size is what Immich says the original holds, -1 when it does not say.
func (a immichAsset) size() int64 {
	if a.Exif != nil && a.Exif.Size > 0 {
		return a.Exif.Size
	}
	return -1
}

// when is the moment it was taken, in ms; 0 when Immich gives none that can be read.
func (a immichAsset) when() int64 {
	for _, s := range []string{a.FileCreatedAt, a.LocalDateTime} {
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli()
		}
	}
	return a.livePhotoWhen
}

// year is the folder it goes in: the year on the clock where it was taken, as Immich's timeline has it.
func (a immichAsset) year() string {
	if a.livePhotoYear != "" {
		return a.livePhotoYear
	}
	for _, s := range []string{a.LocalDateTime, a.FileCreatedAt} {
		if t, err := time.Parse(time.RFC3339, s); err == nil && t.Year() > 1800 && t.Year() < 10000 {
			return fmt.Sprintf("%04d", t.Year())
		}
	}
	return "No date"
}

// name is its file name, the last part only.
func (a immichAsset) name() string {
	n := path.Base(strings.ReplaceAll(a.OriginalFileName, `\`, "/"))
	if n == "." || n == "/" || n == ".." {
		return ""
	}
	return n
}

type immichAlbum struct {
	ID   string `json:"id"`
	Name string `json:"albumName"`
}

func (a immichAlbum) memSize() int {
	return 64 + len(a.ID) + len(a.Name)
}

// sane matches drive's album name limit (at most 200 characters) and bounds ID length.
func (a immichAlbum) sane() bool {
	name := strings.TrimSpace(a.Name)
	return len(a.ID) > 0 && len(a.ID) <= 256 && name != "" &&
		utf8.RuneCountInString(name) <= 200 && !strings.ContainsAny(name, "\x00\r\n")
}

// immichBase is where its API is, from what a person pastes: the address they open Immich at, with or
// without /api at its end.
func immichBase(address string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(address))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return nil, ErrBadAddress
	}
	u.RawQuery, u.Fragment = "", ""
	u.Path = strings.TrimSuffix(strings.TrimSuffix(u.Path, "/"), "/api")
	return u, nil
}

// ImmichWhat is what comes, asked when an import starts (the owner, 2026-12-09 and 2026-12-12). The photos
// and the videos come unless left out, so its zero value brings them and nothing more.
type ImmichWhat struct {
	Albums   bool // Immich's albums become albums here
	People   bool // the names of the people in them go to their faces here
	NoPhotos bool // its photos stay there (a live photo's moving part goes with its photo)
	NoVideos bool // its videos stay there
}

// wants is whether an asset of Immich's is one to bring: by its type, a photo when it says no other.
// A live photo's moving clip goes with its photo rather than with standalone videos.
func (w ImmichWhat) wants(a immichAsset) bool {
	if a.livePhoto {
		return !w.NoPhotos
	}
	if strings.EqualFold(a.Type, "VIDEO") {
		return !w.NoVideos
	}
	return !w.NoPhotos
}

// ImmichAll brings everything.
var ImmichAll = ImmichWhat{Albums: true, People: true}

// Immich checks the address and the key at once, so a wrong one is said before anything starts, then
// brings the person's photos and videos over in the background.
func (m *Manager) Immich(ctx context.Context, userID, rootID, address, key string, what ImmichWhat) error {
	u, err := immichBase(address)
	if err != nil {
		return err
	}
	if what.NoPhotos && what.NoVideos {
		return ErrImmichNothing
	}
	key = strings.TrimSpace(key)
	if key == "" {
		return ErrImmichNoKey
	}
	if strings.ContainsAny(key, "\r\n\x00") {
		return ErrImmichKey
	}
	run, j, err := m.begin(userID, "immich", u.Host)
	if err != nil {
		return err
	}
	c := &immich{client: m.client(u.Host), api: u.String() + "/api", key: key}
	if err := m.checked(ctx, run, userID, j, func(ctx context.Context) error {
		err := c.check(ctx)
		if errors.Is(err, ErrNotImmich) && u.Path != "" {
			// Pasted from a page of Immich's (…/photos): it is at the top of that host.
			c.api = (&url.URL{Scheme: u.Scheme, Host: u.Host}).String() + "/api"
			err = c.check(ctx)
		}
		return err
	}); err != nil {
		c.client.CloseIdleConnections()
		return err
	}
	go func() {
		defer c.client.CloseIdleConnections()
		m.end(userID, j, m.immichRun(run, c, userID, rootID, j, what))
	}()
	return nil
}

func (m *Manager) immichRun(ctx context.Context, c *immich, userID, rootID string, j *Job, what ImmichWhat) error {
	m.phase(j, "listing")
	all, err := c.assets(ctx)
	if err != nil {
		return err
	}
	n := 0
	for _, a := range all {
		if what.wants(a) {
			all[n] = a
			n++
		}
	}
	assets := all[:n]
	var albums []immichAlbum
	if what.Albums {
		if albums, err = c.albums(ctx); err != nil {
			return err
		}
	}
	files, bytes := 0, int64(0)
	for _, a := range assets {
		files++
		bytes += max(a.size(), 0)
	}
	m.totals(j, files, bytes)

	top, err := m.Drive.Mkdir(ctx, userID, rootID, immichFolder, true) // the one from last time, when there is one
	if err != nil {
		return err
	}
	m.mu.Lock()
	j.Folder = top.ID
	m.mu.Unlock()

	m.phase(j, "files")
	brought, err := m.immichFiles(ctx, c, userID, top.ID, j, assets)
	if err != nil {
		return err
	}

	if what.People {
		if err := m.immichPeople(ctx, c, userID, j, assets, brought); err != nil {
			return err
		}
	}

	if len(albums) == 0 {
		return nil
	}
	m.phase(j, "albums")
	mine := map[string]string{} // the person's albums by name: one from last time is added to, not made again
	if have, err := m.Drive.Albums(ctx, userID); err == nil {
		for _, a := range have {
			if a.Mine {
				mine[a.Name] = a.ID
			}
		}
	}
	for _, al := range albums {
		if err := ctx.Err(); err != nil {
			return err
		}
		in, err := c.albumAssets(ctx, al.ID)
		if err != nil {
			if errors.Is(err, context.Canceled) {
				return err
			}
			continue
		}
		var ids []string
		for _, id := range in {
			if n, ok := brought[id]; ok {
				ids = append(ids, n)
			}
		}
		if len(ids) == 0 || strings.TrimSpace(al.Name) == "" {
			continue
		}
		if id, ok := mine[al.Name]; ok {
			_, _, _ = m.Drive.AddToAlbum(ctx, userID, id, ids)
			continue
		}
		if made, err := m.Drive.CreateAlbum(ctx, userID, al.Name, ids); err == nil {
			mine[al.Name] = made.ID
		}
	}
	return nil
}

// atOnce is how many originals come at a time: one request each, so that many small photos do not wait for
// Immich one by one (the owner, 2026-12-09: "let it come fast"). Each waits mostly for a disk to say it has it, and a
// disk says so for several at once; not more, not to swamp a small server.
const atOnce = 8

// immichYear is a year's folder, and what is in it already: by name without a " (2)" that a second of the
// same name was given, and size, the IDs of those of that name and size.
type immichYear struct {
	id    string
	had   map[string][]string
	named map[string]bool // the names there, without a " (2)": one whose size Immich left out is asked for
}

func haveKey(name string, size int64) string {
	return names.Key(unnumbered(name)) + "\x00" + strconv.FormatInt(size, 10)
}

var numbered = regexp.MustCompile(`^(.+) \(\d+\)(\.[^.]*)?$`)

// unnumbered is a name as it was before a " (2)" made it free: "IMG_1 (2).jpg" was "IMG_1.jpg".
func unnumbered(name string) string {
	if m := numbered.FindStringSubmatch(name); m != nil {
		return m[1] + m[2]
	}
	return name
}

// immichFiles brings the photos and videos, a few at a time, each into its year's folder, and answers which
// file here each of Immich's is. What is there already from a run before, by name and size, is not brought
// again: two of the same name in a year, the second made "name (2)", are each found.
func (m *Manager) immichFiles(ctx context.Context, c *immich, userID, topID string, j *Job, assets []immichAsset) (map[string]string, error) {
	var mu sync.Mutex // years and brought
	years := map[string]*immichYear{}
	brought := map[string]string{} // Immich's id: ours
	yearOf := func(a immichAsset) *immichYear {
		mu.Lock()
		defer mu.Unlock()
		if y := years[a.year()]; y != nil {
			return y
		}
		made, err := m.Drive.Mkdir(ctx, userID, topID, a.year(), true)
		if err != nil {
			return nil
		}
		m.folder(j)
		y := &immichYear{id: made.ID, had: map[string][]string{}, named: map[string]bool{}}
		if had, err := m.Drive.List(ctx, userID, made.ID); err == nil {
			for _, n := range had {
				if !n.IsDir() {
					k := haveKey(n.Name, n.Size)
					y.had[k] = append(y.had[k], n.ID)
					y.named[names.Key(unnumbered(n.Name))] = true
				}
			}
		}
		years[a.year()] = y
		return y
	}
	// one brings one; an error back is one that ends the run.
	one := func(ctx context.Context, a immichAsset) error {
		name := a.name()
		if name == "" {
			m.progress(j, 0, 0, 1)
			m.lessToCome(j, a.size())
			return nil
		}
		y := yearOf(a)
		if y == nil {
			m.progress(j, 0, 0, 1)
			m.lessToCome(j, a.size())
			return nil
		}
		size := a.size()
		if size < 0 {
			// Immich can leave the size out: with one of that name there, its size is asked for, a byte's
			// worth, or every run brought it again as "name (2)" (the owner, 2026-12-12).
			mu.Lock()
			there := y.named[names.Key(unnumbered(name))]
			mu.Unlock()
			if there {
				if got, err := c.sizeOf(ctx, a.ID); err == nil {
					size = got
				} else if errors.Is(err, context.Canceled) || errors.Is(err, ErrImmichKey) {
					return err
				}
			}
		}
		if size >= 0 {
			mu.Lock()
			k := haveKey(name, size)
			if ids := y.had[k]; len(ids) > 0 {
				brought[a.ID], y.had[k] = ids[0], ids[1:] // brought before: not again
				mu.Unlock()
				m.had(j, size)
				return nil
			}
			mu.Unlock()
		}
		got := m.flow(j, nil)
		node, err := c.fetch(ctx, a.ID, func(r io.Reader, size int64) (drive.Node, error) {
			got.r = r
			return m.Drive.BringIn(ctx, userID, y.id, name, got, size, a.when())
		})
		if err != nil {
			got.dropped()
			if errors.Is(err, context.Canceled) || errors.Is(err, drive.ErrQuotaExceeded) || errors.Is(err, drive.ErrDiskFull) || errors.Is(err, ErrImmichKey) {
				return err // stopped, no room (every file would fail), or the key taken back meanwhile
			}
			m.lessToCome(j, a.size())
			return nil
		}
		mu.Lock()
		brought[a.ID] = node.ID
		mu.Unlock()
		if a.IsFavorite {
			_ = m.Drive.SetFavorite(ctx, userID, node.ID, true)
		}
		got.kept(node.Size)
		return nil
	}
	if err := inParallel(ctx, assets, one); err != nil {
		return nil, err
	}
	return brought, nil
}

// inParallel does each with atOnce at a time, in their order; the first error ends it, the others stopped.
func inParallel[T any](ctx context.Context, all []T, each func(context.Context, T) error) error {
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	work := make(chan T)
	var wg sync.WaitGroup
	var first error
	var once sync.Once
	for range atOnce {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for x := range work {
				if err := each(ctx, x); err != nil {
					once.Do(func() { first = err; stop() })
				}
			}
		}()
	}
give:
	for _, x := range all {
		select {
		case work <- x:
		case <-ctx.Done():
			break give
		}
	}
	close(work)
	wg.Wait()
	if first != nil {
		return first
	}
	return ctx.Err()
}

// immichPeople gives the faces of the photos brought (now or before) the names they have in Immich: where
// each face is, from Immich's faces of the photo; when the key may not read those, the names alone, which
// go to a photo's face only when it has one face and one name.
func (m *Manager) immichPeople(ctx context.Context, c *immich, userID string, j *Job, assets []immichAsset, brought map[string]string) error {
	var named []immichAsset
	for _, a := range assets {
		if _, ok := brought[a.ID]; ok && a.named() {
			named = append(named, a)
		}
	}
	if len(named) == 0 {
		return nil
	}
	m.phase(j, "people")
	var placed atomic.Bool
	placed.Store(true)
	return inParallel(ctx, named, func(ctx context.Context, a immichAsset) error {
		var hints []drive.FaceHint
		if placed.Load() {
			var faces few[immichFace]
			err := c.do(ctx, http.MethodGet, "/faces?id="+url.QueryEscape(a.ID), nil, &faces, 4<<20)
			switch {
			case errors.Is(err, context.Canceled):
				return err
			case errors.Is(err, ErrImmichKey):
				placed.Store(false) // a key made without "face.read": names without places from now on
			case err == nil:
				hints = facesNamed(faces)
			}
		}
		if len(hints) == 0 {
			for _, p := range a.People {
				if name := strings.TrimSpace(p.Name); name != "" && !p.IsHidden {
					hints = append(hints, drive.FaceHint{Name: name})
				}
			}
		}
		if err := m.Drive.HintFaces(ctx, userID, brought[a.ID], hints); err == nil && len(hints) > 0 {
			m.named(j)
		}
		return nil
	})
}

// facesNamed is the named faces of a photo, each where it is as a part of the picture.
func facesNamed(faces []immichFace) []drive.FaceHint {
	var out []drive.FaceHint
	for _, f := range faces {
		if f.Person == nil || f.Person.IsHidden || strings.TrimSpace(f.Person.Name) == "" || f.ImageWidth <= 0 || f.ImageHeight <= 0 {
			continue
		}
		x1, x2 := max(min(f.X1, f.X2), 0), min(max(f.X1, f.X2), f.ImageWidth)
		y1, y2 := max(min(f.Y1, f.Y2), 0), min(max(f.Y1, f.Y2), f.ImageHeight)
		if x2 <= x1 || y2 <= y1 {
			continue
		}
		out = append(out, drive.FaceHint{Name: strings.TrimSpace(f.Person.Name), Box: &[4]float64{
			x1 / f.ImageWidth, y1 / f.ImageHeight, (x2 - x1) / f.ImageWidth, (y2 - y1) / f.ImageHeight,
		}})
	}
	return out
}

// few is a list in an answer, with an end: of nothing but empty items, one takes a hundred times its size.
type few[T any] []T

const mostInAnswer = 2_000

func (l *few[T]) UnmarshalJSON(b []byte) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	if t, err := dec.Token(); err != nil || t == nil {
		return err
	} else if t != json.Delim('[') {
		return errors.New("not a list")
	}
	*l = nil
	for dec.More() {
		if len(*l) >= mostInAnswer {
			return ErrTooMany
		}
		var x T
		if err := dec.Decode(&x); err != nil {
			return err
		}
		*l = append(*l, x)
	}
	return nil
}

func skipJSONValue(dec *json.Decoder, depth int) error {
	if depth > maxJSONDepth {
		return ErrTooMany
	}
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	d, ok := tok.(json.Delim)
	if !ok {
		return nil
	}
	switch d {
	case '{':
		for dec.More() {
			if _, err := dec.Token(); err != nil {
				return err
			}
			if err := skipJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	case '[':
		for dec.More() {
			if err := skipJSONValue(dec, depth+1); err != nil {
				return err
			}
		}
		_, err := dec.Token()
		return err
	}
	return errors.New("unexpected json delimiter")
}

func decodeImmichPerson(dec *json.Decoder) (immichPerson, error) {
	var p immichPerson
	tok, err := dec.Token()
	if err != nil {
		return p, err
	}
	if tok == nil {
		return p, nil
	}
	if tok != json.Delim('{') {
		return p, errors.New("person is not an object")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return p, err
		}
		key, ok := kt.(string)
		if !ok {
			return p, errors.New("expected object key")
		}
		switch key {
		case "id":
			v, err := dec.Token()
			if err != nil {
				return p, err
			}
			if s, ok := v.(string); ok {
				p.ID = s
			} else if v != nil {
				return p, errors.New("bad person id")
			}
		case "name":
			v, err := dec.Token()
			if err != nil {
				return p, err
			}
			if s, ok := v.(string); ok {
				p.Name = s
			} else if v != nil {
				return p, errors.New("bad person name")
			}
		case "isHidden":
			v, err := dec.Token()
			if err != nil {
				return p, err
			}
			if b, ok := v.(bool); ok {
				p.IsHidden = b
			} else if v != nil {
				return p, errors.New("bad person isHidden")
			}
		default:
			if err := skipJSONValue(dec, 2); err != nil {
				return p, err
			}
		}
	}
	if _, err := dec.Token(); err != nil { // '}'
		return p, err
	}
	return p, nil
}

func decodeImmichAsset(dec *json.Decoder) (immichAsset, error) {
	var a immichAsset
	tok, err := dec.Token()
	if err != nil {
		return a, err
	}
	if tok == nil {
		return a, nil
	}
	if tok != json.Delim('{') {
		return a, errors.New("asset is not an object")
	}
	readStr := func(dst *string) error {
		v, err := dec.Token()
		if err != nil {
			return err
		}
		if s, ok := v.(string); ok {
			*dst = s
			return nil
		}
		if v == nil {
			return nil
		}
		return errors.New("expected string")
	}
	readBool := func(dst *bool) error {
		v, err := dec.Token()
		if err != nil {
			return err
		}
		if b, ok := v.(bool); ok {
			*dst = b
			return nil
		}
		if v == nil {
			return nil
		}
		return errors.New("expected bool")
	}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return a, err
		}
		key, ok := kt.(string)
		if !ok {
			return a, errors.New("expected object key")
		}
		switch key {
		case "id":
			err = readStr(&a.ID)
		case "originalFileName":
			err = readStr(&a.OriginalFileName)
		case "fileCreatedAt":
			err = readStr(&a.FileCreatedAt)
		case "localDateTime":
			err = readStr(&a.LocalDateTime)
		case "type":
			err = readStr(&a.Type)
		case "livePhotoVideoId":
			err = readStr(&a.LivePhotoVideoID)
		case "visibility":
			err = readStr(&a.Visibility)
		case "isFavorite":
			err = readBool(&a.IsFavorite)
		case "isTrashed":
			err = readBool(&a.IsTrashed)
		case "isOffline":
			err = readBool(&a.IsOffline)
		case "exifInfo":
			v, terr := dec.Token()
			if terr != nil {
				return a, terr
			}
			if v == nil {
				continue
			}
			if v != json.Delim('{') {
				return a, errors.New("exifInfo is not an object")
			}
			for dec.More() {
				ek, terr := dec.Token()
				if terr != nil {
					return a, terr
				}
				ekey, ok := ek.(string)
				if !ok {
					return a, errors.New("expected exif key")
				}
				if ekey == "fileSizeInByte" {
					ev, terr := dec.Token()
					if terr != nil {
						return a, terr
					}
					if num, ok := ev.(json.Number); ok {
						if sz, perr := num.Int64(); perr == nil {
							a.Exif = &struct {
								Size int64 `json:"fileSizeInByte"`
							}{Size: sz}
						}
					} else if ev != nil {
						return a, errors.New("bad fileSizeInByte")
					}
				} else if terr := skipJSONValue(dec, 2); terr != nil {
					return a, terr
				}
			}
			_, err = dec.Token() // '}'
		case "people":
			v, terr := dec.Token()
			if terr != nil {
				return a, terr
			}
			if v == nil {
				continue
			}
			if v != json.Delim('[') {
				return a, errors.New("people is not a list")
			}
			for dec.More() {
				if len(a.People) >= maxPeoplePerAsset {
					return a, ErrTooMany
				}
				p, perr := decodeImmichPerson(dec)
				if perr != nil {
					return a, perr
				}
				a.People = append(a.People, p)
			}
			_, err = dec.Token() // ']'
		default:
			err = skipJSONValue(dec, 1)
		}
		if err != nil {
			return a, err
		}
	}
	if _, err := dec.Token(); err != nil { // '}'
		return a, err
	}
	return a, nil
}

// doStream asks Immich's API, with the key, and streams its answer (up to most bytes) to parse.
func (c *immich) doStream(asked context.Context, method, at string, body any, most int64, parse func(*json.Decoder) error) error {
	ctx, cancel := context.WithTimeout(asked, answerWithin)
	defer cancel()
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.api+at, r)
	if err != nil {
		return ErrBadAddress
	}
	req.Header.Set("x-api-key", c.key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.client.Do(req)
	if err != nil {
		if errors.Is(err, ErrForbidden) || strings.Contains(err.Error(), ErrForbidden.Error()) {
			return ErrForbidden
		}
		if asked.Err() != nil {
			return asked.Err()
		}
		return ErrNotImmich
	}
	defer res.Body.Close()
	switch {
	case res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden:
		return ErrImmichKey
	case res.StatusCode != http.StatusOK && res.StatusCode != http.StatusCreated:
		return fmt.Errorf("%w (%s %s: %d)", ErrNotImmich, method, at, res.StatusCode)
	}
	dec := json.NewDecoder(io.LimitReader(res.Body, most))
	dec.UseNumber()
	if err := parse(dec); err != nil {
		if errors.Is(err, ErrTooMany) {
			return ErrTooMany
		}
		if asked.Err() != nil {
			return asked.Err()
		}
		return fmt.Errorf("%w: %v", ErrNotImmich, err)
	}
	return nil
}

// do asks Immich's API, with the key, and reads its answer, of at most that many bytes, into out.
func (c *immich) do(asked context.Context, method, at string, body, out any, most int64) error {
	return c.doStream(asked, method, at, body, most, func(dec *json.Decoder) error {
		return dec.Decode(out)
	})
}

// check is whether Immich answers there and takes the key: who it belongs to.
func (c *immich) check(ctx context.Context) error {
	var me struct {
		ID string `json:"id"`
	}
	if err := c.do(ctx, http.MethodGet, "/users/me", nil, &me, 64<<10); err != nil {
		return err
	}
	if me.ID == "" {
		return ErrNotImmich
	}
	return nil
}

// assets is all the person's photos and videos: the timeline's and the archived, not the trashed and not
// the locked folder's. A live photo's moving clip is kept beside its photo in the same year folder and
// follows NoPhotos rather than NoVideos.
func (c *immich) assets(ctx context.Context) ([]immichAsset, error) {
	var all []immichAsset
	seen := map[string]bool{}
	type liveLink struct {
		year string
		when int64
	}
	motion := map[string]liveLink{}
	budget := maxAssetBytes
	for _, visibility := range []string{"", "archive"} {
		got, err := c.search(ctx, map[string]any{"withExif": true, "withPeople": true, "withDeleted": false}, visibility, &budget)
		if err != nil {
			return nil, err
		}
		for _, a := range got {
			if seen[a.ID] || a.IsTrashed || a.IsOffline || a.ID == "" {
				continue
			}
			if a.Visibility == "locked" || a.Visibility == "hidden" {
				continue
			}
			seen[a.ID] = true
			if a.LivePhotoVideoID != "" {
				motion[a.LivePhotoVideoID] = liveLink{year: a.year(), when: a.when()}
			}
			all = append(all, a)
			if len(all) > maxItems {
				return nil, ErrTooMany
			}
		}
	}
	for i := range all {
		if link, ok := motion[all[i].ID]; ok {
			all[i].livePhoto = true
			all[i].livePhotoYear = link.year
			all[i].livePhotoWhen = link.when
		}
	}
	return all, nil
}

// search pages through POST /search/metadata: by page number, as every Immich answers, or by the cursor
// newer ones give instead. Assets are streamed one by one so sane(), maxPeoplePerAsset and budget
// apply before a page can accumulate in memory.
func (c *immich) search(ctx context.Context, body map[string]any, visibility string, budget *int) ([]immichAsset, error) {
	var all []immichAsset
	page := 1
	ask := map[string]any{"size": 1000, "page": page}
	for k, v := range body {
		ask[k] = v
	}
	if visibility != "" {
		ask["visibility"] = visibility
	}
	for pages := 0; ; pages++ {
		if pages > maxItems/1000+1 {
			return nil, ErrTooMany
		}
		var nextPage, nextCursor string
		err := c.doStream(ctx, http.MethodPost, "/search/metadata", ask, 64<<20, func(dec *json.Decoder) error {
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			if tok != json.Delim('{') {
				return errors.New("search response is not an object")
			}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return err
				}
				key, ok := kt.(string)
				if !ok {
					return errors.New("expected key")
				}
				if key != "assets" {
					if err := skipJSONValue(dec, 1); err != nil {
						return err
					}
					continue
				}
				at, err := dec.Token()
				if err != nil {
					return err
				}
				if at == nil {
					continue
				}
				if at != json.Delim('{') {
					return errors.New("assets is not an object")
				}
				for dec.More() {
					akt, err := dec.Token()
					if err != nil {
						return err
					}
					akey, ok := akt.(string)
					if !ok {
						return errors.New("expected assets key")
					}
					switch akey {
					case "items":
						it, err := dec.Token()
						if err != nil {
							return err
						}
						if it == nil {
							continue
						}
						if it != json.Delim('[') {
							return errors.New("items is not a list")
						}
						for dec.More() {
							a, err := decodeImmichAsset(dec)
							if err != nil {
								return err
							}
							if !a.sane() {
								continue
							}
							sz := a.memSize()
							if budget != nil && sz > *budget {
								return ErrTooMany
							}
							if budget != nil {
								*budget -= sz
							}
							all = append(all, a)
							if len(all) > maxItems {
								return ErrTooMany
							}
						}
						if _, err := dec.Token(); err != nil { // ']'
							return err
						}
					case "nextPage":
						v, err := dec.Token()
						if err != nil {
							return err
						}
						if s, ok := v.(string); ok {
							nextPage = s
						} else if num, ok := v.(json.Number); ok {
							nextPage = num.String()
						} else if v != nil {
							return errors.New("bad nextPage")
						}
					case "nextCursor":
						v, err := dec.Token()
						if err != nil {
							return err
						}
						if s, ok := v.(string); ok {
							nextCursor = s
						} else if v != nil {
							return errors.New("bad nextCursor")
						}
					default:
						if err := skipJSONValue(dec, 2); err != nil {
							return err
						}
					}
				}
				if _, err := dec.Token(); err != nil { // '}'
					return err
				}
			}
			_, err = dec.Token() // '}'
			return err
		})
		if err != nil {
			return nil, err
		}
		switch {
		case nextCursor != "":
			delete(ask, "page")
			ask["cursor"] = nextCursor
		case nextPage != "":
			var n int
			if _, err := fmt.Sscan(nextPage, &n); err != nil || n <= page || ask["cursor"] != nil {
				return all, nil // not a page after this one: taken as the end, never a loop
			}
			page = n
			ask["page"] = n
		default:
			return all, nil
		}
	}
}

func (c *immich) albums(ctx context.Context) ([]immichAlbum, error) {
	var out []immichAlbum
	kept := 0
	err := c.doStream(ctx, http.MethodGet, "/albums", nil, 64<<20, func(dec *json.Decoder) error {
		tok, err := dec.Token()
		if err != nil || tok == nil {
			return err
		}
		if tok != json.Delim('[') {
			return errors.New("albums is not a list")
		}
		for dec.More() {
			var al immichAlbum
			if err := dec.Decode(&al); err != nil {
				return err
			}
			if !al.sane() {
				continue
			}
			sz := al.memSize()
			if kept+sz > maxAlbumBytes {
				return ErrTooMany
			}
			kept += sz
			out = append(out, al)
		}
		_, err = dec.Token() // ']'
		return err
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// albumAssets is which of the person's photos are in an album, by Immich's ids.
func (c *immich) albumAssets(ctx context.Context, albumID string) ([]string, error) {
	budget := maxAssetBytes
	got, err := c.search(ctx, map[string]any{"albumIds": []string{albumID}, "withDeleted": false}, "", &budget)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(got))
	for _, a := range got {
		ids = append(ids, a.ID)
	}
	return ids, nil
}

// fetch downloads an original, as it was put into Immich.
// sizeOf asks how big an original is, by its first byte: the answer says how many there are in all.
func (c *immich) sizeOf(ctx context.Context, id string) (int64, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"/assets/"+url.PathEscape(id)+"/original", nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("x-api-key", c.key)
	req.Header.Set("Range", "bytes=0-0")
	res, err := c.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusUnauthorized:
		return 0, ErrImmichKey
	case http.StatusPartialContent:
		var from, to, all int64
		if _, err := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &from, &to, &all); err == nil && all >= 0 {
			return all, nil
		}
	case http.StatusOK:
		if res.ContentLength >= 0 {
			return res.ContentLength, nil // no ranges there: what it says of the whole, read no further
		}
	}
	return 0, fmt.Errorf("%s: no size", id)
}

func (c *immich) fetch(ctx context.Context, id string, store func(io.Reader, int64) (drive.Node, error)) (drive.Node, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.api+"/assets/"+url.PathEscape(id)+"/original", nil)
	if err != nil {
		return drive.Node{}, err
	}
	req.Header.Set("x-api-key", c.key)
	res, err := c.client.Do(req)
	if err != nil {
		return drive.Node{}, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusUnauthorized {
		return drive.Node{}, ErrImmichKey
	}
	if res.StatusCode != http.StatusOK {
		return drive.Node{}, fmt.Errorf("%s: %s", id, res.Status)
	}
	return store(res.Body, res.ContentLength) // -1 when it does not say
}
