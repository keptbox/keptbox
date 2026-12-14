package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/keptbox/keptbox/server/internal/config"
)

func TestClientIPBehindAProxyCannotBeSpoofed(t *testing.T) {
	s := &server{Deps: Deps{Config: config.Config{TrustProxy: true}}}
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "127.0.0.1:5555"
	// The client sends a made-up address; the proxy appends the real one.
	r.Header.Add("X-Forwarded-For", "6.6.6.6, 203.0.113.9")
	if got := s.clientIP(r); got != "203.0.113.9" {
		t.Fatalf("got %q, want the address the proxy added", got)
	}
	r.Header.Add("X-Forwarded-For", "198.51.100.7") // a second header line
	if got := s.clientIP(r); got != "198.51.100.7" {
		t.Fatalf("got %q", got)
	}
	// What is not an address is not believed: a client would get a name of its own choosing, of any length.
	for sent, want := range map[string]string{strings.Repeat("a", 5000): "127.0.0.1", "unknown": "127.0.0.1", "203.0.113.9:4711": "203.0.113.9", "[2001:db8::1]:4711": "2001:db8::1"} {
		r.Header.Set("X-Forwarded-For", sent)
		if got := s.clientIP(r); got != want {
			t.Errorf("%.20q: got %.40q, want %q", sent, got, want)
		}
	}
	// Without a trusted proxy the header is ignored entirely.
	s.Config.TrustProxy = false
	if got := s.clientIP(r); got != "127.0.0.1" {
		t.Fatalf("got %q", got)
	}
}

func TestPublicURLMakesThatHostHTTPS(t *testing.T) {
	s := &server{Deps: Deps{Config: config.Config{PublicURL: "https://kept.example.com"}}}
	pub := httptest.NewRequest("GET", "http://kept.example.com/", nil) // a proxy that sends no X-Forwarded-Proto
	if !s.isHTTPS(pub) {
		t.Fatal("the public host should count as HTTPS")
	}
	if _, err := s.webAuthnFor(pub); err != nil {
		t.Fatalf("passkeys on the public host: %v", err)
	}
	lan := httptest.NewRequest("GET", "http://192.168.1.20:8080/", nil)
	if s.isHTTPS(lan) {
		t.Fatal("a LAN address must stay plain HTTP, or its cookies would be dropped")
	}
	// Without trust-proxy, a client cannot claim HTTPS through the header.
	fake := httptest.NewRequest("GET", "http://other.example.com/", nil)
	fake.Header.Set("X-Forwarded-Proto", "https")
	if s.isHTTPS(fake) {
		t.Fatal("X-Forwarded-Proto trusted without trust-proxy")
	}
}
