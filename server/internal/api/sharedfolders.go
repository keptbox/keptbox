package api

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/keptbox/keptbox/server/internal/auth"
	"github.com/keptbox/keptbox/server/internal/drive"
)

// Shared folders (ADR 0018). Inside one a member acts as its owner, so the
// usual handlers work unchanged. That is only safe because of two rules:
// asMember is applied route by route, never to everything; and a handler that
// takes more node IDs than the one in its path must pass them through inScope.

type memberKey struct{}

type memberScope struct {
	root   string
	node   string       // what they asked for, by which they were let in
	person string       // the member really asking: a heart is theirs, not the owner's
	rights drive.Rights // what the member may do there besides looking (K712)
}

func scopeFrom(ctx context.Context) *memberScope {
	s, _ := ctx.Value(memberKey{}).(*memberScope)
	return s
}

// asMember returns the request as the folder's owner if the user is a member of
// a shared folder holding nodeID, and unchanged otherwise.
func (s *server) asMember(r *http.Request, nodeID string) *http.Request {
	person := userFrom(r.Context()).ID
	owner, root, rights, ok, err := s.Drive.SharedScopeRole(r.Context(), person, nodeID)
	if err != nil || !ok {
		return r
	}
	u, err := s.Auth.User(r.Context(), owner)
	if err != nil {
		return r
	}
	ctx := context.WithValue(r.Context(), ctxKey{}, u)
	ctx = drive.WithActor(ctx, person)  // who it really is: their limit on a disk (ADR 0044)
	ctx = drive.WithinFolder(ctx, root) // what they move or bring back from the trash stays in it
	ctx = drive.WhileAllowed(ctx, s.stillMember(person, owner, nodeID))
	return r.WithContext(context.WithValue(ctx, memberKey{}, &memberScope{root: root, node: nodeID, person: person, rights: rights}))
}

// may says whether the request may do what right picks: anyone acting for themselves may; a member as
// their rights in that folder say (K712).
func may(r *http.Request, right func(drive.Rights) bool) bool {
	scope := scopeFrom(r.Context())
	return scope == nil || right(scope.rights)
}

func canAdd(x drive.Rights) bool    { return x.Add }
func canChange(x drive.Rights) bool { return x.Change }
func canDelete(x drive.Rights) bool { return x.Delete }

// errMayNotAdd and errMayNotReplace stop a member's upload whose rights were taken away meanwhile (K1783).
var (
	errMayNotAdd     = errors.New("you may not add in this folder")
	errMayNotReplace = errors.New("you may not replace files in this folder")
)

// errNotAllowed is a member's request their rights do not cover, where no route wrapper says so.
var errNotAllowed = errors.New("you may not do that in this folder")

// notAllowed says why a member may not, in the words of what was refused.
func notAllowed(w http.ResponseWriter, what string) {
	writeError(w, http.StatusForbidden, "not_allowed", "you may not "+what+" in this folder")
}

// sharedWith is shared, for what needs a right of the member's besides looking.
func (s *server) sharedWith(right func(drive.Rights) bool, what string, h http.HandlerFunc) http.HandlerFunc {
	return s.shared(func(w http.ResponseWriter, r *http.Request) {
		if !may(r, right) {
			notAllowed(w, what)
			return
		}
		if scopeFrom(r.Context()) != nil {
			r = r.WithContext(drive.WhileAllowed(r.Context(), func(ctx context.Context) error {
				now, err := s.rightsNow(ctx)
				if err == nil && !right(now) {
					err = errNotAllowed
				}
				return err
			}))
		}
		h(w, r)
	})
}

// setInMyFiles keeps a folder shared with me among my own files, or not.
func (s *server) setInMyFiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Drive.SetInMyFiles(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.On); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// setInPhotos shows a folder shared with me in my Photos, or not (K718).
func (s *server) setInPhotos(w http.ResponseWriter, r *http.Request) {
	var in struct {
		On bool `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if err := s.Drive.SetInPhotos(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), in.On); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// shared lets members of a shared folder use a route about the node in the path.
func (s *server) shared(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) { h(w, s.asMember(r, r.PathValue("id"))) }
}

// sharedUpload does the same for an upload in progress, by where it is going.
func (s *server) sharedUpload(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if parent, err := s.Drive.UploadParent(r.Context(), r.PathValue("id")); err == nil {
			r = s.asMember(r, parent)
		}
		h(w, r)
	}
}

// inScope reports whether a member may name these nodes. It is true for anyone
// acting for themselves.
func (s *server) inScope(r *http.Request, ids ...string) bool {
	scope := scopeFrom(r.Context())
	if scope == nil {
		return true
	}
	for _, id := range ids {
		if _, err := s.Drive.GetWithin(r.Context(), userFrom(r.Context()).ID, scope.root, id); err != nil {
			return false
		}
	}
	return true
}

// isSharedRoot reports whether a member is trying to change the shared folder
// itself, which only its owner can.
func isSharedRoot(r *http.Request) bool {
	scope := scopeFrom(r.Context())
	return scope != nil && (scope.root == r.PathValue("id") || scope.rights.Root)
}

// mayPutIn reports whether what a member moves may go into this folder. With shares of nested folders their
// rights there can be less than where it comes from; within one share, the right to change is enough.
func (s *server) mayPutIn(ctx context.Context, scope *memberScope, parentID string) bool {
	if scope == nil {
		return true
	}
	_, _, there, ok, err := s.Drive.SharedScopeRole(ctx, scope.person, parentID)
	return err == nil && ok && (there.Add || there.Change)
}

// errOnlyOwner is notOwner's refusal, for one of many answered together (K1770).
var errOnlyOwner = errors.New("only the person who shared this folder can do that")

func notOwner(w http.ResponseWriter) {
	writeError(w, http.StatusForbidden, "not_owner", errOnlyOwner.Error())
}

func (s *server) members(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.Members(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) addMember(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in struct {
		Username  string `json:"username"`
		CanAdd    *bool  `json:"can_add"`    // left out: yes
		CanChange *bool  `json:"can_change"` // left out: yes, as members always could
		CanDelete *bool  `json:"can_delete"` // left out: as can_change (so K603's "adds only" stays that)
	}
	if !readJSON(w, r, &in) {
		return
	}
	pick := func(v *bool, otherwise bool) bool {
		if v == nil {
			return otherwise
		}
		return *v
	}
	rights := drive.Rights{Add: pick(in.CanAdd, true), Change: pick(in.CanChange, true)}
	rights.Delete = pick(in.CanDelete, rights.Change)
	// One's own folder first: this is not for asking which accounts there are, and is limited like the search.
	if _, err := s.Drive.Get(r.Context(), u.ID, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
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
	if !s.notInVault(w, r, u.ID, r.PathValue("id")) {
		return
	}
	if err := s.Drive.AddMember(r.Context(), u.ID, r.PathValue("id"), to.ID, rights); err != nil {
		s.fail(w, r, err)
		return
	}
	s.Log.Info("folder shared", "user", u.Username, "node", r.PathValue("id"), "with", to.Username)
	w.WriteHeader(http.StatusNoContent)
}

// removeMember is for the owner, or for members leaving on their own.
func (s *server) removeMember(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	node, member := r.PathValue("id"), r.PathValue("member")
	if member != u.ID {
		if _, err := s.Drive.Get(r.Context(), u.ID, node); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	if err := s.Drive.RemoveMember(r.Context(), node, member); err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// folderTrash lists what was deleted from a shared folder, for anyone in it.
func (s *server) folderTrash(w http.ResponseWriter, r *http.Request) {
	id := userFrom(r.Context()).ID
	if _, err := s.Drive.Get(r.Context(), id, r.PathValue("id")); err != nil {
		s.fail(w, r, err)
		return
	}
	member := ""
	if scope := scopeFrom(r.Context()); scope != nil {
		member = scope.person // not what its owner deleted before they were in it
	}
	items, err := s.Drive.TrashWithin(r.Context(), id, r.PathValue("id"), member)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}
