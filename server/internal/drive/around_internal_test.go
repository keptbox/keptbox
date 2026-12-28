package drive

import (
	"math/rand"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestAroundShowsWhereTheWordsAre(t *testing.T) {
	many := func(n int) string { return strings.TrimSpace(strings.Repeat("filler ", n)) }
	for _, c := range []struct{ name, text, typed, want string }{
		{"a short text is shown whole", "The quick brown fox", "brown", "The quick brown fox"},
		{"what stands around it stays as it is", " (The) quick,\n brown  fox! ", "brown", "The) quick,\n brown  fox"},
		{"in the middle", many(40) + " needle " + many(40), "needle", "…" + many(7) + " needle " + many(8) + "…"},
		{"at the beginning", "needle " + many(40), "needle", "needle " + many(15) + "…"},
		{"at the end", many(40) + " needle", "needle", "…" + many(7) + " needle"},
		{"where they are together, not where the first one is", "red " + many(40) + " red blue " + many(40), "red blue", "…" + many(7) + " red blue " + many(7) + "…"},
		{"in any order", "red " + many(40) + " red blue " + many(40), "blue red", "…" + many(7) + " red blue " + many(7) + "…"},
		{"too far from each other: the first one found", "red " + many(40) + " blue", "red blue", "red " + many(15) + "…"},
		{"the last word may be only begun", many(40) + " needlework " + many(40), "need", "…" + many(7) + " needlework " + many(8) + "…"},
		{"the others not", "needlework " + many(40) + " need case", "need case", "…" + many(7) + " need case"},
		{"the longer one is not the shorter", many(40) + " need", "needle", many(16) + "…"},
		{"without marks and in any case", many(40) + " ÇİÇEKÇİSİ " + many(40), "cicekcisi", "…" + many(7) + " ÇİÇEKÇİSİ " + many(8) + "…"},
		{"marks written by themselves", many(40) + " cafe\u0301s " + many(40), "CAFÉS", "…" + many(7) + " cafe\u0301s " + many(8) + "…"},
		{"a date is one word", "12 28 " + many(40) + " 2026-12-28 " + many(40), "2026-12-28", "…" + many(6) + " 2026-12-28 " + many(7) + "…"},
		{"a word that begins anew", many(40) + " a.a.b " + many(40), "a.b", "…" + many(6) + " a.a.b " + many(7) + "…"},
		{"nothing to search for", many(40), `"-`, many(16) + "…"},
		{"not in it", many(40), "needle", many(16) + "…"},
		{"no text", "", "needle", ""},
		{"no words in the text", "-- !", "needle", ""},
	} {
		if got := around(c.text, strings.Fields(c.typed)); got != c.want {
			t.Errorf("%s: %q in %.60q…:\n got %q\nwant %q", c.name, c.typed, c.text, got, c.want)
		}
	}
}

// One word may be a megabyte: data, or a language that writes without gaps. Not all of it goes to the browser, fifty times over.
func TestAroundIsShort(t *testing.T) {
	for name, text := range map[string]string{
		"data":            strings.Repeat("QUJD", 250_000),
		"without gaps":    strings.Repeat("請求書", 100_000),
		"a word in it":    strings.Repeat("請求書", 300) + " needle " + strings.Repeat("請求書", 300),
		"only signs":      "needle" + strings.Repeat("-", 100_000) + "needle",
		"marks on marks":  "a" + strings.Repeat("\u0301", 100_000),
		"broken letters":  strings.Repeat("\xff\xfe", 100_000) + "needle",
		"needle and data": "needle " + strings.Repeat("QUJD", 250_000),
	} {
		for _, typed := range []string{"needle", "請", "q", "a"} {
			got := around(text, []string{typed})
			if n := utf8.RuneCountInString(got); n > 250 {
				t.Errorf("%s, %q: %d letters", name, typed, n)
			}
			if strings.Contains(name, "needle") || name == "a word in it" {
				if typed == "needle" && !strings.Contains(got, "needle") {
					t.Errorf("%s: %.80q… without the word", name, got)
				}
			}
		}
	}
}

// The piece holds as many of the words as any place of sixteen words does: compared with looking at each place.
func TestAroundFindsTheBestPlace(t *testing.T) {
	seed := time.Now().UnixNano()
	r := rand.New(rand.NewSource(seed))
	letters := []string{"a", "b", "c", "d", "Ab", "ba", "x", "y", "z", "x", "y", "z"}
	pick := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = letters[r.Intn(len(letters))]
		}
		return out
	}
	holds := func(piece, words []string) (n int) {
		for w, word := range words {
			for _, x := range piece {
				if x = strings.ToLower(x); x == strings.ToLower(word) || w == len(words)-1 && strings.HasPrefix(x, strings.ToLower(word)) {
					n++
					break
				}
			}
		}
		return n
	}
	for range 20_000 {
		text, words := pick(r.Intn(60)), pick(1+r.Intn(5))
		best := 0
		for i := range text {
			best = max(best, holds(text[i:min(len(text), i+pieceWords)], words))
		}
		piece := strings.Fields(strings.Trim(around(strings.Join(text, " "), words), "…"))
		if got := holds(piece, words); got != best || len(piece) > pieceWords || len(text) >= pieceWords && len(piece) < pieceWords/2 {
			t.Fatalf("seed %d: %q in %q: %q holds %d of %d, in %d words", seed, words, text, piece, got, best, len(piece))
		}
	}
}

func FuzzAround(f *testing.F) {
	f.Add("The quick brown fox", "brown fo")
	f.Add("İstanbul çiçekçisi ﬁn e\u0301", "cicek-ci")
	f.Add("\xff\xfe a", "\xff")
	f.Fuzz(func(t *testing.T, text, typed string) {
		words := strings.Fields(typed)
		got := around(text, words)
		if utf8.RuneCountInString(got) > pieceLetters+2 {
			t.Fatalf("%d letters", utf8.RuneCountInString(got))
		}
		if !strings.Contains(text, strings.TrimSuffix(strings.TrimPrefix(got, "…"), "…")) && !strings.Contains(text, strings.Trim(got, "…")) {
			t.Fatalf("%q is not in the text", got)
		}
	})
}
