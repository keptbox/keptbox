# 0097: The first page of Music is each person's own

Date: 2026-12-24. Status: accepted.

## Context

The page had four quick tiles, a shelf of albums and one of what is played most, over all the songs. The owner wants the tiles
but not everyone wants the albums, and others want their artists first.

## Decision

- What stands over the songs is a list of parts, each on or off and in any order, as Home (K1744) and the boxes of Albums
  (ADR 0084) have it: the same page to arrange them, the same rows and the same way to read what was saved. The tiles are
  chosen and ordered too.
- The songs themselves always come last and cannot be turned off: a part after ten thousand of them would never be seen.
- It is kept on the phone, not on the server, as those two are.
- A part with nothing in it is left out. All of them are worked out from the list of songs that is there already, and only
  those that show.
- Albums and artists are a grid of any size or a list, with the same menu and the same pinch as My files.

## Consequences

A new part is one more line in `MusicLayout.defaultParts` and one more case in `SongShelves`. The web has none of this: its
Music page is another one.
