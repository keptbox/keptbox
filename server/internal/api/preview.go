package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/preview"
	"github.com/keptbox/keptbox/server/internal/share"
	"github.com/keptbox/keptbox/server/internal/tags"
)

// sandboxCSP is sent with every response that carries user-controlled
// content: even if a browser were to render it, it could not run script.
const sandboxCSP = "default-src 'none'; style-src 'unsafe-inline'; sandbox"

// attachment builds a Content-Disposition that always downloads, even if the
// name cannot be encoded.
func attachment(name string) string {
	if v := mime.FormatMediaType("attachment", map[string]string{"filename": name}); v != "" {
		return v
	}
	return "attachment"
}

// thumbnail serves a file's picture. With find, one made before is served without opening the file: a screen
// of a grid is dozens of them, and the files may be on a slow disk, busy with a backup (ADR 0052).
func (s *server) thumbnail(open opener, find func(r *http.Request) (drive.Node, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serveThumbnail(w, r, open, find, noCount) }
}

// details is what a photo or video says about itself, for its info panel: read from the file each time, never
// kept, so the file is the only place it lives.
func (s *server) details(open opener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, n, err := open(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer f.Close()
		d, err := s.Drive.Details(r.Context(), f, n)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}
}

func (s *server) ownerNode(r *http.Request) (drive.Node, error) {
	return s.Drive.Get(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}

// An opener finds and opens the file a request is about: for the owner, or
// through a share link.
type opener func(r *http.Request) (*os.File, drive.Node, error)

// A counter records that content is being handed out (share-link download
// limits); it may refuse.
type counter func(w http.ResponseWriter, r *http.Request) error

func noCount(http.ResponseWriter, *http.Request) error { return nil }

func (s *server) ownerOpen(r *http.Request) (*os.File, drive.Node, error) {
	return s.Drive.Open(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}

func (s *server) trashOpen(r *http.Request) (*os.File, drive.Node, error) {
	return s.Drive.OpenTrashed(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}

// The same checks as the openers below and beside them (linkOpen, albumOpen, trashOpen), without the file.
func (s *server) trashedNode(r *http.Request) (drive.Node, error) {
	return s.Drive.Trashed(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
}

func (s *server) albumNode(r *http.Request) (drive.Node, error) {
	return s.Drive.AlbumItem(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), r.PathValue("id"))
}

func (s *server) linkNode(r *http.Request) (drive.Node, error) {
	l := linkFrom(r.Context())
	if !l.AllowDownload {
		return drive.Node{}, share.ErrNotAllowed
	}
	n, _, err := s.linkGet(r, l, r.PathValue("id"))
	return n, err
}

func (s *server) serveThumbnail(w http.ResponseWriter, r *http.Request, open opener, find func(r *http.Request) (drive.Node, error), count counter) {
	size := 256
	if v := r.URL.Query().Get("size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || !preview.ValidSize(n) {
			writeError(w, http.StatusBadRequest, "bad_request", fmt.Sprintf("size must be one of %v", preview.Sizes))
			return
		}
		size = n
	}
	if find != nil {
		n, err := find(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if made, ok := s.Preview.Ready(r.Context(), fmt.Sprintf("%s-%d", n.ID, n.Rev), size); ok {
			s.sendThumbnail(w, r, n, size, made, count)
			return
		}
	}
	f, n, err := open(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()

	key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
	thumb, err := s.Preview.Thumbnail(r.Context(), key, size, f)
	// A video or a PDF that nobody made a picture of yet: the server makes one where it has ffmpeg or
	// pdftoppm (K115), whichever way the file came.
	// Not of a picture that says it is a film and is too large to open: that is known already.
	if mime := mimeOf(n); err != nil && !errors.Is(err, preview.ErrTooLarge) && s.Preview.CanFrame(n.Name, mime) && s.Preview.Frame(r.Context(), key, n.Name, mime, f) == nil {
		thumb, err = s.Preview.Thumbnail(r.Context(), key, size, f)
	}
	// A song: the picture inside the file (ADR 0077).
	if err != nil && drive.Category(mimeOf(n), n.Name) == drive.CategoryAudio {
		thumb, err = s.Preview.Inside(r.Context(), key, size, func() []byte { return tags.Picture(f) })
	}
	// A Blender file: the small picture that Blender saved in it (ADR 0111).
	if err != nil && strings.EqualFold(path.Ext(n.Name), ".blend") {
		thumb, err = s.Preview.Inside(r.Context(), key, size, func() []byte {
			if _, err := f.Seek(0, io.SeekStart); err != nil {
				return nil
			}
			return preview.BlendPicture(f)
		})
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.sendThumbnail(w, r, n, size, thumb, count)
}

func (s *server) sendThumbnail(w http.ResponseWriter, r *http.Request, n drive.Node, size int, made string, count counter) {
	out, err := os.Open(made)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer out.Close()
	if err := count(w, r); err != nil {
		s.fail(w, r, err)
		return
	}

	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("ETag", fmt.Sprintf(`"%s-%d-%d"`, n.ID, n.Rev, size))
	// The web app asks with ?v=<rev>, so a changed file has a new URL and the
	// thumbnail can be cached for good. Without it, revalidate.
	if r.URL.Query().Get("v") == strconv.FormatInt(n.Rev, 10) {
		h.Set("Cache-Control", "private, max-age=31536000, immutable")
		h.Add("Vary", "Cookie") // for this session only: after signing out the browser asks again, and is told no
	} else {
		h.Set("Cache-Control", "private, no-cache")
	}
	if fromLocked(r.Context()) {
		h.Set("Cache-Control", "no-store")
	}
	http.ServeContent(w, r, "", time.UnixMilli(n.Mtime), out)
}

// madeByBrowser reports whether thumbnails of this file come from the owner's
// browser or phone: the server has no video or PDF decoders (ADR 0006), and none
// for the photos of an iPhone, which its own app reads (ADR 0088). 3D models are drawn by the browser alone (ADR 0111).
func madeByBrowser(n drive.Node) bool {
	mime := ""
	if n.Mime != nil {
		mime = *n.Mime
	}
	return drive.Category(mime, n.Name) == drive.CategoryVideos || mime == "application/pdf" ||
		strings.EqualFold(path.Ext(n.Name), ".pdf") || slices.Contains([]string{".heic", ".heif", ".avif", ".glb", ".gltf", ".obj", ".stl"}, strings.ToLower(path.Ext(n.Name)))
}

// putThumbnail stores a picture the owner's browser or phone made of what the server cannot read.
// rev says which version it shows: if the file has changed since, it is refused.
func (s *server) putThumbnail(open opener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.storeThumbnail(w, r, open) }
}

func (s *server) storeThumbnail(w http.ResponseWriter, r *http.Request, open opener) {
	f, n, err := open(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	f.Close()
	if !madeByBrowser(n) {
		s.fail(w, r, preview.ErrUnsupported)
		return
	}
	if r.URL.Query().Get("rev") != strconv.FormatInt(n.Rev, 10) {
		writeError(w, http.StatusConflict, "conflict", "the file has changed")
		return
	}
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, preview.MaxBrowserThumbnail))
	if err != nil {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "thumbnail too large")
		return
	}
	if !allowedStill(w, r) {
		return
	}
	// A member gives a picture to what has none (their own new upload) with the right to add; replacing
	// one the others see takes the right to change (review S1, K712). Asked now that the picture is here:
	// however slowly it came, another's may have come before it.
	rights, err := s.rightsNow(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if has := s.Preview.HasThumbnail(fmt.Sprintf("%s-%d", n.ID, n.Rev)); (has && !rights.Change) || (!has && !rights.Add) {
		notAllowed(w, "change previews")
		return
	}
	if err := s.Preview.StoreThumbnail(r.Context(), fmt.Sprintf("%s-%d", n.ID, n.Rev), data); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Drive.PreviewArrived(r.Context(), n.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// text returns the start of a text file as plain text. It shows content,
// so for share links it counts as a download.
func (s *server) text(open opener, count counter, signedIn bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serveText(w, r, open, count, signedIn) }
}

func (s *server) serveText(w http.ResponseWriter, r *http.Request, open opener, count counter, signedIn bool) {
	f, n, err := open(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	if err := count(w, r); err != nil {
		s.fail(w, r, err)
		return
	}
	text, truncated, bom, err := preview.ReadText(f)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("Cache-Control", "private, no-cache")
	if truncated {
		h.Set("Kept-Truncated", "true")
	}
	if bom {
		h.Set("Kept-UTF8-BOM", "true")
	}
	// Replacement uploads require both add and change rights. A vault item never: an editor would write plain
	// text over sealed bytes, which the vault could then never open (2026-12-20). Not known, no hint.
	if signedIn && !truncated && may(r, canAdd) && may(r, canChange) && !s.sealed(r, n) {
		h.Set("Kept-Can-Edit", "true")
	}
	io.WriteString(w, text)
}

// archiveFile opens the archive and takes a worker slot. The caller closes
// the file and calls release as soon as the CPU-heavy part is done.
func (s *server) archiveFile(w http.ResponseWriter, r *http.Request, open opener) (f *os.File, kind string, release func(), ok bool) {
	f, n, err := open(r)
	if err != nil {
		s.fail(w, r, err)
		return nil, "", nil, false
	}
	kind = preview.Kind(n.Name)
	if kind == "" {
		f.Close()
		s.fail(w, r, preview.ErrNotArchive)
		return nil, "", nil, false
	}
	release, err = s.Preview.Limit(r.Context())
	if err != nil {
		f.Close()
		return nil, "", nil, false // client went away while waiting
	}
	return f, kind, release, true
}

func (s *server) archiveList(open opener) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serveArchiveList(w, r, open) }
}

func (s *server) serveArchiveList(w http.ResponseWriter, r *http.Request, open opener) {
	f, n, err := open(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	kind := preview.Kind(n.Name)
	if kind == "" {
		s.fail(w, r, preview.ErrNotArchive)
		return
	}
	w.Header().Set("Cache-Control", "private, no-cache")
	key := fmt.Sprintf("%s-%d", n.ID, n.Rev)
	if l, ok := s.Preview.Listings.Get(key); ok {
		writeJSON(w, http.StatusOK, l)
		return
	}
	release, err := s.Preview.Limit(r.Context())
	if err != nil {
		return // the client went away while waiting
	}
	defer release()
	l, err := preview.List(f, kind)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Preview.Listings.Put(key, l)
	writeJSON(w, http.StatusOK, l)
}

// inlineEntryTypes are what a file inside an archive may be shown as, by its
// extension: nothing that can run. Everything else stays a download.
var inlineEntryTypes = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".png": "image/png", ".gif": "image/gif", ".webp": "image/webp", ".bmp": "image/bmp", ".avif": "image/avif",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".webm": "video/webm",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".ogg": "audio/ogg", ".oga": "audio/ogg", ".opus": "audio/ogg", ".flac": "audio/flac", ".wav": "audio/wav",
}

// archiveEntry streams one file out of an archive. Nothing is written to disk
// and nothing that can run is rendered by the browser. With ranges, a player can
// move through a song or a film. Share links go without: each of their requests
// counts as a download, so moving through a film would use the link up.
func (s *server) archiveEntry(open opener, count counter, ranges bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { s.serveArchiveEntry(w, r, open, count, ranges) }
}

// entrySeeker lets http.ServeContent, which parses ranges and answers them, read
// a stream that can only go forward: a compressed file has no way to jump, so
// reaching a position means unpacking everything before it. That work takes a
// worker slot, like any other unpacking, and stops when the client goes away:
// players drop requests all the time while someone moves through a film.
type entrySeeker struct {
	ctx      context.Context
	r        io.Reader
	size     int64
	pos      int64 // where the stream is
	wanted   int64 // where the next read should start
	takeSlot func(context.Context) (func(), error)
}

func (e *entrySeeker) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekStart:
		e.wanted = offset
	case io.SeekCurrent:
		e.wanted += offset
	case io.SeekEnd:
		e.wanted = e.size + offset
	}
	return e.wanted, nil
}

func (e *entrySeeker) Read(p []byte) (int, error) {
	if e.wanted < e.pos {
		return 0, errors.New("archive entries cannot go backwards")
	}
	if e.wanted > e.pos {
		if err := e.skip(); err != nil {
			return 0, err
		}
	}
	if err := e.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := e.r.Read(p)
	e.pos += int64(n)
	e.wanted = e.pos
	return n, err
}

func (e *entrySeeker) skip() error {
	release, err := e.takeSlot(e.ctx)
	if err != nil {
		return err
	}
	defer release()
	buf := make([]byte, 256<<10)
	for e.pos < e.wanted {
		if err := e.ctx.Err(); err != nil {
			return err
		}
		n, err := e.r.Read(buf[:min(int64(len(buf)), e.wanted-e.pos)])
		e.pos += int64(n)
		if err != nil {
			return err // the archive holds less than it said
		}
	}
	return nil
}

func (s *server) serveArchiveEntry(w http.ResponseWriter, r *http.Request, open opener, count counter, ranges bool) {
	entry := r.URL.Query().Get("path")
	if entry == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "path is required")
		return
	}
	f, kind, release, ok := s.archiveFile(w, r, open)
	if !ok {
		return
	}
	defer f.Close()
	rc, size, err := preview.OpenEntry(f, kind, entry)
	if err == nil {
		if cerr := count(w, r); cerr != nil {
			rc.Close()
			err = cerr
		}
	}
	release() // streaming is paced by the client; do not hold a worker slot for it
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer rc.Close()

	name := path.Base(strings.ReplaceAll(entry, `\`, "/"))
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	if name == "" || name == "." || name == "/" {
		name = "file"
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", attachment(name))
	if t, ok := inlineEntryTypes[strings.ToLower(path.Ext(name))]; ok && r.URL.Query().Get("inline") != "" {
		h.Set("Content-Type", t)
		h.Set("Content-Disposition", "inline")
	}
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("Cache-Control", "private, no-cache")
	if ranges {
		// Several ranges at once could ask to go backwards, and no player does that.
		if strings.Contains(r.Header.Get("Range"), ",") {
			r.Header.Del("Range")
		}
		// A body that ends early is cut off: less than Content-Length arrives.
		defer watched(w, r)()
		http.ServeContent(w, r, "", time.Time{}, &entrySeeker{ctx: r.Context(), r: rc, size: size, takeSlot: s.Preview.Limit})
		return
	}
	h.Set("Content-Length", strconv.FormatInt(size, 10))
	defer watched(w, r)()
	if _, err := io.Copy(w, rc); err != nil {
		s.Log.Warn("archive entry stream failed", "path", entry, "err", err)
		// Headers are sent: end the connection abnormally so the client sees a
		// failed download rather than a file that looks complete but is short.
		panic(http.ErrAbortHandler)
	}
}

func mimeOf(n drive.Node) string {
	if n.Mime == nil {
		return ""
	}
	return *n.Mime
}

// sealed: the node is the vault's, or that could not be found out. Only ever a reason to offer less.
func (s *server) sealed(r *http.Request, n drive.Node) bool {
	sealed, err := s.Drive.Sealed(r.Context(), n.OwnerID, n.ID)
	return err != nil || sealed
}

// editPicture turns or cuts a photo. The result is a new version of the same file, so it keeps its place in albums, its
// heart and its links, and the one before is among the older versions (ADR 0066). It keeps its date too: a photo does
// not go to today because it was turned.
func (s *server) editPicture(w http.ResponseWriter, r *http.Request) {
	rev, ok := ifMatch(w, r)
	if !ok {
		return
	}
	var in struct {
		Turns int           `json:"turns"`
		Crop  *preview.Crop `json:"crop"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	user := userFrom(r.Context()).ID
	f, n, err := s.ownerOpen(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	if n.Rev != rev || n.ParentID == nil {
		s.fail(w, r, drive.ErrStale)
		return
	}
	release, err := s.Preview.Limit(r.Context()) // a picture decoded, a few at a time
	if err != nil {
		return // the client went away while waiting
	}
	made, err := preview.Edit(r.Context(), f, in.Turns, in.Crop)
	release()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := drive.AsEdit(context.WithoutCancel(r.Context())) // begun, it is finished, also with the client gone
	u, err := s.Drive.ReplaceUpload(ctx, user, *n.ParentID, n.Name, int64(len(made)), n.ID, rev)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	_, done, err := s.Drive.WriteUpload(ctx, user, u.ID, 0, bytes.NewReader(made))
	if err != nil || done == nil {
		if gone := s.Drive.CancelUpload(ctx, user, u.ID); gone != nil && !errors.Is(gone, drive.ErrNotFound) {
			slog.Warn("could not take back an edit that failed", "err", gone)
		}
		if err == nil {
			err = errors.New("the edited picture was not taken whole")
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, done)
}
