# ADR 0077: Music by what the files say

2026-12-23

## Context

Music was a list of files. A collection is looked for by album and artist, and most music files name both inside
themselves, often with a cover.

## Decision

The server reads the tags of music files in the background, as it reads the dates of photos: ID3 (1, 2.2 to 2.4), FLAC,
Ogg and Opus comments, and MP4. The parser is our own, in `internal/tags`: it reads what the pages show and no more,
with a bound on every length a file claims, and it is fuzzed. What it finds is kept in `songs`, one row a file, for the
revision it was read from. A changed file is read again.

`GET /files?type=audio` says it as `song`, and so do folder lists, favorites and search. The thumbnail of a music file is
the picture inside it. The name of the folder a song lies in is only in the list of all one's own files: someone a single
file is shared with is not told it.

Albums, artists and folders are not kept anywhere. The app and the web make them out of the list of songs, by the same
rules, which their tests hold side by side:

- An album is what is called the same by the same album artist. Without one, what is called the same in one folder or by
  one artist: two records of the same name stay two.
- A file that names no album goes by its folder.

**How long a song plays** (2026-12-25) is read with the tags, out of the few bytes that say it: the header of FLAC, MP4 and WAV, the last page of Ogg, the
table at the beginning of an MP3, or its size when all of it has one rate. Where nothing says it, the list shows none: AAC on its own, WMA, and an MP3 whose rate
changes without a table. Songs read before are read once more after the update.

Songs in the vault are never read, and those in the locked folder are named nowhere, the phone's notification included.

## What this costs

The whole list of songs is loaded to group it, in parts, and the app keeps the last one to show at once. For ten
thousand songs that is a few megabytes. Tags cannot be edited here.

The sleep timer runs in the app or the browser tab that plays. A tab the browser put to sleep may stop late.
