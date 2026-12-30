package api

import (
	"cmp"
	"context"
	"errors"
	"net/http"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// Many at once (K1774): bring back, delete for good, move, mark and take out of an album in one request,
// as many to the trash already went (K1770). What may not happen is said for each and stops nothing else.

// maxMany is the most in one request: the apps send a thousand at a time.
const maxMany = 10000

// errMayNotMove and errMayNotRestore are a member's request among many where they may not.
var (
	errMayNotMove    = errors.New("you may not rename or move in this folder")
	errMayNotRestore = errors.New("you may not bring back from the trash in this folder")
)

type refusal struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// said turns refusals into what the apps get: each with its code and its message.
func (s *server) said(r *http.Request, refused []drive.TrashRefusal) []refusal {
	out := []refusal{}
	for _, f := range refused {
		code, message := s.errorCode(r, f.Err)
		out = append(out, refusal{ID: f.ID, Code: code, Message: message})
	}
	return out
}

// viaOwners runs again, as their owners, the ones refused as not found that are inside a folder shared with
// the person, where [right] lets them; the shared folder itself only its owner may, and without the right
// [notAllowed] is said. [run] does them as the owner, the person the actor; it answers what still did not.
func (s *server) viaOwners(r *http.Request, left []drive.TrashRefusal, right func(drive.Rights) bool, notAllowed error,
	run func(ctx context.Context, owner, root string, ids []string) ([]drive.TrashRefusal, error)) ([]drive.TrashRefusal, error) {
	ctx, user := r.Context(), userFrom(r.Context())
	out := []drive.TrashRefusal{}
	type scope struct{ owner, root string }
	byScope := map[scope][]string{}
	for _, f := range left {
		if errors.Is(f.Err, drive.ErrNotFound) {
			owner, root, rights, ok, err := s.Drive.SharedScopeRole(ctx, user.ID, f.ID)
			switch {
			case err == nil && ok && rights.Root:
				out = append(out, drive.TrashRefusal{ID: f.ID, Err: errOnlyOwner})
				continue
			case err == nil && ok && right(rights):
				k := scope{owner, root}
				byScope[k] = append(byScope[k], f.ID)
				continue
			case err == nil && ok:
				out = append(out, drive.TrashRefusal{ID: f.ID, Err: notAllowed})
				continue
			}
		}
		out = append(out, f)
	}
	for k, ids := range byScope {
		still, err := run(drive.WithinFolder(drive.WithActor(ctx, user.ID), k.root), k.owner, k.root, ids)
		if err != nil {
			return out, err
		}
		out = append(out, still...)
	}
	return out, nil
}

func readIDs(w http.ResponseWriter, r *http.Request) ([]string, bool) {
	var in struct {
		IDs []string `json:"ids"`
	}
	if !readJSON(w, r, &in) {
		return nil, false
	}
	if len(in.IDs) > maxMany {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 at a time")
		return nil, false
	}
	return in.IDs, true
}

// purgeMany deletes these, in the person's trash, for good.
func (s *server) purgeMany(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	// The person may leave meanwhile: what was asked for still happens.
	purged, refused, err := s.Drive.PurgeMany(context.WithoutCancel(r.Context()), userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purged": purged, "refused": s.said(r, refused)})
}

// restoreMany brings these back from the trash: the person's own, and in a folder shared with them where
// they may delete, as one at a time.
func (s *server) restoreMany(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	ctx := context.WithoutCancel(r.Context())
	restored, left, err := s.Drive.RestoreMany(ctx, userFrom(r.Context()).ID, ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	refused, err := s.viaOwners(r, left, canDelete, errMayNotRestore, func(ctx context.Context, owner, _ string, ids []string) ([]drive.TrashRefusal, error) {
		back, still, err := s.Drive.RestoreMany(context.WithoutCancel(ctx), owner, ids)
		restored = append(restored, back...)
		return still, err
	})
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"restored": restored, "refused": s.said(r, refused)})
}

// moveMany moves these into one folder, each at the revision the person saw. In a folder shared with
// them, with the right to change there, and into a folder of the same share.
func (s *server) moveMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items      []drive.TrashItem `json:"items"`
		ParentID   string            `json:"parent_id"`
		Background bool              `json:"background"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > maxMany || in.ParentID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "send parent_id and at most 10000 items")
		return
	}
	s.work(w, r, "move", in.ParentID, len(in.Items), in.Background, func(r *http.Request) ([]drive.Node, []refusal, error) {
		return s.moveThese(r, in.Items, in.ParentID)
	})
}

func (s *server) moveThese(r *http.Request, items []drive.TrashItem, parentID string) ([]drive.Node, []refusal, error) {
	ctx, user := r.Context(), userFrom(r.Context())
	var mine []drive.TrashItem
	refused := []drive.TrashRefusal{}
	revs := map[string]int64{}
	for _, it := range items {
		revs[it.ID] = it.Rev
		if vault, err := s.Drive.IsVaultFolder(ctx, user.ID, it.ID); err != nil || vault {
			refused = append(refused, drive.TrashRefusal{ID: it.ID, Err: cmp.Or(err, drive.ErrVaultFolder)})
			continue
		}
		mine = append(mine, it)
	}
	moved, left, err := s.Drive.MoveMany(ctx, user.ID, mine, parentID)
	if err != nil {
		return moved, s.said(r, append(refused, left...)), err
	}
	still, err := s.viaOwners(r, left, canChange, errMayNotMove, func(ctx context.Context, owner, root string, ids []string) ([]drive.TrashRefusal, error) {
		no := func(why error) ([]drive.TrashRefusal, error) {
			out := []drive.TrashRefusal{}
			for _, id := range ids {
				out = append(out, drive.TrashRefusal{ID: id, Err: why})
			}
			return out, nil
		}
		if _, err := s.Drive.GetWithin(ctx, owner, root, parentID); err != nil {
			return no(drive.ErrNotFound) // not into another share or out of it
		}
		if !s.mayPutIn(ctx, &memberScope{person: user.ID}, parentID) {
			return no(errMayNotAdd)
		}
		items := make([]drive.TrashItem, len(ids))
		for i, id := range ids {
			items[i] = drive.TrashItem{ID: id, Rev: revs[id]}
		}
		went, not, err := s.Drive.MoveMany(ctx, owner, items, parentID)
		moved = append(moved, went...)
		return not, err
	})
	return moved, s.said(r, append(refused, still...)), err
}

// favoriteMany marks these, or unmarks them.
func (s *server) favoriteMany(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs []string `json:"ids"`
		On  bool     `json:"on"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) > maxMany {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 at a time")
		return
	}
	done, refused, err := s.Drive.SetFavorites(r.Context(), userFrom(r.Context()).ID, in.IDs, in.On)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"done": done, "refused": s.said(r, refused)})
}

// removeManyFromAlbum takes these out of an album.
func (s *server) removeManyFromAlbum(w http.ResponseWriter, r *http.Request) {
	ids, ok := readIDs(w, r)
	if !ok {
		return
	}
	removed, err := s.Drive.RemoveManyFromAlbum(r.Context(), userFrom(r.Context()).ID, r.PathValue("album"), ids)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"removed": removed})
}

// cleanDuplicates moves the extra copies of same files to the trash (K1775): for each group the one kept
// and those to go, at the revisions seen. Each is first compared with the one kept, byte for byte; one that
// differs stays, said with why.
func (s *server) cleanDuplicates(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Groups []struct {
			Keep   string            `json:"keep"`
			Remove []drive.TrashItem `json:"remove"`
		} `json:"groups"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	total := 0
	for _, g := range in.Groups {
		total += len(g.Remove)
	}
	if total > maxMany {
		writeError(w, http.StatusBadRequest, "bad_request", "at most 10000 at a time")
		return
	}
	release, err := s.unpacking.wait(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		return // the client went away before its turn
	}
	defer release()
	// One clean-up at a time: Stop on the background run must stop all that moves this person's copies.
	endSingle, ok := s.dupClean.beginSingle(userFrom(r.Context()).ID)
	if !ok {
		s.fail(w, r, errCleanRunning)
		return
	}
	defer endSingle()
	if hook := onSingleClean; hook != nil {
		hook()
	}
	// It reads every copy through once per group, which takes long on big files: what was asked for still happens.
	ctx, user := context.WithoutCancel(r.Context()), userFrom(r.Context())
	refused := []drive.TrashRefusal{}
	var groups []drive.DuplicateTrashGroup
	kept := map[string]bool{}
	for _, g := range in.Groups {
		if g.Keep != "" {
			kept[g.Keep] = true
		}
	}
	seen := map[string]bool{} // one file named a thousand times is read once
	for _, g := range in.Groups {
		var ids []string
		revs := map[string]int64{}
		for _, it := range g.Remove {
			if seen[it.ID] {
				continue
			}
			seen[it.ID] = true
			if it.ID == g.Keep || kept[it.ID] {
				refused = append(refused, drive.TrashRefusal{ID: it.ID, Err: drive.ErrNotSame})
				continue
			}
			ids = append(ids, it.ID)
			revs[it.ID] = it.Rev
		}
		if len(ids) == 0 {
			continue
		}
		if !allowedStill(w, r) { // as the background run: signed out or disabled, it stops
			return
		}
		group, sameRefused, err := s.Drive.SameGroup(ctx, user.ID, g.Keep, ids)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		refused = append(refused, sameRefused...)
		items := group.Items[:0]
		for _, it := range group.Items {
			if it.Node.Rev != revs[it.Node.ID] {
				refused = append(refused, drive.TrashRefusal{ID: it.Node.ID, Err: drive.ErrStale})
				continue
			}
			items = append(items, it)
		}
		if group.Items = items; len(items) > 0 {
			groups = append(groups, group)
		}
	}
	if !allowedStill(w, r) {
		return
	}
	trashedNodes, left, err := s.Drive.TrashDuplicateGroups(ctx, user.ID, groups)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	trashed := make([]string, len(trashedNodes))
	for i, n := range trashedNodes {
		trashed[i] = n.ID
	}
	writeJSON(w, http.StatusOK, map[string]any{"trashed": trashed, "refused": s.said(r, append(refused, left...))})
}
