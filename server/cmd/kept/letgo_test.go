package main

import (
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"
)

// A paused film holds its connection. A server that was to start again took that for a failure, and ended.
func TestARestartDoesNotWaitForAPausedFilm(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	playing, over := make(chan struct{}), make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(over)
		io.WriteString(w, "a film")
		w.(http.Flusher).Flush()
		close(playing)
		<-r.Context().Done() // paused
	})}
	go srv.Serve(l)
	res, err := http.Get("http://" + l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	<-playing
	start := time.Now()
	letGo(srv, 200*time.Millisecond, slog.New(slog.DiscardHandler))
	if took := time.Since(start); took < 200*time.Millisecond || took > 5*time.Second {
		t.Fatalf("it was given %v", took)
	}
	select {
	case <-over:
	case <-time.After(5 * time.Second):
		t.Fatal("the film still holds the server")
	}
}
