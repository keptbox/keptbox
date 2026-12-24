package api_test

import (
	"net/http"
	"testing"
)

// What no text can hold (a zero byte, broken UTF-8) is a mistake of whoever asks, not a failure of the server.
func TestTextNoTextCanHoldIsRefused(t *testing.T) {
	c := newClient(t)
	c.setup()
	for _, path := range []string{
		"/api/v1/search?q=%00", "/api/v1/search?q=a%00b", "/api/v1/search?q=%ff", "/api/v1/files?sort=%00", "/api/v1/search?%00=a",
		"/api/v1/nodes/%00", "/api/v1/nodes/%ff",
	} {
		c.expect(c.do("GET", path, ""), http.StatusBadRequest)
	}
	c.expect(c.do("GET", "/api/v1/search?q=%C3%A7ay%20%F0%9F%98%80", ""), http.StatusOK)
}
