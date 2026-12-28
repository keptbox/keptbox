package importer

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Dropbox's list comes in pages, and all of it is kept: together they have a limit, not each for itself.
func TestDropboxsListHasALimitOverAllPages(t *testing.T) {
	defer func(was int) { mostListed = was }(mostListed)
	mostListed = 4000
	pages := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		pages++
		json.NewEncoder(w).Encode(map[string]any{"cursor": "on", "has_more": pages < 50, "entries": []map[string]any{
			{".tag": "file", "id": "id:x", "name": strings.Repeat("n", 400), "path_lower": "/" + strings.Repeat("n", 400)}}})
	}))
	defer srv.Close()
	c := &dropbox{client: srv.Client(), hosts: DropboxHosts{API: srv.URL}, token_: "t"}
	if all, err := c.listAll(context.Background()); !errors.Is(err, ErrTooMany) || pages > 6 {
		t.Fatalf("%d entries in %d pages: %v", len(all), pages, err)
	}
	mostListed, pages = 1<<20, 0
	if all, err := c.listAll(context.Background()); err != nil || len(all) != 50 {
		t.Fatalf("%d entries: %v", len(all), err)
	}
}

// A page that begins and never ends held the import for good, and with it every other one of that person.
func TestAPageOfDropboxsListThatNeverEndsIsLeft(t *testing.T) {
	defer func(was time.Duration) { answerWithin = was }(answerWithin)
	answerWithin = 100 * time.Millisecond
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"entries":[`))
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	c := &dropbox{client: srv.Client(), hosts: DropboxHosts{API: srv.URL}, token_: "t"}
	ctx, stop := context.WithTimeout(context.Background(), 10*time.Second)
	defer stop()
	if _, err := c.listAll(ctx); err == nil || ctx.Err() != nil {
		t.Fatalf("%v, after ten seconds: %v", err, ctx.Err())
	}
}
