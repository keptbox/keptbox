package drive

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The piece of a file's text shown for a hit: so many words, and never more letters (a language without gaps, or data, is one long word).
const pieceWords, pieceLetters = 16, 240

// mostParts is how many runs of letters of one word are looked at: "2026-12-28" has three.
const mostParts = 64

// plainLetter is r as the index reads it: small, without its marks (ç is c, İ is i; ı stays ı). A mark by itself is 0.
func plainLetter(r rune) rune {
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}
	if r < rune(len(plainLatin)) {
		return plainLatin[r]
	}
	return plainOther(r)
}

// plainLatin is plainOther for the letters most texts with marks are written in: a megabyte of them is looked through for one search.
var plainLatin = func() (t [0x250]rune) {
	for r := range t {
		t[r] = plainOther(rune(r))
	}
	return t
}()

func plainOther(r rune) rune {
	if unicode.Is(unicode.Mn, r) {
		return 0
	}
	if in := norm.NFD.PropertiesString(string(r)).Decomposition(); len(in) > 0 {
		first, n := utf8.DecodeRune(in)
		if strings.IndexFunc(string(in[n:]), func(x rune) bool { return !unicode.Is(unicode.Mn, x) }) < 0 {
			r = first
		}
	}
	switch r = unicode.ToLower(r); r {
	case 'ς':
		return 'σ'
	case 'ſ':
		return 's'
	}
	return r
}

// inWord says whether r belongs to a word, as SQLite's index has it: letters, digits and the marks on them.
func inWord(r rune) bool {
	if r < utf8.RuneSelf {
		return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
	}
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.IsMark(r) || unicode.Is(unicode.Co, r)
}

// nextWord is where the next word of s begins and ends, from byte at on; ok is false when there is none.
func nextWord(s string, at int) (from, to int, ok bool) {
	for at < len(s) {
		r, n := utf8.DecodeRuneInString(s[at:])
		if inWord(r) {
			break
		}
		at += n
	}
	from = at
	for at < len(s) {
		r, n := utf8.DecodeRuneInString(s[at:])
		if !inWord(r) {
			break
		}
		at += n
	}
	return from, at, at > from
}

// is says whether word is want, or begins with it.
func is(word string, want []rune, begins bool) bool {
	i := 0
	for _, r := range word {
		if r = plainLetter(r); r == 0 {
			continue
		}
		if i == len(want) {
			return begins
		}
		if r != want[i] {
			return false
		}
		i++
	}
	return i == len(want)
}

// around is the piece of text to show for a search: where most of its words stand close together, the first such place. It goes through the
// text once. SQLite's own way to that place compares each spot with every other: half a minute for one letter typed, with one long text.
func around(text string, words []string) string {
	type part struct {
		word, at int // which word of the search, and which of its parts
		want     []rune
		begins   bool // the last one: results follow the typing
	}
	parts := map[rune][]part{} // by their first letter
	long := make([]int, len(words))
	found := 0 // words with a letter in them
	for w, word := range words {
		var all [][]rune
		for at := 0; len(all) < mostParts; {
			from, to, ok := nextWord(word, at)
			if !ok {
				break
			}
			at = to
			var want []rune
			for _, r := range word[from:to] {
				if r = plainLetter(r); r != 0 {
					want = append(want, r)
				}
			}
			if len(want) > 0 {
				all = append(all, want)
			}
		}
		if long[w] = len(all); long[w] > 0 {
			found++
		}
		for i, want := range all {
			parts[want[0]] = append(parts[want[0]], part{w, i, want, w == len(words)-1 && i == len(all)-1})
		}
	}

	var (
		state  = make([]uint64, len(words)) // bit i: what was read last is this word up to its part i
		next   = make([]uint64, len(words))
		seen   = make([]int, len(words)) // where each was met last: the number of the word it began with
		starts [2 * pieceWords]int       // where the words read last begin
		best   int                       // how many of the search's words are in the piece
		first  int                       // the number of the piece's first word
		from   int                       // the piece, and the first of the search's words in it
		to     int
		hit    int
	)
	for w := range seen {
		seen[w] = -pieceWords
	}
	for n, at := 0, 0; best < found || n < first+pieceWords; n++ {
		a, b, ok := nextWord(text, at)
		if !ok {
			break
		}
		at, starts[n%len(starts)] = b, a
		if n == 0 {
			from, hit = a, a
		}
		if n < first+pieceWords {
			to = b
		}
		if best == found {
			continue // only to the end of the piece
		}
		letter, _ := utf8.DecodeRuneInString(text[a:b])
		clear(next)
		whole := false
		for _, p := range parts[plainLetter(letter)] {
			if is(text[a:b], p.want, p.begins) {
				next[p.word] |= (state[p.word]<<1 | 1) & (1 << p.at)
				if next[p.word]&(1<<(long[p.word]-1)) != 0 {
					seen[p.word], whole = n-long[p.word]+1, true
				}
			}
		}
		state, next = next, state
		if !whole {
			continue
		}
		near, begin := 0, n
		for _, at := range seen {
			if n-at < pieceWords {
				near++
				begin = min(begin, at)
			}
		}
		if near > best {
			best = near
			first = max(0, begin-(pieceWords-(n-begin+1))/2)
			from, to, hit = starts[first%len(starts)], b, starts[begin%len(starts)]
		}
	}
	return cut(text, from, to, hit, first > 0)
}

// cut is text from one byte to another, or, when that is too many letters, what is around hit. It says with … that there is more.
func cut(text string, from, to, hit int, before bool) string {
	if utf8.RuneCountInString(text[from:to]) > pieceLetters {
		start := hit
		for i := 0; i < pieceLetters/4 && start > from; i++ {
			_, n := utf8.DecodeLastRuneInString(text[from:start])
			start -= n
		}
		end := start
		for i := 0; i < pieceLetters && end < to; i++ {
			_, n := utf8.DecodeRuneInString(text[end:to])
			end += n
		}
		from, to, before = start, end, before || start > from
	}
	piece := text[from:to]
	if before {
		piece = "…" + piece
	}
	if _, _, more := nextWord(text, to); more {
		piece += "…"
	}
	return piece
}
