package desktop_test

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/desktop"
)

func TestRetryOneOfSixFailures(t *testing.T) {
	w := newWorld(t)
	c := clientFor(t, w)
	for i := range 6 {
		w.write(fmt.Sprint(i), "x")
	}
	if _, err := w.db.Exec("UPDATE users SET quota_bytes=0"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	st := c.Status()
	if st.State != desktop.Trouble || len(st.Failures) != 6 {
		t.Fatal(st)
	}
	for i, f := range st.Failures {
		if f.Path != fmt.Sprint(i) || !strings.Contains(f.Reason, "quota") || f.Pair.Local != w.local {
			t.Fatal(f)
		}
	}
	if _, err := w.db.Exec("UPDATE users SET quota_bytes=1"); err != nil {
		t.Fatal(err)
	}
	if err := c.Retry(w.ctx, st.Failures[4]); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if st := c.Status(); st.State != desktop.Trouble || len(st.Failures) != 5 || w.there()["4"] != "x" {
		t.Fatal(st)
	}
	if _, err := w.db.Exec("UPDATE users SET quota_bytes=NULL"); err != nil {
		t.Fatal(err)
	}
	c.Pass(w.ctx)
	if st := c.Status(); st.State != desktop.Idle || len(st.Failures) != 0 {
		t.Fatal(st)
	}
	w.same()
}

func TestRetryFailedDemandFilesAfterSuccessfulListing(t *testing.T) {
	w := newWorld(t)
	w.upload(w.synced, "a", "a")
	w.upload(w.synced, "b", "b")
	c := demandClient(t, w)
	c.WithoutMount(nil)
	offline := false
	c.UseHTTP(&http.Client{Transport: intercept(func(r *http.Request) (*http.Response, error) {
		if offline {
			return nil, errors.New("offline")
		}
		return http.DefaultTransport.RoundTrip(r)
	})})
	c.Pass(w.ctx)
	offline = true
	if err := c.SetKept(w.ctx, w.local, true); err == nil {
		t.Fatal("no error")
	}
	c.Pass(w.ctx)
	if len(c.Status().Failures) != 2 {
		t.Fatal(c.Status())
	}
	offline = false
	for _, f := range c.Status().Failures {
		if err := c.Retry(w.ctx, f); err != nil {
			t.Fatal(err)
		}
	}
	c.Pass(w.ctx)
	if st := c.Status(); st.State != desktop.Idle || len(st.Failures) != 0 {
		t.Fatal(st)
	}
	w.same()
}
