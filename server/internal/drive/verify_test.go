package drive_test

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"testing"

	"github.com/keptbox/keptbox/server/internal/drive"
)

func contentOf(s string) drive.Content {
	sum := sha256.Sum256([]byte(s))
	return drive.Content{SHA256: hex.EncodeToString(sum[:]), Size: int64(len(s))}
}

// What is recorded is not trusted: a phone deletes its own copy on this answer.
func TestHaveContentsReadsTheDisk(t *testing.T) {
	e := setup(t)
	e.write("photo.jpg", "the photo as it was")
	e.write("gone.jpg", "a photo that will go")
	e.write("other.jpg", "a photo that shrinks")
	e.write("twin-a.jpg", "same length, other A")
	e.write("twin-b.jpg", "same length, other B")
	e.scan()
	asks := func(contents ...string) []drive.Content {
		t.Helper()
		var wanted []drive.Content
		for _, c := range contents {
			wanted = append(wanted, contentOf(c))
		}
		found, err := e.d.HaveContents(e.ctx, e.user.ID, wanted, false)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}

	if got := asks("the photo as it was"); len(got) != 1 {
		t.Fatalf("a file that is there, whatever the database holds of it: %+v", got)
	}
	if got := asks("same length, other B"); len(got) != 1 || got[0].ID == "" {
		t.Fatalf("the one with the same length that really matches: %+v", got)
	}
	if n, ok := e.find("twin-b.jpg"); !ok || asks("same length, other B")[0].ID != n.ID {
		t.Fatal("it named the wrong one of two of the same length")
	}

	t.Run("changed on the disk, at the same length", func(t *testing.T) {
		e.write("photo.jpg", "the photo as it WAS")
		if got := asks("the photo as it was"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("gone from the disk", func(t *testing.T) {
		if err := os.Remove(e.disk("gone.jpg")); err != nil {
			t.Fatal(err)
		}
		if got := asks("a photo that will go"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
	t.Run("shorter on the disk than recorded", func(t *testing.T) {
		if err := os.Truncate(e.disk("other.jpg"), 5); err != nil {
			t.Fatal(err)
		}
		if got := asks("a photo that shrinks"); len(got) != 0 {
			t.Fatalf("%+v", got)
		}
	})
}
