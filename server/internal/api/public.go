package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/db"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// The public side of share links. Nothing here uses a session: a request is
// allowed exactly what its link allows. Responses never contain the owner's
// IDs, other links, or anything outside the shared node.

type linkKey struct{}

func linkFrom(ctx context.Context) share.Link { return ctx.Value(linkKey{}).(share.Link) }

func unlockCookie(l share.Link) string { return "kept_link_" + l.ID }

// public resolves the link in the URL and, for protected links, requires
// the cookie set by publicUnlock.
func (s *server) public(h http.HandlerFunc) http.Handler { return s.publicWith(h, false) }

// publicContent is public for a file's content: a browser holding a receipt
// for that file (see countDownload) may go on fetching ranges of it after the
// link's download limit is used up, so a video can still be seeked in.
func (s *server) publicContent(h http.HandlerFunc) http.Handler { return s.publicWith(h, true) }

func (s *server) publicWith(h http.HandlerFunc, receipts bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		l, err := s.Share.Resolve(r.Context(), r.PathValue("token"))
		if errors.Is(err, share.ErrExhausted) && receipts && s.hasReceipt(r, l) {
			err = nil
		}
		if ended(err) && !s.mayUse(r, l) {
			err = share.ErrNotFound
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if !s.mayUse(r, l) {
			s.fail(w, r, share.ErrNotFound)
			return
		}
		if l.HasPassword {
			c, err := r.Cookie(unlockCookie(l))
			if err != nil || !s.Share.Unlocked(l, c.Value) {
				s.fail(w, r, share.ErrPasswordRequired)
				return
			}
		}
		if err := s.linkGone(r, l); err != nil {
			s.fail(w, r, err)
			return
		}
		known(r)
		s.Drive.Used()
		ctx := drive.WhileAllowed(drive.Through(r.Context(), "link"), s.stillLinked(r, l))
		h(w, r.WithContext(context.WithValue(ctx, linkKey{}, l)))
	})
}

// ended says whether a link was there and is over or used up: to whom it was not made out, it was never there.
func ended(err error) bool {
	return errors.Is(err, share.ErrExpired) || errors.Is(err, share.ErrExhausted)
}

// mayUse reports whether this request may use the link. Anyone holding a
// normal link may. A link made for one account works only for that account and
// the owner, signed in: to everyone else it does not exist, even with the
// token (ADR 0015).
func (s *server) mayUse(r *http.Request, l share.Link) bool {
	if l.RecipientID == nil {
		return true
	}
	u, signedIn := r.Context().Value(ctxKey{}).(auth.User) // by authed
	if !signedIn {
		var err error
		if u, err = s.Auth.Authenticate(r.Context(), s.cookieToken(r)); err != nil {
			return false
		}
	}
	return u.ID == *l.RecipientID || u.ID == l.OwnerID
}

// publicNode is what a link shows of a node.
type publicNode struct {
	ID    string  `json:"id"`
	Name  string  `json:"name"`
	Kind  string  `json:"kind"`
	Size  int64   `json:"size"`
	Mime  *string `json:"mime"`
	Rev   int64   `json:"rev"`
	Mtime int64   `json:"mtime"`
}

func toPublic(n drive.Node) publicNode {
	return publicNode{ID: n.ID, Name: n.Name, Kind: n.Kind, Size: n.Size, Mime: n.Mime, Rev: n.Rev, Mtime: n.Mtime}
}

func toPublicList(ns []drive.Node) []publicNode {
	out := make([]publicNode, len(ns))
	for i, n := range ns {
		out[i] = toPublic(n)
	}
	return out
}

// No name of the owner: whoever has a link learns what it shows, not who shared it (K716).
type publicLinkInfo struct {
	Root          publicNode `json:"root"`
	AllowDownload bool       `json:"allow_download"`
	AllowUpload   bool       `json:"allow_upload"`
	ExpiresAt     *int64     `json:"expires_at"`
	DownloadsLeft *int64     `json:"downloads_left"`
	Items         int        `json:"items,omitempty"` // a link for several: how many are there (K813)
	UploadTypes   []string   `json:"upload_types"`    // the kinds of files it takes (ADR 0112); null for every kind
}

// --- What a link shows ------------------------------------------------------
//
// A link shows one node and what is inside it, or, made for several items (K813), those items and what is
// inside them. Every request through a link finds its node with linkGet or linkRoot: never with the
// link's NodeID alone, which for several is only the first item. A link for several starts at a folder
// that is not one: its id is the link's own, and it holds the items.

func linkRoots(l share.Link) []string {
	if len(l.Items) > 0 {
		return l.Items
	}
	return []string{l.NodeID}
}

func several(l share.Link) bool { return len(l.Items) > 0 }

// linkGet is a node the link shows, and the item (or the one node) that holds it.
func (s *server) linkGet(r *http.Request, l share.Link, id string) (drive.Node, string, error) {
	return s.Drive.GetWithinAny(r.Context(), l.OwnerID, linkRoots(l), id)
}

// linkItems are a link for several's items that are still there (out of the trash), in order.
func (s *server) linkItems(r *http.Request, l share.Link) ([]drive.Node, error) {
	out := []drive.Node{}
	for _, id := range l.Items {
		n, _, err := s.linkGet(r, l, id)
		if errors.Is(err, drive.ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// linkGone is ErrNotFound of the link while nothing of what it shows is there: in the trash, or deleted for good. Whoever has the link is
// told what anybody is of a link that never was, whatever they ask for.
func (s *server) linkGone(r *http.Request, l share.Link) error {
	for _, id := range linkRoots(l) {
		if _, _, err := s.linkGet(r, l, id); !errors.Is(err, drive.ErrNotFound) {
			return err
		}
	}
	return share.ErrNotFound
}

// linkTop is what a link opens on: its one node, or for several the folder that holds them. Gone (all of
// it in the trash) is ErrNotFound of the link.
func (s *server) linkTop(r *http.Request, l share.Link) (drive.Node, int, error) {
	if !several(l) {
		n, err := s.Drive.GetWithin(r.Context(), l.OwnerID, l.NodeID, l.NodeID)
		if errors.Is(err, drive.ErrNotFound) {
			err = share.ErrNotFound
		}
		return n, 0, err
	}
	items, err := s.linkItems(r, l)
	if err == nil && len(items) == 0 {
		err = share.ErrNotFound
	}
	name := ""
	if l.Name != nil {
		name = *l.Name
	}
	return drive.Node{ID: l.ID, Name: name, Kind: "dir", Mtime: l.CreatedAt, Rev: 1}, len(items), err
}

func (s *server) publicInfo(w http.ResponseWriter, r *http.Request) {
	s.public(func(w http.ResponseWriter, r *http.Request) {
		l := linkFrom(r.Context())
		root, count, err := s.linkTop(r, l) // gone: the shared item is in the trash
		if err != nil {
			s.fail(w, r, err)
			return
		}
		info := publicLinkInfo{Root: toPublic(root), AllowDownload: l.AllowDownload,
			AllowUpload: l.AllowUpload, ExpiresAt: l.ExpiresAt, Items: count, UploadTypes: l.UploadTypes}
		if l.MaxDownloads != nil {
			left := *l.MaxDownloads - l.DownloadCount
			info.DownloadsLeft = &left
		}
		s.countOpen(w, r, l)
		writeJSON(w, http.StatusOK, info)
	}).ServeHTTP(w, r)
}

const seenCookie = "kept_seen"

// countOpen counts a visit for the link's owner: once an hour in one browser, and never the owner's own. The mark is the
// browser's to keep or to throw away: the number says about how often, and nothing is kept of who it was. What goes
// wrong with it keeps nobody from seeing the link.
func (s *server) countOpen(w http.ResponseWriter, r *http.Request, l share.Link) {
	if _, err := r.Cookie(seenCookie); err == nil || r.Method == http.MethodHead {
		return
	}
	if u, err := s.Auth.Authenticate(r.Context(), s.cookieToken(r)); err == nil && u.ID == l.OwnerID {
		return
	}
	if err := s.Share.Opened(r.Context(), l); err != nil {
		slog.Warn("could not count a link's opening", "err", err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: seenCookie, Value: "1", Path: "/api/v1/public/" + r.PathValue("token"),
		MaxAge: 3600, HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) publicUnlock(w http.ResponseWriter, r *http.Request) {
	token := r.PathValue("token")
	l, err := s.Share.Resolve(r.Context(), token)
	if ended(err) && !s.mayUse(r, l) {
		err = share.ErrNotFound
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if !s.mayUse(r, l) {
		s.fail(w, r, share.ErrNotFound)
		return
	}
	if !l.HasPassword {
		if err := s.linkGone(r, l); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	var in struct {
		Password string `json:"password"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if !s.unlocks.Allow(s.limitKey(r) + "|" + l.ID) {
		w.Header().Set("Retry-After", "60")
		writeError(w, http.StatusTooManyRequests, "rate_limited", "too many attempts; wait a minute and try again")
		return
	}
	if !s.Share.CheckPassword(l, in.Password) {
		s.fail(w, r, share.ErrBadPassword)
		return
	}
	if err := s.linkGone(r, l); err != nil { // a wrong password is a wrong password first, as on a live link
		s.fail(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: unlockCookie(l), Value: s.Share.UnlockValue(l), Path: "/api/v1/public/" + token,
		MaxAge: int(share.UnlockTTL.Seconds()), HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

// linkOpen opens a file through the link in the request: only inside the
// shared node, and only if the link allows viewing.
func (s *server) linkOpen(r *http.Request) (*os.File, drive.Node, error) {
	l := linkFrom(r.Context())
	if !l.AllowDownload {
		return nil, drive.Node{}, share.ErrNotAllowed
	}
	_, root, err := s.linkGet(r, l, r.PathValue("id"))
	if err != nil {
		return nil, drive.Node{}, err
	}
	return s.Drive.OpenWithin(r.Context(), l.OwnerID, root, r.PathValue("id"))
}

const receiptCookie = "kept_download"

// countDownload counts a download of a file's content against the link's
// limit and hands the browser a receipt for it. Requests that bring the
// receipt (seeking in a video, resuming) are free; every other request
// counts, whatever its Range header says: a Range is easy to write so that it
// asks for the whole file without looking like the start of one.
func (s *server) countDownload(w http.ResponseWriter, r *http.Request) error {
	if r.Method == http.MethodHead {
		return nil
	}
	l := linkFrom(r.Context())
	if s.hasReceipt(r, l) {
		return nil
	}
	if err := s.takeDownload(r.Context(), l); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name: receiptCookie, Value: s.Share.Receipt(l, r.PathValue("id"), s.limitKey(r)), Path: r.URL.Path,
		MaxAge: int(share.ReceiptTTL.Seconds()), HttpOnly: true, Secure: s.isHTTPS(r), SameSite: http.SameSiteLaxMode,
	})
	return nil
}

// takeDownload counts one, and where that is limited it is on the disk before anything of the file goes: a GET does not wait for the disk by
// itself.
func (s *server) takeDownload(ctx context.Context, l share.Link) error {
	if err := s.Share.TakeDownload(ctx, l); err != nil || l.MaxDownloads == nil {
		return err
	}
	err := db.Settle(s.DB)
	if err != nil { // nothing goes, so it does not count: the one download of a link would be gone, and nobody had the file
		if back := s.Share.GiveBackDownload(context.WithoutCancel(ctx), l); back != nil {
			s.Log.Error("a download was counted and not given", "link", l.ID, "err", back)
		}
	}
	return err
}

func (s *server) hasReceipt(r *http.Request, l share.Link) bool {
	c, err := r.Cookie(receiptCookie)
	return err == nil && s.Share.ValidReceipt(l, r.PathValue("id"), s.limitKey(r), c.Value)
}

// bigPreview is the size from which a preview counts as a download: a picture of 1024 pixels and
// more is most of a photo (review L1). The grid's sizes stay free.
const bigPreview = 1024

// publicThumbnail is a preview through a link; a big one counts against the link's downloads, as the
// file would, with the same receipt so that looking again does not count again. Counting happens only
// once a preview is ready to send, so an unsupported or unreadable file never uses up a download.
func (s *server) publicThumbnail(w http.ResponseWriter, r *http.Request) {
	if !linkFrom(r.Context()).AllowDownload {
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
	if s.exhausted(r) {
		s.fail(w, r, share.ErrExhausted) // also before decoding, so exhausted links do no work
		return
	}
	count := noCount
	if size, err := strconv.Atoi(r.URL.Query().Get("size")); err == nil && size >= bigPreview {
		count = s.countDownload
	}
	s.serveThumbnail(w, r, s.linkOpen, s.linkNode, count)
}

// exhausted says whether the link's downloads are used up: publicContent lets such a link through
// for a receipt, which only counts for what the receipt was given for.
func (s *server) exhausted(r *http.Request) bool {
	l := linkFrom(r.Context())
	return l.MaxDownloads != nil && l.DownloadCount >= *l.MaxDownloads && !s.hasReceipt(r, l)
}

// countEach counts every request: text previews and archive entries are not
// served in ranges, so there is nothing to continue.
func (s *server) countEach(w http.ResponseWriter, r *http.Request) error {
	if r.Method == http.MethodHead {
		return nil
	}
	return s.takeDownload(r.Context(), linkFrom(r.Context()))
}

// maxChosen is how many items one request may name through a link, as for one's own zips.
const maxChosen = 1000

// linkChosen is what a request names of what a link shows (K729): each item inside the link and not in
// the trash, or, with none named, all of it. It returns the link's own node too, for its name.
func (s *server) linkChosen(r *http.Request, l share.Link, ids []string) (drive.Node, []string, error) {
	root, _, err := s.linkTop(r, l) // gone: the shared item is in the trash
	if err != nil {
		return root, nil, err
	}
	if len(ids) == 0 && !several(l) {
		return root, []string{l.NodeID}, nil
	}
	if len(ids) == 0 { // all of a link for several: its items still there
		items, err := s.linkItems(r, l)
		for _, n := range items {
			ids = append(ids, n.ID)
		}
		if root.Name == "" {
			root.Name = "KeptBox"
		}
		return root, ids, err
	}
	var each []string
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue // named twice, it is still one
		}
		seen[id] = true
		if _, _, err := s.linkGet(r, l, id); err != nil {
			return root, nil, err
		}
		each = append(each, id)
	}
	ids = each
	if root.Name == "" {
		root.Name = "KeptBox"
	}
	return root, ids, nil
}

// publicZip downloads what a link shares as one zip, all of it or the items named with ?id= (K729),
// which counts as one download.
func (s *server) publicZip(w http.ResponseWriter, r *http.Request) {
	l := linkFrom(r.Context())
	if !l.AllowDownload {
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
	asked := r.URL.Query()["id"]
	if len(asked) > maxChosen {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 1000 items at once")
		return
	}
	root, ids, err := s.linkChosen(r, l, asked)
	if err == nil {
		err = s.countEach(w, r)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.sendZipOf(w, r, l.OwnerID, ids, root.Name+".zip")
}

// publicSave copies what a link shows into the signed-in person's own files (K729), all of it or the
// items named, into their My files or a folder of theirs. The copies are theirs and count towards
// their storage; it counts as one download, as a zip does. A vault file's link shows sealed bytes,
// which are opened only in the browser with the key after the #: it cannot be saved.
func (s *server) publicSave(w http.ResponseWriter, r *http.Request) {
	l := linkFrom(r.Context())
	me := userFrom(r.Context()).ID
	if !l.AllowDownload {
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
	var in struct {
		IDs      []string `json:"ids"`
		ParentID string   `json:"parent_id"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) > maxChosen {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 1000 items at once")
		return
	}
	root, ids, err := s.linkChosen(r, l, in.IDs)
	if err == nil && strings.HasSuffix(strings.ToLower(root.Name), ".kbv") {
		err = share.ErrNotAllowed
	}
	if err == nil && in.ParentID == "" {
		var home drive.Node
		home, err = s.Drive.Root(r.Context(), me)
		in.ParentID = home.ID
	}
	// Everything that can refuse is asked before the download counts: a refused save takes nothing
	// from the link. Into a folder of the person's own, not the vault's, and only what fits.
	if err == nil {
		err = s.saveInto(r, me, in.ParentID)
	}
	if err == nil {
		err = s.fits(r, l.OwnerID, me, ids)
	}
	if err == nil {
		err = s.takeDownload(r.Context(), l)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	copied := make([]drive.Node, 0, len(ids))
	for _, id := range ids {
		ctx := drive.CopyWhile(r.Context(), func(ctx context.Context) error {
			err := drive.StillAllowed(ctx)
			if err == nil {
				_, _, err = s.linkGet(r, l, id)
			}
			return err
		})
		// Into the person's own folder only: CopyAcross finds the folder among their nodes.
		n, err := s.Drive.CopyAcross(ctx, l.OwnerID, me, id, in.ParentID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		copied = append(copied, n)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"items": copied})
}

// saveInto checks that id is a live folder of the person's own, and not the vault's.
func (s *server) saveInto(r *http.Request, me, id string) error {
	into, err := s.Drive.Get(r.Context(), me, id)
	if err != nil {
		return err
	}
	if !into.IsDir() {
		return drive.ErrNotDir
	}
	vault, err := s.Drive.IsVaultFolder(r.Context(), me, id)
	if err == nil && vault {
		err = drive.ErrVaultFolder
	}
	return err
}

// fits checks that what is named, with all it holds, fits in the person's storage.
func (s *server) fits(r *http.Request, from, me string, ids []string) error {
	entries, err := s.Drive.ZipEntries(r.Context(), from, ids)
	if err != nil {
		return err
	}
	var total int64
	for _, e := range entries {
		total += e.Size
	}
	return s.Drive.CheckSpace(r.Context(), me, total)
}

func (s *server) publicChildren(w http.ResponseWriter, r *http.Request) {
	l := linkFrom(r.Context())
	if !l.AllowDownload {
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
	var items []drive.Node
	var err error
	if id := r.PathValue("id"); several(l) && id == l.ID {
		items, err = s.linkItems(r, l) // the folder that is not one: the items
	} else {
		var root string
		if _, root, err = s.linkGet(r, l, id); err == nil {
			items, err = s.Drive.ListWithin(r.Context(), l.OwnerID, root, id)
		}
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	shown, total, paged, ok := part(w, r, items) // a big folder in parts (K901)
	if !ok {
		return
	}
	if paged {
		writeJSON(w, http.StatusOK, map[string]any{"items": toPublicList(shown), "total": total})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": toPublicList(items)})
}

func (s *server) publicPath(w http.ResponseWriter, r *http.Request) {
	l := linkFrom(r.Context())
	if !l.AllowDownload {
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
	id := r.PathValue("id")
	var items []drive.Node
	var err error
	if several(l) {
		top, _, terr := s.linkTop(r, l)
		items, err = []drive.Node{top}, terr
		if err == nil && id != l.ID {
			var root string
			var below []drive.Node
			if _, root, err = s.linkGet(r, l, id); err == nil {
				below, err = s.Drive.PathWithin(r.Context(), l.OwnerID, root, id)
			}
			items = append(items, below...)
		}
	} else {
		items, err = s.Drive.PathWithin(r.Context(), l.OwnerID, l.NodeID, id)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": toPublicList(items)})
}

// --- Uploads through a link --------------------------------------------------
//
// Files always go into the shared folder itself, always get a new name on a
// clash (an uploader can never replace the owner's files), and only the link
// that started an upload can continue or cancel it.

func (s *server) publicCreateUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	l := linkFrom(r.Context())
	if !l.AllowUpload || several(l) { // a link for several never takes uploads
		s.fail(w, r, share.ErrNotAllowed)
		return
	}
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
	u, err := s.Drive.CreateUploadVia(r.Context(), l.OwnerID, l.NodeID, meta["filename"], size, "rename", l.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Location", "/api/v1/public/"+r.PathValue("token")+"/uploads/"+u.ID)
	w.Header().Set("Upload-Offset", "0")
	if size == 0 {
		if _, _, err := s.Drive.WriteUpload(r.Context(), l.OwnerID, u.ID, 0, http.NoBody); err != nil {
			s.fail(w, r, err)
			return
		}
	} else {
		onItsWay(w)
	}
	w.WriteHeader(http.StatusCreated)
}

// linkUpload returns the upload in the URL if it was started by this link.
func (s *server) linkUpload(r *http.Request) (share.Link, drive.Upload, error) {
	l := linkFrom(r.Context())
	if !l.AllowUpload {
		return l, drive.Upload{}, share.ErrNotAllowed
	}
	u, err := s.Drive.GetUpload(r.Context(), l.OwnerID, r.PathValue("uid"))
	if err != nil {
		return l, drive.Upload{}, err
	}
	if u.LinkID != l.ID {
		return l, drive.Upload{}, drive.ErrNotFound
	}
	return l, u, nil
}

func (s *server) publicUploadOffset(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	_, u, err := s.linkUpload(r)
	if err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	w.Header().Set("Upload-Offset", strconv.FormatInt(u.Received, 10))
	w.Header().Set("Upload-Length", strconv.FormatInt(u.Size, 10))
	w.WriteHeader(http.StatusOK)
}

func (s *server) publicWriteUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	if !checkTus(w, r) {
		return
	}
	l, u, err := s.linkUpload(r)
	if err != nil {
		s.fail(w, r, err)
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
	res, n, err := s.Drive.WriteUpload(r.Context(), l.OwnerID, u.ID, offset, uploadBody{r.Body, w})
	if res.ID != "" {
		w.Header().Set("Upload-Offset", strconv.FormatInt(res.Received, 10))
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n == nil {
		onItsWay(w)
	}
	// The new file's ID is not returned: an uploader has no access to it.
	w.WriteHeader(http.StatusNoContent)
}

func (s *server) publicCancelUpload(w http.ResponseWriter, r *http.Request) {
	tusHeaders(w)
	if !checkTus(w, r) {
		return
	}
	l, u, err := s.linkUpload(r)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if err := s.Drive.CancelUpload(r.Context(), l.OwnerID, u.ID); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
