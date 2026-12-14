package api

import (
	"net/http"
	"strconv"
)

// part cuts a list to ?limit= items from ?offset= (K819, K901): a big list shows its first part at once
// while the rest follows. paged is false without a limit (the whole list, as before); ok is false after it
// has written why the request was refused.
func part[T any](w http.ResponseWriter, r *http.Request, all []T) (items []T, total int, paged, ok bool) {
	q := r.URL.Query()
	if q.Get("limit") == "" {
		return all, len(all), false, true
	}
	limit, lerr := strconv.Atoi(q.Get("limit"))
	offset := 0
	var oerr error
	if q.Get("offset") != "" {
		offset, oerr = strconv.Atoi(q.Get("offset"))
	}
	if lerr != nil || oerr != nil || limit < 1 || limit > 5000 || offset < 0 {
		writeError(w, http.StatusBadRequest, "bad_request", "limit is 1 to 5000, offset 0 or more")
		return nil, 0, false, false
	}
	if offset > len(all) {
		offset = len(all)
	}
	end := min(offset+limit, len(all))
	return all[offset:end], len(all), true, true
}

// writePart answers with a list, or the part of it that was asked for and whether more follows.
func writePart[T any](w http.ResponseWriter, r *http.Request, all []T) {
	items, total, paged, ok := part(w, r, all)
	if !ok {
		return
	}
	if !paged {
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
		return
	}
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset")) // part has checked it
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "more": offset+len(items) < total})
}
