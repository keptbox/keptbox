package desktop_test

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestTrashNeedsExactProof(t *testing.T) {
	w, _ := demandWorld(t)
	for _, name := range []string{"sent", "edited", "raced"} {
		w.write(name, "abc")
	}
	w.sync()
	id := w.at("sent").ID
	raced := w.at("raced").ID
	w.write("edited", "xyz")
	w.write("unsent", "abc")
	v := w.e.View()
	for _, name := range []string{"sent", "edited", "unsent", "raced"} {
		if code := v.Unlink(nil, &fuse.InHeader{NodeId: 1}, name); code != fuse.OK {
			t.Fatal(code)
		}
	}
	const dir = ".keptbox/trash/2026-12-01T14.05.00/"
	// An older server answers about live files only: nothing goes without proof.
	real := w.e.R
	w.e.R = desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/files/verify" {
			return http.DefaultTransport.RoundTrip(r)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"items":[]}`))}, nil
	})})
	w.approve()
	w.sync()
	w.e.R = real
	for _, name := range []string{"sent", "edited", "unsent", "raced"} {
		if _, ok := w.read(dir + name); !ok {
			t.Fatal("removed without proof", name)
		}
	}
	const sum = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	answer := "other"
	checked := 0
	remote := desktop.NewRemote(w.url, w.r.Token(), &http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/files/verify" {
			return http.DefaultTransport.RoundTrip(r)
		}
		var q struct {
			Known   bool
			Trashed bool
			Items   []struct {
				Size   int64
				SHA256 string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil || q.Known || !q.Trashed || len(q.Items) != 1 || q.Items[0].SHA256 != sum || q.Items[0].Size != 3 || r.Method != "POST" {
			t.Fatal("unexpected verification", q, err)
		}
		checked++
		if answer == raced {
			w.write(dir+"raced", "new")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"items":[{"id":"` + answer + `","size":3,"sha256":"` + sum + `"}]}`))}, nil
	})})
	e, err := desktop.NewEngine(w.e.F, remote)
	if err != nil {
		t.Fatal(err)
	}
	w.e = e
	w.sync()
	if checked == 0 {
		t.Error("no fresh check after restart")
	}
	if _, ok := w.read(dir + "sent"); !ok {
		t.Fatal("deleted for a different node")
	}
	answer = id
	w.sync()
	if _, ok := w.read(dir + "sent"); ok {
		t.Error("verified copy still taking space")
	}
	answer = raced
	w.sync()
	for name, want := range map[string]string{"unsent": "abc", "edited": "xyz", "raced": "new"} {
		if got, _ := w.read(dir + name); got != want {
			t.Error(name, got)
		}
	}
}

// With the real server: the copy of a file the server has in its trash, whole, goes by itself; a file
// that never reached the server keeps its copy.
func TestServerConfirmsTrashCopy(t *testing.T) {
	w, _ := demandWorld(t)
	w.write("sent", "abc")
	w.sync()
	w.write("unsent", "def")
	v := w.e.View()
	for _, name := range []string{"sent", "unsent"} {
		if code := v.Unlink(nil, &fuse.InHeader{NodeId: 1}, name); code != fuse.OK {
			t.Fatal(code)
		}
	}
	const dir = ".keptbox/trash/2026-12-01T14.05.00/"
	w.approve()
	w.sync()
	w.sync()
	if _, ok := w.read(dir + "sent"); ok {
		t.Error("the server holds this one whole in its trash, yet the copy stays")
	}
	if got, _ := w.read(dir + "unsent"); got != "def" {
		t.Errorf("the only copy of a file the server never had: %q", got)
	}
}
