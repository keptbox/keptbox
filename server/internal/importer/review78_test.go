package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// The person's one import is claimed before the other service is asked anything: else a hundred at once all
// ask. Refused, it never was, and the one before is their latest again.
func TestOnlyOneImportAsks(t *testing.T) {
	m, _, user, root := setup(t)
	m.AllowLocal = true
	var asked atomic.Int32
	answer := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		<-answer
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer slow.Close()
	first := make(chan error)
	go func() { first <- m.WebDAV(t.Context(), user, root, slow.URL+"/dav/", "ada", "x") }()
	for asked.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	for _, try := range []func() error{
		func() error { return m.WebDAV(t.Context(), user, root, slow.URL+"/dav/", "ada", "x") },
		func() error { return m.Immich(t.Context(), user, root, slow.URL, "key", ImmichAll) },
	} {
		done := make(chan error, 1)
		go func() { done <- try() }()
		select {
		case err := <-done:
			if !errors.Is(err, ErrRunning) {
				t.Errorf("%v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("a second one asks too")
		}
	}
	close(answer)
	if err := <-first; !errors.Is(err, ErrRefused) {
		t.Errorf("%v", err)
	}
	if j := m.Status(user); j != nil {
		t.Errorf("one that never started: %+v", j)
	}
	// After one that ran, that one is the latest again.
	dav := fakeDAV(t, "ada", "pass")
	defer dav.Close()
	if err := m.WebDAV(t.Context(), user, root, dav.URL+"/dav/", "ada", "pass"); err != nil {
		t.Fatal(err)
	}
	ran := wait(t, m, user)
	if err := m.WebDAV(t.Context(), user, root, dav.URL+"/dav/", "ada", "wrong"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	if j := m.Status(user); j == nil || j.State != "done" || j.Started != ran.Started {
		t.Errorf("%+v", j)
	}
}

// The connections an import made are closed with it: nothing else would ever close them.
func TestAnImportLeavesNoConnection(t *testing.T) {
	m, _, user, root := setup(t)
	m.AllowLocal = true
	var open atomic.Int32
	dav := fakeDAV(t, "ada", "pass")
	defer dav.Close()
	counted := httptest.NewUnstartedServer(dav.Config.Handler)
	counted.Config.ConnState = func(_ net.Conn, s http.ConnState) {
		switch s {
		case http.StateNew:
			open.Add(1)
		case http.StateClosed, http.StateHijacked:
			open.Add(-1)
		}
	}
	counted.Start()
	defer counted.Close()
	if err := m.WebDAV(t.Context(), user, root, counted.URL+"/dav/", "ada", "wrong"); !errors.Is(err, ErrRefused) {
		t.Fatal(err)
	}
	if err := m.WebDAV(t.Context(), user, root, counted.URL+"/dav/", "ada", "pass"); err != nil {
		t.Fatal(err)
	}
	wait(t, m, user)
	for until := time.Now().Add(3 * time.Second); open.Load() > 0 && time.Now().Before(until); {
		time.Sleep(10 * time.Millisecond)
	}
	if n := open.Load(); n != 0 {
		t.Errorf("%d connections still open", n)
	}
}

// An answer that comes a byte at a time holds nothing for good.
func TestAnAnswerWithoutEndIsLeft(t *testing.T) {
	defer func(was time.Duration) { answerWithin = was }(answerWithin)
	answerWithin = 200 * time.Millisecond
	m, _, user, root := setup(t)
	m.AllowLocal = true
	drip := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "PROPFIND" {
			w.WriteHeader(http.StatusMultiStatus)
		}
		for r.Context().Err() == nil {
			fmt.Fprint(w, " ")
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	}))
	defer drip.Close()
	for name, try := range map[string]func() error{
		"webdav": func() error { return m.WebDAV(t.Context(), user, root, drip.URL+"/dav/", "ada", "x") },
		"immich": func() error { return m.Immich(t.Context(), user, root, drip.URL, "key", ImmichAll) },
	} {
		done := make(chan error, 1)
		go func() { done <- try() }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s: no error", name)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: still waiting", name)
		}
	}
}

// A list of nothing but empty items takes many times its size in memory; what has no sane size is left out.
func TestListsInAnswersHaveAnEnd(t *testing.T) {
	var l few[immichAsset]
	if err := json.Unmarshal([]byte("["+strings.Repeat("{},", mostInAnswer)+"{}]"), &l); err == nil {
		t.Error("no end")
	}
	if err := json.Unmarshal([]byte(`[{"id":"a"},{"id":"b","people":null}]`), &l); err != nil || len(l) != 2 || l[1].ID != "b" {
		t.Errorf("%v %v", l, err)
	}
	if (immichAsset{ID: "a", OriginalFileName: strings.Repeat("x", 1<<20)}).sane() || !(immichAsset{ID: "a", OriginalFileName: "IMG_1.jpg"}).sane() {
		t.Error("sane")
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"pad":%q,"id":"u1"}`, strings.Repeat("x", 1<<20))
	}))
	defer big.Close()
	c := &immich{client: big.Client(), api: big.URL + "/api", key: "k"}
	if err := c.check(context.Background()); !errors.Is(err, ErrNotImmich) {
		t.Errorf("a megabyte of who I am: %v", err)
	}
}

// The password goes over https or not at all: neither a redirect nor a file's address takes it to http.
func TestThePasswordStaysOnHTTPS(t *testing.T) {
	m := &Manager{AllowLocal: true}
	h := http.NewServeMux()
	at := ""
	h.HandleFunc("/dav/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusMultiStatus)
		fmt.Fprintf(w, `<d:multistatus xmlns:d="DAV:"><d:response><d:href>http://%s/dav/a.txt</d:href><d:propstat>
			<d:status>HTTP/1.1 200 OK</d:status><d:prop><d:resourcetype/><d:getcontentlength>1</d:getcontentlength></d:prop></d:propstat></d:response></d:multistatus>`, at)
	})
	s := httptest.NewTLSServer(h)
	defer s.Close()
	at = strings.TrimPrefix(s.URL, "https://")
	base, _ := url.Parse(s.URL + "/dav/")
	c := &dav{client: m.client(at), user: "ada", password: "secret"}
	defer c.client.CloseIdleConnections()
	c.client.Transport.(*http.Transport).TLSClientConfig = s.Client().Transport.(*http.Transport).TLSClientConfig
	got, err := c.list(t.Context(), base)
	if err != nil || len(got) != 1 || got[0].at.Scheme != "https" {
		t.Errorf("listed %+v, %v", got, err)
	}
	to, _ := http.NewRequest("GET", "http://"+at+"/dav/", nil)
	from, _ := http.NewRequest("GET", s.URL+"/away/", nil)
	if err := c.client.CheckRedirect(to, []*http.Request{from}); !errors.Is(err, http.ErrUseLastResponse) {
		t.Errorf("a redirect from https to http: %v", err)
	}
	if err := c.client.CheckRedirect(from, []*http.Request{to}); err != nil {
		t.Errorf("a redirect from http to https: %v", err)
	}
}
