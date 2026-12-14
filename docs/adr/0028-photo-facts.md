# ADR 0028: What photos say about themselves

Status: accepted by the owner · 2026-11-07

## Context

"On this day" and a map belong to a photo library. A file's date cannot give them: for what a
phone uploads it is the day of the upload, and nothing stored the place.

## Decision

A background pass, beside the one for search, reads the EXIF of JPEGs into `photo_facts` (migration
0018): when it was taken, month and day, latitude, longitude. It keeps the revision it read, also when
the file held nothing, so a file is read once. The rows go with the file, and deleting for good
overwrites them like the rest (ADR 0017). The parser is our own, small, and only ever trusts what it
has bounds-checked, as anyone can upload anything.

EXIF names no time zone, so the camera's clock is taken as it stands, and the month and day are the
camera's. The client names today's date, as the server does not know what day it is where the person
is. Dates before 1900 or after 2199, a GPS of all zeros (a phone with no fix) and places off the map are
left out. Only JPEG for now: HEIC, PNG and video say nothing here.

**The map.** The tiles come from OpenStreetMap: there is no way to have a world map on a home server
without a big download. A tile request tells that service the person's address and which areas they
look at, which would be a surprise in a program whose point is keeping things at home. So nothing is
asked of it until the person chooses to, on each device, with those words on the screen; the choice
is remembered there. The page's CSP allows images from that one host. The list of places never leaves
the server except to the owner of the photos. Tiles are drawn by a few lines of our own, with no library.

## Not yet

A search for places by name, dates from HEIC and video, and the Photos timeline by the date taken.

## Later (2026-11-07): how long videos run, and a map that zooms smoothly

- The same background pass reads the movie header of MP4 and QuickTime files (`moov/mvhd`, found by
  skipping boxes by their sizes, so a header after gigabytes of media costs a few reads). Migration
  0019 adds `photo_facts.duration_ms`. Folder lists, `/files` and search add `duration_ms` to videos
  whose current revision was read. Other formats (MKV, WebM, AVI) have no duration yet.
- Lists show it on grid tiles, top right with the play mark; small row pictures get the mark only, in
  the middle. A tile too narrow for the time shows the mark alone.
- The map's zoom is a real number. Tiles come from the nearest whole level, drawn larger or smaller,
  over the level below, so no holes show while tiles load. Wheel, pinch and double tap zoom around the
  point under the pointer; buttons and tapping a group glide there.
- "On this day" can be put away: per browser on the web (view options of Photos), per phone in the app
  (Account, or the cross on Home).

## Later (2026-11-12): videos on this day, and stories to look closer

- "On this day" shows videos too, by the date they were made as the file says (in UTC, so one made
  near midnight may fall on the day beside). Until now their day was left out on purpose; migration
  0027 gives the videos already read their day. A video's story shows its poster and Play, which opens
  it in the viewer while the story waits.
- In a story two fingers look closer while they stay, and let go it is the whole picture again; that
  touch neither moves on nor closes. The date has a soft shadow and a faint dark at the very bottom,
  so it reads on a white photo too.
