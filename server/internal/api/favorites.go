package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// person is who is really asking. Inside a shared folder a member acts as the owner, but a heart is
// their own.
func person(r *http.Request) string {
	if scope := scopeFrom(r.Context()); scope != nil {
		return scope.person
	}
	return userFrom(r.Context()).ID
}

func (s *server) setFavorite(on bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := s.Drive.SetFavorite(r.Context(), userFrom(r.Context()).ID, r.PathValue("id"), on)
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case err == drive.ErrNotFavorable:
			writeError(w, http.StatusBadRequest, "not_favorable", err.Error())
		default:
			s.fail(w, r, err)
		}
	}
}

func (s *server) favorites(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.Favorites(r.Context(), userFrom(r.Context()).ID, 1000)
	if err == nil {
		items, err = s.Drive.WithDurations(r.Context(), items)
	}
	items, err = s.withSongs(r, items, err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// withSongs says of a list's music what the files say. Not where they lie: whoever a single file is shared with is not
// told the name of its folder.
func (s *server) withSongs(r *http.Request, items []drive.Node, err error) ([]drive.Node, error) {
	if err != nil {
		return items, err
	}
	items, err = s.Drive.WithSongs(r.Context(), items)
	for _, n := range items {
		if n.Song != nil {
			n.Song.Folder = ""
		}
	}
	return items, err
}

// withFavorites marks a list for whoever is really asking.
func (s *server) withFavorites(r *http.Request, items []drive.Node, err error) ([]drive.Node, error) {
	if err != nil {
		return items, err
	}
	return s.Drive.WithFavorites(r.Context(), person(r), items)
}

// People one can share with, found by the start of a name: at least two letters, at most five names,
// no one else's address. Anyone signed in can do this, which on a family's server is the point; the
// limit is against reading out the whole list.
const searchPage, searchMost = 5, 50

// longestName is the longest user name or display name there is, in bytes: anything longer finds nobody, and SQLite refuses to look.
const longestName = 100

func (s *server) searchUsers(w http.ResponseWriter, r *http.Request) {
	me := userFrom(r.Context())
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	type found struct {
		ID          string `json:"id"`
		Username    string `json:"username"`
		DisplayName string `json:"display_name"`
	}
	out := []found{}
	if len([]rune(q)) < 2 || len(q) > longestName {
		writeJSON(w, http.StatusOK, map[string]any{"items": out})
		return
	}
	if !s.maySearch(w, me.ID) {
		return
	}
	// A page of five, and "more" for the next (K714); never past the fiftieth, so that the list of
	// accounts is not read out page by page. The rate limit above counts each page.
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))
	offset = max(0, min(offset, searchMost-searchPage))
	users, err := s.Auth.SearchUsers(r.Context(), q, me.ID, searchPage+1, offset)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	more := len(users) > searchPage && offset+searchPage < searchMost
	if len(users) > searchPage {
		users = users[:searchPage]
	}
	for _, u := range users {
		out = append(out, found{u.ID, u.Username, u.DisplayName})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "more": more})
}
