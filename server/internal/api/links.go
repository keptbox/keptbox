package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
	"github.com/keptbox/keptbox/server/internal/share"
)

// The owner's side of share links.

type linkResponse struct {
	share.Link
	URL string `json:"url"` // the public page: in full with a public address, or a path for the client's own origin
}

type linkWithNode struct {
	linkResponse
	Node *drive.Node `json:"node"` // nil if the node is in the trash
}

// linkPath is where a link's page is. With a public address it says so in full: a link made at home
// over the home address would lead nowhere for whoever it is sent to.
func (s *server) linkPath(token string) string {
	return strings.TrimRight(s.Config.PublicURL, "/") + "/s/" + token
}

func (s *server) withURL(l share.Link) linkResponse {
	return linkResponse{Link: l, URL: s.linkPath(l.Token)}
}

func (s *server) nodeLinks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	if _, err := s.Drive.Get(r.Context(), u.ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	links, err := s.Share.ForNode(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]linkResponse, len(links))
	for i, l := range links {
		out[i] = s.withURL(l)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *server) createLink(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in share.Options
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.Drive.Get(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n.ParentID == nil {
		writeError(w, http.StatusBadRequest, "invalid_link", "share a folder inside My files rather than all of it")
		return
	}
	if n.IsDir() && !s.notInVault(w, r, u.ID, n.ID) {
		return
	}
	if !s.mayHash(w, u.ID, in.Password) {
		return
	}
	l, err := s.Share.Create(r.Context(), u.ID, n.ID, n.IsDir(), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("share link created", "user", u.Username, "node", n.ID, "download", l.AllowDownload, "upload", l.AllowUpload)
	writeJSON(w, http.StatusCreated, s.withURL(l))
}

// mayHash limits how many passwords an account gives its links: hashing them takes the turns that signing in
// needs too, and memory. It answers false after writing why.
func (s *server) mayHash(w http.ResponseWriter, user, password string) bool {
	if password == "" || s.newLinks.Allow(user) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many links with a password; wait a minute")
	return false
}

// maySearch limits asking for people by their name, which says whether there is such an account.
func (s *server) maySearch(w http.ResponseWriter, user string) bool {
	if s.userSearches.Allow(user) {
		return true
	}
	w.Header().Set("Retry-After", "60")
	writeError(w, http.StatusTooManyRequests, "rate_limited", "too many searches, wait a moment")
	return false
}

// notInVault refuses to share the vault's folder or anything in it: its files are sealed, and go out one by
// one by the vault's own links. It answers false after writing why.
func (s *server) notInVault(w http.ResponseWriter, r *http.Request, userID, id string) bool {
	vault, err := s.Drive.InVault(r.Context(), userID, id)
	if err != nil {
		s.fail(w, r, err)
		return false
	}
	if vault {
		writeError(w, http.StatusBadRequest, "invalid_link", "files of the vault go out by their own links, one by one")
		return false
	}
	return true
}

// createItemsLink makes one link for several of one's own items (K813), for viewing and downloading:
// whoever has it sees them as one folder, and takes them one by one or as one zip. Each item is the
// person's own, out of the trash, not all of My files, and not the vault's: its files are sealed and go out
// by the vault's own links.
func (s *server) createItemsLink(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in struct {
		share.Options
		Items []string `json:"items"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	seen := map[string]bool{}
	ids := []string{}
	for _, id := range in.Items {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if len(ids) < 2 || len(ids) > share.MaxLinkItems {
		writeError(w, http.StatusBadRequest, "invalid_link", "a link for several takes 2 to 1000 items")
		return
	}
	for _, id := range ids {
		n, err := s.Drive.Get(r.Context(), u.ID, id)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		if n.ParentID == nil {
			writeError(w, http.StatusBadRequest, "invalid_link", "share a folder inside My files rather than all of it")
			return
		}
		if !s.notInVault(w, r, u.ID, id) {
			return
		}
	}
	if !s.mayHash(w, u.ID, in.Options.Password) {
		return
	}
	in.Options.Items, in.Options.RecipientID = ids, nil
	l, err := s.Share.Create(r.Context(), u.ID, ids[0], false, in.Options)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("share link created", "user", u.Username, "items", len(ids))
	writeJSON(w, http.StatusCreated, s.withURL(l))
}

// shareWith shares a node with another account, for viewing and downloading.
// Sharing again with the same person returns the link they already have.
func (s *server) shareWith(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in struct {
		Username string `json:"username"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	n, err := s.Drive.Get(r.Context(), u.ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if n.ParentID == nil {
		writeError(w, http.StatusBadRequest, "invalid_link", "share a folder inside My files rather than all of it")
		return
	}
	if n.IsDir() && !s.notInVault(w, r, u.ID, n.ID) {
		return
	}
	if !s.maySearch(w, u.ID) {
		return
	}
	to, err := s.Auth.UserByUsername(r.Context(), strings.ToLower(strings.TrimSpace(in.Username)))
	if errors.Is(err, auth.ErrNotFound) {
		writeError(w, http.StatusNotFound, "no_such_account", "there is no account with this username")
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if to.ID == u.ID {
		writeError(w, http.StatusBadRequest, "invalid_link", "this is your own account")
		return
	}
	s.sharing.Lock() // the look and the new link at once: asked twice, it would else make two
	defer s.sharing.Unlock()
	links, err := s.Share.ForNode(r.Context(), u.ID, n.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	for _, l := range links {
		if l.RecipientID != nil && *l.RecipientID == to.ID {
			writeJSON(w, http.StatusOK, s.withURL(l))
			return
		}
	}
	l, err := s.Share.Create(r.Context(), u.ID, n.ID, n.IsDir(), share.Options{AllowDownload: true, RecipientID: &to.ID})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	l.Recipient = &to.Username
	s.Log.Info("shared with account", "user", u.Username, "node", n.ID, "with", to.Username)
	writeJSON(w, http.StatusCreated, s.withURL(l))
}

// sharedItem is what the person it was shared with sees in their list.
type sharedItem struct {
	publicNode
	URL       string `json:"url"`
	SharedBy  string `json:"shared_by"`
	CreatedAt int64  `json:"shared_at"`
}

func (s *server) sharedWithMe(w http.ResponseWriter, r *http.Request) {
	links, err := s.Share.SharedWith(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]sharedItem, 0, len(links))
	for _, l := range links {
		n, err := s.Drive.GetWithin(r.Context(), l.OwnerID, l.NodeID, l.NodeID)
		if errors.Is(err, drive.ErrNotFound) {
			continue // in the owner's trash: the link does not work now either
		}
		if err != nil {
			s.fail(w, r, err)
			return
		}
		owner, err := s.Auth.User(r.Context(), l.OwnerID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out = append(out, sharedItem{publicNode: toPublic(n), URL: s.linkPath(l.Token), SharedBy: owner.DisplayName, CreatedAt: l.CreatedAt})
	}
	folders, err := s.Drive.SharedFolders(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	// Their sizes, as one's own folders have (K1602: they said 0 B), each owner's at once, never long.
	byOwner := map[string][]int{}
	for i, f := range folders {
		byOwner[f.Node.OwnerID] = append(byOwner[f.Node.OwnerID], i)
	}
	for owner, at := range byOwner {
		nodes := make([]drive.Node, len(at))
		for k, i := range at {
			nodes[k] = folders[i].Node
		}
		sized, err := s.Drive.WithFolderSizesIn(r.Context(), owner, nodes, sizeBudget)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		for k, i := range at {
			folders[i].Node.Size = sized[k].Size
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "folders": folders})
}

// sharedByMe is what I share with people on this server (K715): my folders with members, and the links
// I made for one account, each with its node.
func (s *server) sharedByMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	folders, err := s.Drive.SharedByMe(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	links, err := s.Share.All(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := []linkWithNode{}
	for _, l := range links {
		if l.RecipientID == nil {
			continue
		}
		item := linkWithNode{linkResponse: s.withURL(l)}
		if n, err := s.Drive.Get(r.Context(), u.ID, l.NodeID); err == nil {
			item.Node = &n
		} else if !errors.Is(err, drive.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
		items = append(items, item)
	}
	albums, err := s.Drive.AlbumsSharedByMe(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"folders": folders, "items": items, "albums": albums})
}

func (s *server) allLinks(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	links, err := s.Share.All(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := make([]linkWithNode, 0, len(links))
	for _, l := range links {
		item := linkWithNode{linkResponse: s.withURL(l)}
		if n, err := s.Drive.Get(r.Context(), u.ID, l.NodeID); err == nil {
			item.Node = &n
		} else if !errors.Is(err, drive.ErrNotFound) {
			s.fail(w, r, err)
			return
		}
		out = append(out, item)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (s *server) updateLink(w http.ResponseWriter, r *http.Request) {
	var in share.Change
	if !readJSON(w, r, &in) {
		return
	}
	if in.Password != nil && !s.mayHash(w, userFrom(r.Context()).ID, *in.Password) {
		return
	}
	l, err := s.Share.Update(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, s.withURL(l))
}

func (s *server) revokeLink(w http.ResponseWriter, r *http.Request) {
	if err := s.Share.Revoke(r.Context(), userFrom(r.Context()).ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
