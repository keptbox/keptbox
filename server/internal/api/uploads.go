package api

import (
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/names"
)

// Resumable uploads implement the tus 1.0.0 core protocol with the creation
// and termination extensions (https://tus.io/protocols/resumable-upload).
// Metadata keys: filename, parent_id, on_conflict (rename|replace|fail), mtime (milliseconds), locked (1: straight
// into the locked folder, ADR 0064; parent_id is then where it goes when it is taken out, and may be missing),
// once (1: the very same file there under the name already is this one, and no second is made).

const tusVersion = "1.0.0"

func tusHeaders(w http.ResponseWriter) {
	w.Header().Set("Tus-Resumable", tusVersion)
	w.Header().Set("Cache-Control", "no-store")
}

func (s *server) tusOptions(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	w.Header().Set("Tus-Version", tusVersion)
	w.Header().Set("Tus-Extension", "creation,termination")
	w.Header().Set("Tus-Max-Size", strconv.FormatInt(drive.MaxUploadSize, 10))
	w.WriteHeader(http.StatusNoContent)
}

func checkTus(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Tus-Resumable") != tusVersion {
		w.Header().Set("Tus-Version", tusVersion)
		writeError(w, http.StatusPreconditionFailed, "tus_version", "Tus-Resumable: 1.0.0 is required")
		return false
	}
	return true
}

// uploadDate reads the optional mtime of an upload: 0 when there is none. A day
// of slack allows for a clock that runs ahead.
func uploadDate(v string) (int64, bool) {
	if v == "" {
		return 0, true
	}
	ms, err := strconv.ParseInt(v, 10, 64)
	if err != nil || ms <= 0 || ms > time.Now().Add(24*time.Hour).UnixMilli() {
		return 0, false
	}
	return ms, true
}

func parseMetadata(h string) (map[string]string, error) {
	out := map[string]string{}
	for _, pair := range strings.Split(h, ",") {
		pair = strings.TrimSpace(pair)
		if pair == "" {
			continue
		}
		key, val, _ := strings.Cut(pair, " ")
		dec, err := base64.StdEncoding.DecodeString(strings.TrimSpace(val))
		if err != nil {
			return nil, errors.New("Upload-Metadata values must be base64")
		}
		// A name that cannot be read is told as such where names are looked at.
		if key != "filename" && oddText(string(dec)) {
			return nil, errors.New("Upload-Metadata has text that cannot be read")
		}
		out[key] = string(dec)
	}
	return out, nil
}

func (s *server) createUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	if !checkTus(w, r) {
		return
	}
	size, err := strconv.ParseInt(r.Header.Get("Upload-Length"), 10, 64)
	if err != nil || size < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "Upload-Length is required")
		return
	}
	meta, err := parseMetadata(r.Header.Get("Upload-Metadata"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", err.Error())
		return
	}
	// Older servers reject this mode instead of ignoring the condition.
	var rev int64
	if meta["on_conflict"] == "replace_if_match" || r.Header.Values("If-Match") != nil || meta["replaces"] != "" {
		switch meta["on_conflict"] {
		case "replace", "replace_if_match":
			meta["on_conflict"] = "replace"
		default:
			writeError(w, 400, "bad_request", "If-Match needs a replacement upload")
			return
		}
		var ok bool
		if rev, ok = ifMatch(w, r); !ok {
			return
		}
		if rev <= 0 || len(r.Header.Values("If-Match")) != 1 {
			writeError(w, 400, "bad_request", "Send one positive revision")
			return
		}
	}
	locked := meta["locked"] == "1"
	if meta["locked"] != "" && !locked {
		writeError(w, http.StatusBadRequest, "bad_request", "locked is 1 or left out")
		return
	}
	album := meta["album"]
	if album != "" {
		if album, err = names.Clean(album); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	once := meta["once"] == "1"
	if meta["once"] != "" && !once {
		writeError(w, http.StatusBadRequest, "bad_request", "once is 1 or left out")
		return
	}
	if locked && meta["on_conflict"] == "replace" {
		writeError(w, http.StatusBadRequest, "bad_request", "an upload into the locked folder replaces nothing")
		return
	}
	if !locked { // that is the person's own always, whoever's folder is named
		r = s.asMember(r, meta["parent_id"])
	}
	// A member adds only with that right, and writes over a file only with the right to change (K712).
	if !may(r, canAdd) {
		notAllowed(w, "add")
		return
	}
	if meta["on_conflict"] == "replace" && !may(r, canChange) {
		notAllowed(w, "replace files")
		return
	}
	user := userFrom(r.Context())
	date, ok := uploadDate(meta["mtime"])
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "mtime must be a time in milliseconds, not in the future")
		return
	}
	var u drive.Upload
	if locked {
		u, err = s.Drive.CreateLockedUpload(r.Context(), user.ID, meta["parent_id"], meta["filename"], size)
	} else if rev > 0 {
		u, err = s.Drive.ReplaceUpload(r.Context(), user.ID, meta["parent_id"], meta["filename"], size, meta["replaces"], rev)
	} else {
		u, err = s.Drive.CreateUpload(r.Context(), user.ID, meta["parent_id"], meta["filename"], size, meta["on_conflict"])
	}
	if id := u.ID; err == nil && date > 0 {
		if u, err = s.Drive.SetUploadDate(r.Context(), u, date); err != nil {
			s.Drive.CancelUpload(context.WithoutCancel(r.Context()), user.ID, id) // nobody knows of it: it would keep its room for a week
		}
	}
	if id := u.ID; err == nil && once {
		if u, err = s.Drive.SetUploadOnce(r.Context(), u); err != nil {
			s.Drive.CancelUpload(context.WithoutCancel(r.Context()), user.ID, id)
		}
	}
	if id := u.ID; err == nil && meta["album"] != "" && !locked {
		if u, err = s.Drive.SetUploadAlbum(r.Context(), u, album); err != nil {
			s.Drive.CancelUpload(context.WithoutCancel(r.Context()), user.ID, id)
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/uploads/"+u.ID)
	w.Header().Set("Upload-Offset", "0")
	if size == 0 {
		_, n, err := s.Drive.WriteUpload(r.Context(), user.ID, u.ID, 0, http.NoBody)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		w.Header().Set("Kept-Node-Id", n.ID)
	} else {
		onItsWay(w)
	}
	w.WriteHeader(http.StatusCreated)
}

// ownUpload gives the upload in the path if this request may go on with it: not one a stranger started
// through a link, and in a shared folder only the member's own (review S3).
func (s *server) ownUpload(r *http.Request) (drive.Upload, error) {
	u, err := s.Drive.GetUpload(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		return drive.Upload{}, err
	}
	if u.LinkID != "" {
		return drive.Upload{}, drive.ErrNotFound
	}
	if scope := scopeFrom(r.Context()); scope != nil && u.StartedBy != scope.person {
		return drive.Upload{}, drive.ErrNotFound
	}
	return u, nil
}

// mayGoOn says whether a member may still send what they started (K1783, audit A6): the rights asked for
// when it began, as they are now. The owner taking them away stops it; cancelling stays possible.
func (s *server) mayGoOn(ctx context.Context, u drive.Upload) error {
	now, err := s.rightsNow(ctx)
	if err != nil {
		return err
	}
	if !now.Add {
		return errMayNotAdd
	}
	if u.OnConflict == "replace" && !now.Change {
		return errMayNotReplace
	}
	return nil
}

func (s *server) uploadOffset(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	u, err := s.ownUpload(r)
	if err != nil {
		w.WriteHeader(http.StatusNotFound) // HEAD: no body
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Received, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(u.Size, 10))
	w.WriteHeader(http.StatusOK)
}

// uploadBody is a request's body that another request may end (drive.Interrupter).
type uploadBody struct {
	io.Reader
	w http.ResponseWriter
}

func (b uploadBody) Interrupt() { http.NewResponseController(b.w).SetReadDeadline(time.Unix(1, 0)) }

func (s *server) writeUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	if !checkTus(w, r) {
		return
	}
	if r.Header.Get("Content-Type") != "application/offset+octet-stream" {
		writeError(w, http.StatusUnsupportedMediaType, "bad_content_type", "Content-Type must be application/offset+octet-stream")
		return
	}
	offset, err := strconv.ParseInt(r.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || offset < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "Upload-Offset is required")
		return
	}
	own, err := s.ownUpload(r)
	if err == nil {
		err = s.mayGoOn(r.Context(), own)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	ctx := drive.WhileAllowed(r.Context(), func(ctx context.Context) error { return s.mayGoOn(ctx, own) })
	u, n, err := s.Drive.WriteUpload(ctx, userFrom(r.Context()).ID, r.PathValue("id"), offset, uploadBody{r.Body, w})
	if u.ID != "" {
		w.Header().Set("Upload-Offset", strconv.FormatInt(u.Received, 10))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n != nil {
		w.Header().Set("Kept-Node-Id", n.ID)
	} else {
		onItsWay(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

// onItsWay says that the answer promises nothing yet, and need not wait for the disk (ADR 0134): a file that has not all come. Should the
// power go, whoever sends it is told that it is not known, and begins again.
func onItsWay(w http.ResponseWriter) {
	for {
		if rec, ok := w.(*statusRecorder); ok {
			rec.settle = nil
			return
		}
		inner, ok := w.(interface{ Unwrap() http.ResponseWriter })
		if !ok {
			return
		}
		w = inner.Unwrap()
	}
}

func (s *server) cancelUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	if !checkTus(w, r) {
		return
	}
	if _, err := s.ownUpload(r); err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Drive.CancelUpload(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
