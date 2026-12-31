package preview

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The pictures come after the database, while the server runs (ADR 0139).

func picture(t *testing.T, side int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, side, side)), nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// before is a service whose pictures still are in another folder.
func before(t *testing.T, names ...string) (*Service, string) {
	t.Helper()
	s, old := service(t), filepath.Join(t.TempDir(), "thumbs")
	if err := os.Mkdir(old, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(old, n), picture(t, 300), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	return s, old
}

func onTwoDisks(t *testing.T) {
	rename = func(string, string) error { return errors.New("invalid cross-device link") }
	t.Cleanup(func() { rename = os.Rename })
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	in, _ := os.ReadDir(dir)
	out := []string{}
	for _, e := range in {
		out = append(out, e.Name())
	}
	return out
}

func TestAPictureIsShownFromWhereItWasBefore(t *testing.T) {
	s, old := before(t, "a-1-256.jpg", "film-1-2048.jpg", "film-1-512.jpg")
	s.From([]string{filepath.Join(t.TempDir(), "gone"), old})
	if p, ok := s.Cached("a-1", 256); !ok || p != filepath.Join(s.dir, "a-1-256.jpg") {
		t.Fatalf("%s %v", p, ok)
	}
	if _, ok := s.Cached("b-1", 256); ok {
		t.Fatal("one there never was")
	}
	// A size there never was is made from the largest there is, also when only that one is left of a film.
	if _, err := s.Thumbnail(context.Background(), "film-1", 1024, bytes.NewReader([]byte("a film"))); err != nil {
		t.Fatal(err)
	}
	if got := names(t, old); !slices.Equal(got, []string{"film-1-512.jpg"}) {
		t.Fatalf("still there: %q", got)
	}
}

func TestAllPicturesComeAndTheFolderGoes(t *testing.T) { allCome(t) }

func TestAllPicturesComeFromAnotherDisk(t *testing.T) {
	onTwoDisks(t)
	allCome(t)
}

func allCome(t *testing.T) {
	s, old := before(t, "a-1-256.jpg", "b-2-256.jpg", ".tmp-1")
	fresh := picture(t, 100)
	if err := os.WriteFile(filepath.Join(s.dir, "b-2-256.jpg"), fresh, 0o640); err != nil { // made anew meanwhile
		t.Fatal(err)
	}
	away := filepath.Join(t.TempDir(), "disk", "thumbs")
	was, _ := os.ReadFile(filepath.Join(old, "a-1-256.jpg"))
	n, left := s.Fetch(context.Background(), []string{old, away})
	if n != 2 || !slices.Equal(left, []string{away}) {
		t.Fatalf("%d came, left %q", n, left)
	}
	if got := names(t, s.dir); !slices.Equal(got, []string{"a-1-256.jpg", "b-2-256.jpg"}) || isDir(old) {
		t.Fatalf("%q", got)
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "b-2-256.jpg")); !bytes.Equal(b, fresh) {
		t.Fatal("an older picture took the place of a newer one")
	}
	if b, _ := os.ReadFile(filepath.Join(s.dir, "a-1-256.jpg")); !bytes.Equal(b, was) {
		t.Fatal("not the same picture")
	}
	if n, left := s.Fetch(context.Background(), []string{old}); n != 0 || len(left) != 0 {
		t.Fatalf("a second time: %d %q", n, left)
	}
}

func TestNoPictureIsLostOnAFullDisk(t *testing.T) {
	s, old := before(t, "a-1-256.jpg")
	s.Full = func() error { return errors.New("full") }
	if n, left := s.Fetch(context.Background(), []string{old}); n != 0 || !slices.Equal(left, []string{old}) {
		t.Fatalf("%d came, left %q", n, left)
	}
	if got := names(t, old); len(got) != 1 {
		t.Fatalf("%q", got)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s.Full = nil
	if n, left := s.Fetch(ctx, []string{old}); n != 0 || len(left) != 1 || len(names(t, old)) != 1 {
		t.Fatalf("a server that stops: %d came, left %q", n, left)
	}
}

// One that cannot be read now is asked for again at the next start; the others come.
func TestAPictureThatCannotBeReadIsNotGivenUp(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	s, old := before(t, "a-1-256.jpg", "b-1-256.jpg", "c-1-256.jpg")
	onTwoDisks(t)
	os.Chmod(filepath.Join(old, "b-1-256.jpg"), 0)
	if n, left := s.Fetch(context.Background(), []string{old}); n != 2 || !slices.Equal(left, []string{old}) || !slices.Equal(names(t, old), []string{"b-1-256.jpg"}) {
		t.Fatalf("%d came, left %q with %q", n, left, names(t, old))
	}
}

// What is deleted for good is not there as a picture either, wherever that still is.
func TestADeletedFilesPictureGoesFromBothFolders(t *testing.T) {
	s, old := before(t, "a-1-256.jpg", "b-1-256.jpg")
	s.From([]string{old})
	s.Forget("a")
	if _, ok := s.Cached("a-1", 256); ok || !slices.Equal(names(t, old), []string{"b-1-256.jpg"}) {
		t.Fatalf("still there: %q", names(t, old))
	}
}

// Nothing but pictures is taken: no link that leads elsewhere.
func TestALinkAmongThePicturesIsNotFollowed(t *testing.T) {
	s, old := before(t)
	secret := filepath.Join(t.TempDir(), "secret")
	os.WriteFile(secret, picture(t, 10), 0o600)
	if err := os.Symlink(secret, filepath.Join(old, "a-1-256.jpg")); err != nil {
		t.Skip(err)
	}
	s.From([]string{old})
	if _, ok := s.Cached("a-1", 256); ok {
		t.Fatal("followed")
	}
	if _, left := s.Fetch(context.Background(), []string{old}); len(left) != 0 || len(names(t, s.dir)) != 0 {
		t.Fatalf("%q %q", left, names(t, s.dir))
	}
}

// A size nobody asked for yet comes out of a larger one, without the file: the disk it lies on sleeps on.
func TestASmallerSizeNeedsNoFile(t *testing.T) {
	s, _ := before(t)
	ctx := t.Context()
	if err := s.save(s.cachePath("a-1", 512), picture(t, 512)); err != nil {
		t.Fatal(err)
	}
	p, ok := s.Ready(ctx, "a-1", 256)
	if !ok || !isFile(p) || p != s.cachePath("a-1", 256) {
		t.Fatalf("%s %v", p, ok)
	}
	if f, err := os.Open(p); err != nil {
		t.Fatal(err)
	} else if is, _, err := image.DecodeConfig(f); err != nil || is.Width != 256 {
		t.Fatalf("%+v %v", is, err)
	}
	for _, c := range []struct {
		key  string
		size int
	}{{"a-1", 1024}, {"b-1", 256}, {"../a", 256}, {"", 256}, {"a-1", 300}} { // larger than there is, none there, no name, no size
		if p, ok := s.Ready(ctx, c.key, c.size); ok {
			t.Errorf("%+v: %s", c, p)
		}
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	os.Remove(p)
	for range 20 { // whoever went away meanwhile takes no place with them
		s.Ready(gone, "a-1", 256)
	}
	if _, ok := s.Ready(ctx, "a-1", 256); !ok {
		t.Fatal("no place is left for the next one")
	}
}
