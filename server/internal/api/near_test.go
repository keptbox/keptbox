package api

import (
	"net/http"
	"testing"
)

// What the connection itself says counts, without any proxy.
func TestAConnectionFromTheInternetIsFar(t *testing.T) {
	s := &server{}
	for from, far := range map[string]bool{"203.0.113.9:51000": true, "[2001:db8::7]:443": true, "192.168.1.4:51000": false, "[fe80::1%eth0]:9": false, "@": false} {
		if got := s.askedFromAfar(&http.Request{RemoteAddr: from, Header: http.Header{}}); got != far {
			t.Errorf("%s: far is %v", from, got)
		}
	}
}
