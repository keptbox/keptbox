package api

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
)

const maxCustomCSS = 64 << 10

func (s *server) readCustomCSS(ctx context.Context) (string, error) {
	var css string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM server_settings WHERE key = 'custom_css'`).Scan(&css)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return css, err
}

// customCSS serves the administrator's stylesheet, to everyone, sign-in and
// share pages included. It is a file of its own, so the Content-Security-Policy
// stays as it is: its url()s and @imports are held to the same rules as
// the rest of the page.
func (s *server) customCSS(w http.ResponseWriter, r *http.Request) {
	css, err := s.readCustomCSS(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/css; charset=utf-8")
	h.Set("Cache-Control", "no-cache")
	etag := fmt.Sprintf(`"%x"`, sha256.Sum256([]byte(css)))
	h.Set("ETag", etag)
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Write([]byte(css))
}

func (s *server) adminCustomCSS(w http.ResponseWriter, r *http.Request) {
	css, err := s.readCustomCSS(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"css": css})
}

func (s *server) adminSetCustomCSS(w http.ResponseWriter, r *http.Request) {
	var in struct {
		CSS string `json:"css"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if len(in.CSS) > maxCustomCSS {
		writeError(w, http.StatusRequestEntityTooLarge, "too_large", "custom CSS can be at most 64 KiB")
		return
	}
	_, err := s.DB.ExecContext(r.Context(),
		`INSERT INTO server_settings (key, value) VALUES ('custom_css', ?)
		 ON CONFLICT (key) DO UPDATE SET value = excluded.value`, in.CSS)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
