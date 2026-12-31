package api

import (
	"math"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/keptbox/keptbox/server/internal/drive"
)

// onThisDay returns photos of a date in earlier years. The client names the date:
// it knows what day it is where the person is.
func (s *server) onThisDay(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	month, errM := strconv.Atoi(q.Get("month"))
	day, errD := strconv.Atoi(q.Get("day"))
	year, errY := strconv.Atoi(q.Get("year"))
	if errM != nil || errD != nil || errY != nil || month < 1 || month > 12 || day < 1 || day > 31 || year < 1900 || year > 2200 {
		writeError(w, http.StatusBadRequest, "bad_request", "give month, day and year")
		return
	}
	items, err := s.Drive.OnThisDay(r.Context(), userFrom(r.Context()).ID, month, day, year, 200)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) photoPlaces(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.PhotoPlaces(r.Context(), userFrom(r.Context()).ID, 50000)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (s *server) browse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := drive.BrowseQuery{Category: q.Get("type"), Sort: q.Get("sort"), Limit: 1000, NoDisks: q.Get("no_disks") == "1", NoHidden: q.Get("no_hidden") == "1"}
	if query.Category != "" && !slices.Contains(drive.Categories, query.Category) {
		writeError(w, http.StatusBadRequest, "bad_request", "type must be one of images, videos, audio, documents, archives, other")
		return
	}
	if !drive.ValidBrowseSort(query.Sort) {
		writeError(w, http.StatusBadRequest, "bad_request", "sort must be one of date, oldest, size, smallest, name, name-desc, type, type-desc, taken")
		return
	}
	minSize, ok := wholeNumber(q.Get("min_size"))
	if !ok {
		writeError(w, http.StatusBadRequest, "bad_request", "min_size must be a whole number of bytes")
		return
	}
	days, ok := wholeNumber(q.Get("older_than_days"))
	if !ok || days > maxAgeDays {
		writeError(w, http.StatusBadRequest, "bad_request", "older_than_days must be a whole number of days")
		return
	}
	limit, ok := wholeNumber(q.Get("limit"))
	if !ok || limit > 1000 {
		writeError(w, http.StatusBadRequest, "bad_request", "limit must be a whole number up to 1000")
		return
	}
	offset, ok := wholeNumber(q.Get("offset"))
	if !ok || offset > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "bad_request", "offset must be a whole number")
		return
	}
	if limit > 0 {
		query.Limit = int(limit)
	}
	query.Offset = int(offset)
	query.MinSize = minSize
	if days > 0 {
		query.ModifiedUntil = time.Now().AddDate(0, 0, -int(days)).UnixMilli()
	}
	items, more, err := s.Drive.BrowsePage(r.Context(), userFrom(r.Context()).ID, query)
	if err == nil {
		items, err = s.Drive.WithDurations(r.Context(), items)
	}
	if err == nil {
		items, err = s.Drive.WithSongs(r.Context(), items)
	}
	items, err = s.withFavorites(r, items, err)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "more": more})
}

// A hundred years: more than any file's age, and small enough that the date
// arithmetic cannot overflow.
const maxAgeDays = 36500

// wholeNumber reads an optional query value: empty is 0, negative is refused.
func wholeNumber(s string) (int64, bool) {
	if s == "" {
		return 0, true
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil && n >= 0
}

func (s *server) disks(w http.ResponseWriter, r *http.Request) {
	items, err := s.Drive.Disks(r.Context(), userFrom(r.Context()).ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// storageReport says where the space goes and how much is left. Left is what this person can
// still use: what remains of their quota, but never more than the disk has. Without a quota
// it is the disk itself, which the report then shows to someone who is not an administrator:
// on a server for a family that is what they want to know, and uploads reveal it anyway.
func (s *server) storageReport(w http.ResponseWriter, r *http.Request) {
	user := userFrom(r.Context())
	// ?summary=1: the kinds and the trash only, quick, for the app's home (K1733).
	var report drive.Report
	var err error
	// ?disk=: one disk's summary (ADR 0044), its own room; quotas do not count disks.
	if disk := r.URL.Query().Get("disk"); disk != "" {
		report, free, total, err := s.Drive.DiskSummary(r.Context(), user.ID, disk)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, struct {
			drive.Report
			FreeBytes  int64 `json:"free_bytes"`
			TotalBytes int64 `json:"total_bytes"`
		}{report, free, total})
		return
	}
	if r.URL.Query().Get("summary") == "1" {
		report, err = s.Drive.Summary(r.Context(), user.ID)
	} else {
		report, err = s.Drive.Report(r.Context(), user.ID, 50)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := struct {
		drive.Report
		FreeBytes  *int64 `json:"free_bytes,omitempty"`
		TotalBytes *int64 `json:"total_bytes,omitempty"`
		// Quota: the total is the person's share, not a disk, so nothing else takes room in it.
		Quota bool `json:"quota,omitempty"`
		// LimitedByDisk: the server's disk has less room left than the share, and that is what is free.
		LimitedByDisk bool `json:"limited_by_disk,omitempty"`
	}{Report: report}
	free, total, known := s.Drive.DiskSpace()
	if user.QuotaBytes != nil {
		used, err := s.Drive.Usage(r.Context(), user.ID)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		left := max(0, *user.QuotaBytes-used)
		if known && free < left {
			left, out.LimitedByDisk = free, true
		}
		out.FreeBytes, out.TotalBytes, out.Quota = &left, user.QuotaBytes, true
	} else if known {
		out.FreeBytes, out.TotalBytes = &free, &total
	}
	writeJSON(w, http.StatusOK, out)
}

// duplicates lists the person's identical files, for cleaning up.
func (s *server) duplicates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	offset, ok := wholeNumber(q.Get("offset"))
	if !ok || offset > math.MaxInt32 {
		writeError(w, http.StatusBadRequest, "bad_request", "offset must be a whole number")
		return
	}
	limit, ok := wholeNumber(q.Get("limit"))
	if !ok || limit > 500 {
		writeError(w, http.StatusBadRequest, "bad_request", "limit must be a whole number up to 500")
		return
	}
	if limit == 0 {
		limit = 200
	}
	out, err := s.Drive.DuplicatesPage(r.Context(), userFrom(r.Context()).ID, int(offset), int(limit))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) activity(w http.ResponseWriter, r *http.Request) {
	// A page at a time for whoever asks (?before=<seq>&limit=n); 200 at once as before for whoever does not.
	q := r.URL.Query()
	limit, before := 200, int64(0)
	if v := q.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 200 {
			writeError(w, http.StatusBadRequest, "bad_request", "limit must be between 1 and 200")
			return
		}
		limit = n
	}
	if v := q.Get("before"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n < 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "before must be a non-negative number")
			return
		}
		before = n
	}
	var ops []string
	if v := q.Get("ops"); v != "" {
		for _, o := range strings.Split(v, ",") {
			if !slices.Contains(drive.ActivityOps, o) {
				writeError(w, http.StatusBadRequest, "bad_request", "ops are some of: "+strings.Join(drive.ActivityOps, ", "))
				return
			}
			ops = append(ops, o)
		}
	}
	items, err := s.Drive.Activity(r.Context(), userFrom(r.Context()).ID, before, limit, ops...)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// verifyContents answers, for a phone about to free its own space, which of its files are safely here.
func (s *server) verifyContents(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []drive.Content `json:"items"`
		// A sum made earlier will do: for finding candidates, never for what is about to be deleted.
		Known bool `json:"known"`
		// Trashed asks about files in the trash instead: always read from the disk.
		Trashed bool `json:"trashed"`
		// Backup asks what a phone's backup need not send: wherever it is here, attached disks too.
		Backup bool `json:"backup"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > maxVerified {
		writeError(w, http.StatusBadRequest, "bad_request", "at most "+strconv.Itoa(maxVerified)+" at a time")
		return
	}
	for _, c := range in.Items {
		if !isSHA256(c.SHA256) || c.Size <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "each item needs a sha256 and a size")
			return
		}
	}
	if !in.Known { // whole files are read
		release, err := s.summing.wait(r.Context(), userFrom(r.Context()).ID)
		if err != nil {
			return // the client went away while waiting
		}
		defer release()
	}
	var found []drive.Content
	var err error
	if in.Backup {
		if in.Trashed {
			writeError(w, http.StatusBadRequest, "bad_request", "backup asks about live files, not the trash")
			return
		}
		found, err = s.Drive.BackedUp(r.Context(), userFrom(r.Context()).ID, in.Items)
	} else if in.Trashed {
		found, err = s.Drive.HaveInTrash(r.Context(), userFrom(r.Context()).ID, in.Items)
	} else {
		found, err = s.Drive.HaveContents(r.Context(), userFrom(r.Context()).ID, in.Items, in.Known)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": found})
}

// Each one is read from the disk: the phone asks for a few at a time.
const maxVerified = 100

// compareFiles answers, for a phone about to delete photos it shows as backed up, whether the files they are backed up
// by hold what it has (ADR 0085).
func (s *server) compareFiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Items []drive.Content `json:"items"`
		// A sum made earlier will do: where the phone's own trash keeps what it deletes.
		Known bool `json:"known"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Items) > maxVerified {
		writeError(w, http.StatusBadRequest, "bad_request", "at most "+strconv.Itoa(maxVerified)+" at a time")
		return
	}
	for _, c := range in.Items {
		if c.ID == "" || !isSHA256(c.SHA256) || c.Size <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "each item needs an id, a sha256 and a size")
			return
		}
	}
	if !in.Known { // whole files are read
		release, err := s.summing.wait(r.Context(), userFrom(r.Context()).ID)
		if err != nil {
			return // the client went away while waiting
		}
		defer release()
	}
	states, err := s.Drive.Compare(r.Context(), userFrom(r.Context()).ID, in.Items, in.Known)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	items := make([]map[string]string, len(states))
	for i, state := range states {
		items[i] = map[string]string{"id": in.Items[i].ID, "state": state}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// haveSizes answers which of these lengths some file of the person has, for a phone's backup to know what to hash.
func (s *server) haveSizes(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Sizes []int64 `json:"sizes"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.Sizes) > maxSizes {
		writeError(w, http.StatusBadRequest, "bad_request", "at most "+strconv.Itoa(maxSizes)+" at a time")
		return
	}
	for _, size := range in.Sizes {
		if size <= 0 {
			writeError(w, http.StatusBadRequest, "bad_request", "a size is above zero")
			return
		}
	}
	found, err := s.Drive.HaveSizes(r.Context(), userFrom(r.Context()).ID, in.Sizes)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sizes": found})
}

const maxSizes = 500

// goneFiles answers which files a phone's photos are paired with are no longer here, and when it asks for that ("never"), which of
// those this account never had: what a server lost that was put back from a backup, and not what somebody deleted (ADR 0138).
func (s *server) goneFiles(w http.ResponseWriter, r *http.Request) {
	var in struct {
		IDs   []string `json:"ids"`
		Never bool     `json:"never"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.IDs) > maxSizes {
		writeError(w, http.StatusBadRequest, "bad_request", "at most "+strconv.Itoa(maxSizes)+" at a time")
		return
	}
	me := userFrom(r.Context()).ID
	gone, err := s.Drive.Gone(r.Context(), me, in.IDs)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	out := map[string]any{"gone": gone}
	if in.Never {
		never, err := s.Drive.Never(r.Context(), me, gone)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		out["never"] = never
	}
	writeJSON(w, http.StatusOK, out)
}

// isSHA256 is 64 hex digits, in the lower case the hashes are kept in.
func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
