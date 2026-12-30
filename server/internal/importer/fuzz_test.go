package importer

import (
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"testing"
)

type answers string

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusMultiStatus, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(a))), Request: r}, nil
}

// Whatever the other server lists, nothing of it lies outside the folder that was asked for, on no other host, and under no name that is a way elsewhere.
func FuzzListing(f *testing.F) {
	one := func(href, more string) string {
		return `<d:multistatus xmlns:d="DAV:"><d:response><d:href>` + href + `</d:href><d:propstat><d:prop>` + more + `</d:prop><d:status>HTTP/1.1 200 OK</d:status></d:propstat></d:response></d:multistatus>`
	}
	for _, href := range []string{
		"/dav/a.txt", "/dav/a/", "a.txt", "../x", "/dav/../x", "/dav/%2e%2e/x", "/dav/%2e%2e", "/dav/..%2fx", "/dav/a%2fb", "//else/dav/x", "http://else/dav/x", "http://here@else/dav/x", "http://x:y@here/dav/x", "/dav/%00", "/dav/a%5cb",
		"/dav//x", "/dav/./x", "/davx", "?x", "#x", "/dav/x?y#z", "/dav/%", "file:///dav/x", "/dav/a:b", "/dav/%2F", "/dav/x/..", "/DAV/x", "/dav/x%3Fy", "http:x", "/dav/ x", "//here/dav/x", "///dav/x",
	} {
		f.Add(one(href, "<d:resourcetype><d:collection/></d:resourcetype>"))
		f.Add(one(href, "<d:getcontentlength>-1</d:getcontentlength><d:getlastmodified>Mon, 02 Jan 2006 15:04:05 GMT</d:getlastmodified>"))
	}
	f.Fuzz(func(t *testing.T, body string) {
		at, _ := url.Parse("http://here/dav/")
		c := &dav{client: &http.Client{Transport: answers(body)}, user: "u", password: "p"}
		list, err := c.list(t.Context(), at)
		if err != nil {
			return
		}
		for _, e := range list {
			clean := path.Clean(e.at.Path)
			if e.at.Host != "here" || e.at.Scheme != "http" || !strings.HasPrefix(clean, "/dav/") || strings.Count(clean, "/") != 2 {
				t.Errorf("%s is asked for", e.at)
			}
			if e.name == "" || e.name == "." || e.name == ".." || strings.Contains(e.name, "/") {
				t.Errorf("a name %q", e.name)
			}
			if u := e.at.User; u != nil {
				t.Errorf("signs in as %v", u)
			}
			if slices.Contains(strings.Split(e.at.Path, "/"), "..") {
				t.Errorf("a way up: %s", e.at)
			}
		}
	})
}
