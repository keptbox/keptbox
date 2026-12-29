package desktop

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// A big upload that is cut off (the line, the laptop shut, the program quit) goes on where the server got
// to, in the next pass or the next run (ADR 0072). For that its place on the server is kept in a file beside the
// state, by path. It is used only for the same bytes, going to the same place, against the same revision.

// placeFrom is the size from which an upload's place is kept: a smaller file is sent again as fast.
const placeFrom = 8 << 20

// uploadsKept is how long the server keeps an unfinished upload (drive.UploadTTL).
const uploadsKept = 7 * 24 * time.Hour

// place is where an unfinished upload is on the server, and what it is of.
type place struct {
	Location string `json:"location"`
	Parent   string `json:"parent"`
	Node     string `json:"node,omitempty"` // the file it replaces, at the revision
	Rev      int64  `json:"rev,omitempty"`
	Hash     string `json:"hash"`
	Size     int64  `json:"size"`
	Mtime    int64  `json:"mtime"`
	At       int64  `json:"at"`
	// Of one that goes into the vault: its name there, and its key and what it is of, sealed for this computer (vaultdrop.Dropper.Keep).
	Name   string `json:"name,omitempty"`
	Sealed string `json:"sealed,omitempty"`
}

func (p place) same(q place) bool {
	p.Location, q.Location, p.At, q.At = "", "", 0, 0
	return p == q
}

// places are the unfinished uploads of one folder. The file is read when first needed; one that cannot be
// read or written costs only that an upload begins again.
type places struct {
	mu   sync.Mutex
	file string
	all  map[string]place
}

func (s *places) load() {
	if s.all != nil {
		return
	}
	s.all = map[string]place{}
	if b, err := os.ReadFile(s.file); err == nil {
		if json.Unmarshal(b, &s.all) != nil || s.all == nil {
			s.all = map[string]place{}
		}
	}
	for p, at := range s.all {
		if !strings.HasPrefix(at.Location, uploadsAt) {
			delete(s.all, p) // asked about and deleted: nothing but an upload
		}
	}
}

func (s *places) get(p string) (place, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	at, ok := s.all[p]
	return at, ok
}

// put keeps p's place, or forgets it (nil). Those the server has let go of by now go too.
func (s *places) put(p string, at *place) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.load()
	if _, ok := s.all[p]; !ok && at == nil {
		return
	}
	delete(s.all, p)
	old := time.Now().Add(-uploadsKept).UnixMilli()
	for q, kept := range s.all {
		if kept.At < old {
			delete(s.all, q)
		}
	}
	if at != nil {
		s.all[p] = *at
	}
	if len(s.all) == 0 {
		os.Remove(s.file)
		return
	}
	b, err := json.Marshal(s.all)
	if err != nil {
		return
	}
	tmp := s.file + ".new"
	if os.WriteFile(tmp, b, 0o600) == nil {
		replaceFile(tmp, s.file)
	}
}

// arrived is how much of an upload the server has.
func (r *Remote) arrived(ctx context.Context, loc string, size int64) (int64, error) {
	res, err := r.do(ctx, http.MethodHead, loc, nil, map[string]string{"Tus-Resumable": "1.0.0"})
	if err != nil {
		return 0, err
	}
	res.Body.Close()
	got, err := strconv.ParseInt(res.Header.Get("Upload-Offset"), 10, 64)
	if err != nil || got < 0 || got > size {
		return 0, &APIError{Status: http.StatusGone, Message: "the server has another upload there"}
	}
	return got, nil
}

// letGo tells the server that an unfinished upload is not wanted: it takes room there until it is.
func (r *Remote) letGo(ctx context.Context, loc string) {
	if res, err := r.do(ctx, http.MethodDelete, loc, nil, map[string]string{"Tus-Resumable": "1.0.0"}); err == nil {
		res.Body.Close()
	}
}

func isGone(err error) bool {
	return IsStatus(err, http.StatusNotFound) || IsStatus(err, http.StatusGone)
}
