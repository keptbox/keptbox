package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// ifMatch reads the revision a change is based on from If-Match.
func ifMatch(w http.ResponseWriter, r *http.Request) (int64, bool) {
	v := strings.Trim(strings.TrimPrefix(r.Header.Get("If-Match"), "W/"), `"`)
	if v == "" {
		writeError(w, http.StatusPreconditionRequired, "rev_required", "send If-Match with the revision you are changing")
		return 0, false
	}
	rev, err := strconv.ParseInt(v, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "If-Match must be a revision number")
		return 0, false
	}
	return rev, true
}

func (s *server) getNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.Drive.Get(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	one, err := s.Drive.WithFolderSizes(r.Context(), userFrom(r.Context()).ID, []drive.Node{n})
	marked, err := s.withFavorites(r, one, err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, marked[0])
}

func (s *server) listChildren(w http.ResponseWriter, r *http.Request) {
	// A part of it, with ?limit= (and ?offset=): the first part shows at once in a very big folder (K819).
	var items []drive.Node
	var err error
	total := -1
	if l := r.URL.Query().Get("limit"); l != "" {
		limit, lerr := strconv.Atoi(l)
		offset, oerr := strconv.Atoi(r.URL.Query().Get("offset"))
		if r.URL.Query().Get("offset") == "" {
			offset, oerr = 0, nil
		}
		if lerr != nil || oerr != nil || limit < 1 || limit > 5000 || offset < 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit is 1 to 5000, offset 0 or more")
			return
		}
		items, total, err = s.Drive.ListPage(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), offset, limit)
	} else {
		items, err = s.Drive.List(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	}
	if err == nil {
		items, err = s.Drive.WithDurations(r.Context(), items)
	}
	items, err = s.withSongs(r, items, err)
	if err == nil {
		// Never long: the sizes not worked out in time come from /folder-sizes (K902).
		items, err = s.Drive.WithFolderSizesIn(r.Context(), userFrom(r.Context()).ID, items, sizeBudget)
	}
	items, err = s.withFavorites(r, items, err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if total >= 0 {
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) nodePath(w http.ResponseWriter, r *http.Request) {
	// A member sees the path from the shared folder down, nothing of the owner's above it.
	var path []drive.Node
	var err error
	if scope := scopeFrom(r.Context()); scope != nil {
		path, err = s.Drive.PathWithin(r.Context(), userFrom(r.Context()).ID, scope.root, r.PathValue("id"))
	} else {
		path, err = s.Drive.Path(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": path})
}

func (s *server) createChild(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name    string `json:"name"`
		Kind    string `json:"kind"`
		ExistOK bool   `json:"exist_ok"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.Kind != "dir" {
		writeError(w, http.StatusBadRequest, "bad_request", `kind must be "dir"; upload files through /api/v1/uploads`)
		return
	}
	n, err := s.Drive.Mkdir(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.Name, in.ExistOK)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *server) updateNode(w http.ResponseWriter, r *http.Request) {
	rev, ok := ifMatch(w, r)
	if !ok {
		return
	}
	var in drive.Change
	if !readJSON(w, r, &in) {
		return
	}
	if isSharedRoot(r) {
		notOwner(w)
		return
	}
	if in.ParentID != nil && !s.inScope(r, *in.ParentID) {
		s.fail(w, r, drive.ErrNotFound)
		return
	}
	if in.ParentID != nil && !s.mayPutIn(r.Context(), scopeFrom(r.Context()), *in.ParentID) {
		notAllowed(w, "add")
		return
	}
	if !s.notVaultFolder(w, r) {
		return
	}
	n, err := s.Drive.Update(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), rev, in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *server) trashNode(w http.ResponseWriter, r *http.Request) {
	rev, ok := ifMatch(w, r)
	if !ok {
		return
	}
	if isSharedRoot(r) {
		notOwner(w)
		return
	}
	if !s.notVaultFolder(w, r) {
		return
	}
	if err := s.Drive.TrashChecked(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), rev, r.URL.Query().Get("empty_only") == "true"); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// errMayNotDelete is a member's delete in a shared folder where they may not delete, among many (K1770).
var errMayNotDelete = errors.New("you may not delete in this folder")

// trashMany moves many to the trash at once (K1770): what may not go is said for each, and stops nothing
// else. In a folder shared with the person, those go as its owner's when the person may delete there, as
// one at a time would; the shared folder itself and the vault's folder never go.
func (s *server) trashMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []drive.TrashItem `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > 10000 {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 at a time")
		return
	}
	ctx, user := r.Context(), userFrom(r.Context())
	type refusal struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	refused := []refusal{}
	say := func(id string, err error) {
		code, message := s.errorCode(r, err)
		refused = append(refused, refusal{ID: id, Code: code, Message: message})
	}
	var mine []drive.TrashItem
	for _, it := range in.Items {
		if vault, err := s.Drive.IsVaultFolder(ctx, user.ID, it.ID); err == nil && vault {
			say(it.ID, drive.ErrVaultFolder) // as one at a time (review D1)
			continue
		}
		mine = append(mine, it)
	}
	trashed, left, err := s.Drive.TrashMany(ctx, user.ID, mine)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	revs := map[string]int64{}
	for _, it := range in.Items {
		revs[it.ID] = it.Rev
	}
	byOwner := map[string][]drive.TrashItem{}
	for _, f := range left {
		if errors.Is(f.Err, drive.ErrNotFound) {
			owner, _, rights, ok, err := s.Drive.SharedScopeRole(ctx, user.ID, f.ID)
			switch {
			case err == nil && ok && rights.Root:
				say(f.ID, errOnlyOwner)
				continue
			case err == nil && ok && rights.Delete:
				byOwner[owner] = append(byOwner[owner], drive.TrashItem{ID: f.ID, Rev: revs[f.ID]})
				continue
			case err == nil && ok:
				say(f.ID, errMayNotDelete)
				continue
			}
		}
		say(f.ID, f.Err)
	}
	for owner, items := range byOwner {
		went, notThere, err := s.Drive.TrashMany(drive.WithActor(ctx, user.ID), owner, items)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		trashed = append(trashed, went...)
		for _, f := range notThere {
			say(f.ID, f.Err)
		}
	}
	if trashed == nil {
		trashed = []string{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"trashed": trashed, "refused": refused})
}

// notVaultFolder refuses a change to the vault's folder itself (review D1); it answers false after
// writing why.
func (s *server) notVaultFolder(w http.ResponseWriter, r *http.Request) bool {
	is, err := s.Drive.IsVaultFolder(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err == nil && is {
		err = drive.ErrVaultFolder
	}
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	return true
}

// copySide says whose node id is for a copy: the person's own, or the owner's of a shared folder they
// are in. As the target (adding), a member needs the right to add there.
func (s *server) copySide(r *http.Request, me, id string, adding bool) (string, error) {
	if _, err := s.Drive.Get(r.Context(), me, id); err == nil {
		return me, nil
	} else if !errors.Is(err, drive.ErrNotFound) {
		return "", err
	}
	owner, _, rights, ok, err := s.Drive.SharedScopeRole(r.Context(), me, id)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", drive.ErrNotFound
	}
	if adding && !rights.Add {
		return "", errNotAllowed
	}
	return owner, nil
}

// whileReached has a copy of id, which is from's, into to's folder parentID end once me may not see the one or add to the other any more.
func (s *server) whileReached(ctx context.Context, me, from, id, to, parentID string) context.Context {
	return drive.CopyWhile(ctx, func(ctx context.Context) error {
		if from != me {
			if err := s.stillMember(me, from, id)(ctx); err != nil {
				return err
			}
		}
		if to != me {
			owner, _, rights, ok, err := s.Drive.SharedScopeRole(ctx, me, parentID)
			if err != nil {
				return err
			}
			if !ok || owner != to {
				return drive.ErrNotFound
			}
			if !rights.Add {
				return errNotAllowed
			}
		}
		return nil
	})
}

func (s *server) listTrash(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.ListTrash(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	shown, total, paged, ok := part(w, r, items) // a big trash in parts (K901)
	if !ok {
		return
	}
	if paged {
		writeJSON(w, http.StatusOK, map[string]any{"items": shown, "total": total, "keep_days": s.Config.TrashDays})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "keep_days": s.Config.TrashDays})
}

// sizeBudget is how long a listing waits for its folders' sizes before it goes without (K902).
var sizeBudget = 150 * time.Millisecond

// searchAll is the most a search gives, or looks at to find those of the kind that is asked for.
const searchAll = 500

// folderSizes gives the sizes of a folder's folders, for a listing that went without (K902).
func (s *server) folderSizes(w http.ResponseWriter, r *http.Request) {
	owner := userFrom(r.Context()).ID
	items, err := s.Drive.List(r.Context(), owner, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	var dirs []string
	for _, n := range items {
		if n.IsDir() {
			dirs = append(dirs, n.ID)
		}
	}
	sizes, err := s.Drive.FolderSizes(r.Context(), owner, dirs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sizes": sizes})
}

// trashChildren lists a folder in the trash, or inside one (K815).
func (s *server) trashChildren(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.ListInTrash(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// trashSearch finds what is in the trash by name, inside trashed folders too (K815).
func (s *server) trashSearch(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.SearchTrash(r.Context(), userFrom(r.Context()).ID, r.URL.Query().Get("q"), 200)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) restore(w http.ResponseWriter, r *http.Request) {
	n, err := s.Drive.Restore(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *server) copyNode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ParentID string `json:"parent_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	// Into and out of a shared folder too (K713): what a member sees there can be copied into their own
	// files, and with the right to add, their own into it. Each side is found as what the person may reach.
	me := userFrom(r.Context()).ID
	from, err := s.copySide(r, me, r.PathValue("id"), false)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	to, err := s.copySide(r, me, in.ParentID, true)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// As the person asking: on a disk with a limit for each, the copy counts towards theirs (ADR 0044).
	ctx := s.whileReached(drive.WithActor(r.Context(), me), me, from, r.PathValue("id"), to, in.ParentID)
	n, err := s.Drive.CopyAcross(ctx, from, to, r.PathValue("id"), in.ParentID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// extract unpacks a zip into a new folder beside it (Drive.Extract has the rules).
func (s *server) extract(w http.ResponseWriter, r *http.Request) {
	// Where to: the zip's own folder unless a body names another.
	var in struct {
		ParentID string `json:"parent_id"`
	}
	if r.ContentLength != 0 && !readJSON(w, r, &in) {
		return
	}
	release, err := s.unpacking.wait(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return // the client went away before its turn
	}
	defer release()
	// A big one takes minutes, and the person may leave meanwhile: it is still unpacked.
	n, err := s.Drive.Extract(context.WithoutCancel(r.Context()), userFrom(r.Context()).ID, r.PathValue("id"), in.ParentID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *server) purge(w http.ResponseWriter, r *http.Request) {
	if err := s.Drive.Purge(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) emptyTrash(w http.ResponseWriter, r *http.Request) {
	// The person may leave the page meanwhile: what was asked for still happens.
	n, err := s.Drive.EmptyTrash(context.WithoutCancel(r.Context()), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}

// trashDeleting says how far the deleting of what the person deleted for good is (ADR 0053).
func (s *server) trashDeleting(w http.ResponseWriter, r *http.Request) {
	p, err := s.Drive.Deleting(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *server) changes(w http.ResponseWriter, r *http.Request) {
	cursor, err := strconv.ParseInt(r.URL.Query().Get("cursor"), 10, 64)
	if err != nil || cursor < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "cursor must be a non-negative number")
		return
	}
	limit := 1000
	if v := r.URL.Query().Get("limit"); v != "" {
		if limit, err = strconv.Atoi(v); err != nil || limit < 1 || limit > 10_000 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 10000")
			return
		}
	}
	items, next, more, err := s.Drive.Changes(r.Context(), userFrom(r.Context()).ID, cursor, limit)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// After the entries: what the mark stands for is all of them, and what the client did before it asked.
	mark, wentBack, err := s.Drive.Mark(r.Context(), r.URL.Query().Get("mark"), cursor)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": items, "cursor": next, "has_more": more, "mark": mark, "went_back": wentBack})
}

// Types a browser may display inline. Everything else is downloaded, so a
// shared HTML or SVG file can never run script on KeptBox's origin.
var inlineTypes = map[string]bool{
	"image/jpeg": true, "image/png": true, "image/gif": true, "image/webp": true, "image/avif": true, "image/bmp": true,
	"application/pdf": true, "text/plain": true,
}

func isInline(ct string) bool {
	base, _, _ := mime.ParseMediaType(ct)
	return inlineTypes[base] || strings.HasPrefix(base, "video/") || strings.HasPrefix(base, "audio/")
}

// content streams a file, with Range support so videos can seek and broken
// downloads can resume.
func (s *server) content(open opener, count counter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f, n, err := open(r)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		defer f.Close()
		if r.URL.Query().Get("motion") != "" {
			s.serveMotion(w, r, f, n, count)
			return
		}
		if err := count(w, r); err != nil {
			s.fail(w, r, err)
			return
		}
		s.serveContent(w, r, f, n)
	}
}

// serveMotion hands out the short film inside a motion photo, to whoever may have the photo, and as the same download.
func (s *server) serveMotion(w http.ResponseWriter, r *http.Request, f *os.File, n drive.Node, count counter) {
	st, err := f.Stat()
	if err != nil {
		s.fail(w, r, err)
		return
	}
	at, size, err := drive.Motion(f, st.Size())
	if errors.Is(err, drive.ErrNotMotion) {
		writeError(w, http.StatusNotFound, "not_motion", err.Error())
		return
	}
	if err == nil {
		err = count(w, r)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "video/mp4")
	h.Set("Content-Disposition", "inline")
	h.Set("Content-Security-Policy", "default-src 'none'; media-src 'self'; sandbox")
	h.Set("Cache-Control", "private, no-cache")
	if fromLocked(r.Context()) {
		h.Set("Cache-Control", "no-store")
	}
	h.Set("ETag", fmt.Sprintf(`"%s-%d-motion"`, n.ID, n.Rev))
	defer watched(w, r)()
	http.ServeContent(w, r, "", time.UnixMilli(n.Mtime), io.NewSectionReader(f, at, size))
}

func (s *server) serveContent(w http.ResponseWriter, r *http.Request, f *os.File, n drive.Node) {

	ct := "application/octet-stream"
	if n.Mime != nil {
		ct = *n.Mime
	}
	disposition := "attachment"
	if r.URL.Query().Get("download") == "" && isInline(ct) {
		disposition = "inline"
	}
	h := w.Header()
	if disposition == "attachment" {
		ct = "application/octet-stream"
	}
	if strings.HasPrefix(ct, "text/plain") {
		ct = "text/plain; charset=utf-8"
	}
	cd := mime.FormatMediaType(disposition, map[string]string{"filename": n.Name})
	if cd == "" {
		cd, ct = "attachment", "application/octet-stream"
	}
	h.Set("Content-Disposition", cd)
	h.Set("Content-Type", ct)
	if !strings.HasPrefix(ct, "application/pdf") {
		h.Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'unsafe-inline'; sandbox")
	}
	h.Set("Cache-Control", "private, no-cache")
	if fromLocked(r.Context()) {
		h.Set("Cache-Control", "no-store")
	}
	switch {
	case r.PathValue("token") != "": // through a link: what a file holds is not told by a hash of it (ADR 0007)
		h.Set("ETag", fmt.Sprintf(`"%s-%d"`, n.ID, n.Rev))
	case n.ContentHash != nil:
		h.Set("ETag", `"`+*n.ContentHash+`"`)
	}
	defer watched(w, r)()
	http.ServeContent(w, r, "", time.UnixMilli(n.Mtime), f)
}

// search finds by letters of the name and, inside files, of their text; with the filters (the owner,
// 2026-12-12): type (folders or a kind), ext (endings, by commas), min_size (bytes), since_days (changed within)
// and no_hidden. With a filter the name may be empty.
func (s *server) search(w http.ResponseWriter, r *http.Request) {
	id, p := userFrom(r.Context()).ID, r.URL.Query()
	sq := drive.SearchQuery{Q: p.Get("q"), Category: p.Get("type"), NoHidden: p.Get("no_hidden") == "1"}
	if sq.Category != "" && sq.Category != drive.SearchFolders && !slices.Contains(drive.Categories, sq.Category) {
		writeError(w, http.StatusBadRequest, "bad_request", "type must be one of folders, images, videos, audio, documents, archives, other")
		return
	}
	for _, x := range strings.Split(p.Get("ext"), ",") {
		if x = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(x), ".")); x != "" {
			if len(x) > 16 || strings.ContainsAny(x, `/\`) {
				writeError(w, http.StatusBadRequest, "bad_request", "ext must be endings like pdf, separated by commas")
				return
			}
			sq.Ext = append(sq.Ext, x)
		}
	}
	if len(sq.Ext) > 20 {
		writeError(w, http.StatusBadRequest, "bad_request", "ext takes at most 20 endings")
		return
	}
	minSize, ok := wholeNumber(p.Get("min_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "min_size must be a whole number of bytes")
		return
	}
	days, ok := wholeNumber(p.Get("since_days"))
	if !ok || days > maxAgeDays {
		writeError(w, http.StatusBadRequest, "bad_request", "since_days must be a whole number of days")
		return
	}
	most, ok := wholeNumber(p.Get("limit"))
	if !ok || most > searchAll {
		writeError(w, http.StatusBadRequest, "bad_request", "limit is at most 500")
		return
	}
	named, within := int(most), int(most)
	if most == 0 {
		named, within = 100, 50
	}
	sq.MinSize = minSize
	if days > 0 {
		sq.ModifiedSince = time.Now().AddDate(0, 0, -int(days)).UnixMilli()
	}
	items, err := s.Drive.SearchWith(r.Context(), id, sq, named)
	if err == nil {
		items, err = s.Drive.WithDurations(r.Context(), items)
	}
	items, err = s.withSongs(r, items, err)
	items, err = s.withFavorites(r, items, err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Narrowed, more are looked at than are given: fifty documents with the word hid every photo with it.
	look := within
	if sq.Filtered() || sq.NoHidden {
		look = searchAll
	}
	inside, err := s.Drive.SearchContent(r.Context(), id, sq.Q, look)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if sq.Filtered() || sq.NoHidden {
		inside = s.Drive.SearchHits(r.Context(), id, sq, inside)
		inside = inside[:min(len(inside), within)]
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "inside": inside})
}

func (s *server) listVersions(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.Versions(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// trimVersions drops all but the newest versions of a file. keep must be said, also when it is 0: a
// request that forgot it must not wipe a file's history. Only the owner can: this route takes no
// shared access.
func (s *server) trimVersions(w http.ResponseWriter, r *http.Request) {
	keep, err := strconv.Atoi(r.URL.Query().Get("keep"))
	if err != nil || keep < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "keep must be a whole number of versions")
		return
	}
	gone, err := s.Drive.TrimVersions(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), keep)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": gone})
}

// versionContent downloads an old version. Always an attachment: its type
// is not re-checked against the inline rules.
func (s *server) versionContent(w http.ResponseWriter, r *http.Request) {
	f, n, v, err := s.Drive.OpenVersion(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), r.PathValue("vid"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", attachment(n.Name))
	h.Set("Content-Security-Policy", sandboxCSP)
	h.Set("ETag", `"`+v.ContentHash+`"`)
	h.Set("Cache-Control", "private, no-cache")
	defer watched(w, r)()
	http.ServeContent(w, r, "", time.UnixMilli(v.CreatedAt), f)
}

// versionOpen is the file as it was, for its picture: with the revision it had then, by which pictures are kept.
func (s *server) versionOpen(r *http.Request) (*os.File, drive.Node, error) {
	f, n, v, err := s.Drive.OpenVersion(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), r.PathValue("vid"))
	n.Rev, n.Size = v.Rev, v.Size
	return f, n, err
}

func (s *server) restoreVersion(w http.ResponseWriter, r *http.Request) {
	rev, ok := ifMatch(w, r)
	if !ok {
		return
	}
	n, err := s.Drive.RestoreVersion(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), r.PathValue("vid"), rev)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

// rollback previews going back to a date, or does it. Only the owner can: a
// member of a shared folder acts on what is there now, not on all of it at once.
func (s *server) rollback(w http.ResponseWriter, r *http.Request) {
	var in struct {
		At    int64 `json:"at"`
		Apply bool  `json:"apply"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.At <= 0 || in.At >= time.Now().UnixMilli() {
		writeError(w, http.StatusBadRequest, "bad_request", "the date must be in the past")
		return
	}
	id, node := userFrom(r.Context()).ID, r.PathValue("id")
	do := s.Drive.PlanRollback
	if in.Apply {
		do = s.Drive.ApplyRollback
	}
	plan, err := do(r.Context(), id, node, in.At)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

// rewindRange is what Rewind may go back to, and the hours that had changes (K1201).
func (s *server) rewindRange(w http.ResponseWriter, r *http.Request) {
	out, err := s.Drive.RewindRange(r.Context(), userFrom(r.Context()).ID, r.URL.Query().Get("folder"), time.Duration(s.Config.VersionDays)*24*time.Hour)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// folderAt is a folder as it was at a date, to look at (K1137, Rewind): ?time= in milliseconds, in the past.
func (s *server) folderAt(w http.ResponseWriter, r *http.Request) {
	at, err := strconv.ParseInt(r.URL.Query().Get("time"), 10, 64)
	if err != nil || at <= 0 || at >= time.Now().UnixMilli() {
		writeError(w, http.StatusBadRequest, "bad_request", "the date must be in the past")
		return
	}
	user, id := userFrom(r.Context()).ID, r.PathValue("id")
	items, err := s.Drive.ListAt(r.Context(), user, id, at)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	path, err := s.Drive.Path(r.Context(), user, id)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "path": path})
}

// sha256Of says the SHA-256 of a file as it is stored, with the revision it was read at. An app
// that uploaded a file it sealed itself compares this with its own copy, instead of reading the
// whole file back (the stored hash is BLAKE3, which phones do not have at hand).
func (s *server) sha256Of(w http.ResponseWriter, r *http.Request) {
	f, n, err := s.ownerOpen(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer f.Close()
	if n.IsDir() {
		s.fail(w, r, drive.ErrIsDir)
		return
	}
	release, err := s.summing.wait(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return // the client went away while waiting
	}
	defer release()
	h := sha256.New()
	if _, err := io.Copy(h, whileAsked{r.Context(), f}); err != nil {
		if r.Context().Err() != nil {
			return
		}
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sha256": hex.EncodeToString(h.Sum(nil)), "rev": n.Rev})
}
