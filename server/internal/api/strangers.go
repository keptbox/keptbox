package api

import (
	"context"
	"io"
	"net/http"
	"time"
)

// Whoever is not known yet has only so long to say what they want, and to take the answer. Without that a connection on which half a sign-in was
// said, or whose answer nobody takes, stayed for good: thousands of them cost nothing to whoever opens them, and the server its memory. People who
// are signed in, and who hold a link, send and fetch for as long as it takes: a film stays paused overnight.
var ( // variables for tests
	strangerSays  = 30 * time.Second
	strangerTakes = 5 * time.Minute // a page over the slowest mobile network
)

type strangerKey struct{}

// strangerBody is what a stranger says. Once all is said, the time for it no longer counts: it would end the answer.
type strangerBody struct {
	io.ReadCloser
	rc *http.ResponseController
}

func (b strangerBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if err == io.EOF {
		b.rc.SetReadDeadline(time.Time{})
	}
	return n, err
}

// strangers takes everybody for one, until known is called.
func strangers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rc := http.NewResponseController(w)
		rc.SetWriteDeadline(time.Now().Add(strangerTakes)) // for each request anew: the one before on this connection had its own
		r = r.WithContext(context.WithValue(r.Context(), strangerKey{}, rc))
		if r.Body != nil && r.Body != http.NoBody {
			rc.SetReadDeadline(time.Now().Add(strangerSays))
			r.Body = strangerBody{r.Body, rc}
		}
		next.ServeHTTP(w, r)
	})
}

// known is called by each way in (authed, publicWith, WebDAV) once it knows who asks: nothing is cut off for its time from then on.
func known(r *http.Request) {
	if rc, ok := r.Context().Value(strangerKey{}).(*http.ResponseController); ok {
		rc.SetReadDeadline(time.Time{})
		rc.SetWriteDeadline(time.Time{})
	}
}
