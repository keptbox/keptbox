package main

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"log/slog"
	"os"
	"syscall"
	"testing"
	"time"
)

func TestPreviewsMakeRoomForAnImport(t *testing.T) {
	for _, c := range []struct {
		small, importing bool
		want             time.Duration
	}{{false, false, 0}, {true, false, time.Second}, {false, true, 4 * time.Second}, {true, true, 4 * time.Second}} {
		if got := restAfter(time.Second, c.small, c.importing); got != c.want {
			t.Errorf("small %v, importing %v: rests %v, want %v", c.small, c.importing, got, c.want)
		}
	}
}

// Photos that come while the server may open no more files wait for their pictures. They were taken for done, and never had one, nor faces, nor text.
func TestAPhotoWaitsWhileTooMuchIsOpen(t *testing.T) {
	d, p, user := photosHere(t, 0)
	log := slog.New(slog.DiscardHandler)
	root, err := d.Root(t.Context(), user)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		var data bytes.Buffer
		if err := jpeg.Encode(&data, image.NewGray(image.Rect(0, 0, 40+i, 40)), nil); err != nil {
			t.Fatal(err)
		}
		if _, err := d.BringIn(t.Context(), user, root.ID, fmt.Sprintf("new%d.jpg", i), &data, int64(data.Len()), 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := d.IndexPhotos(t.Context()); err != nil {
		t.Fatal(err)
	}
	next, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	var was syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &was); err != nil {
		t.Fatal(err)
	}
	least := syscall.Rlimit{Cur: uint64(next.Fd()), Max: was.Max}
	next.Close()
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &least); err != nil {
		t.Fatal(err)
	}
	_, opens := os.Open(os.DevNull)
	made, err := prepareAll(t.Context(), log, d, p, false)
	if err := syscall.Setrlimit(syscall.RLIMIT_NOFILE, &was); err != nil {
		t.Fatal(err)
	}
	if opens == nil {
		t.Fatal("there still was a file to open")
	}
	if made != 0 {
		t.Fatalf("%d done, %v", made, err)
	}
	if made, err := prepareAll(t.Context(), log, d, p, false); made != 3 || err != nil {
		t.Fatalf("later: %d of 3, %v", made, err)
	}
}
