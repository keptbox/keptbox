# ADR 0107: Where the phone's photos lie, and putting them in order later

Status: accepted · 2026-12-25. Goes on from the folders by date of ADR 0105, and does what that one left undone.

## Context

Each album of the phone had a path of its own on the server. A new one went into My files under its name, so that My files filled up with the phone's albums, and whoever wanted
them all in one folder had to say so for each album. The folders by date were always inside the album's. And whoever changed any of this had the old photos in one place and
the new ones in another, with no way to bring them together but by hand.

## Decision

**One place for all, said once.** The phone's photos go into one main folder. In it there are folders for the albums, or not; folders by date, or not (by year, month or day, also as Immich names
them); and one of the two comes first. An album can still have a folder of its own instead; the folders by date are then in that one. The page shows the folders as they will be, with the phone's own albums, while one chooses.

**What is there already can follow.** When the layout is changed the server says how many photos would go, with an example, and the person chooses: all of them, or only new ones from now on.
Nothing is moved without that answer.

**The server does it** (`POST /photos/arrange`), as a work in the background (ADR 0104): it knows when a photo was taken from the photo itself, needs no phone that is awake, and moves within one disk without copying.

- Photos and videos go, out of the folders named and out of those by date below them. A folder somebody made by hand in there stays as it is, and so does any other file.
- What belongs together stays together: the film of a moving photo, a camera's raw file beside its JPEG, and what another program wrote beside a photo (`.xmp`, `.aae`, `.json`). They have one name, so they get the same number
  when it is taken, and no two photos come to share a name with only another ending: the film would seem to be of either.
- Nothing is written over and nothing is deleted. A folder with nothing left in it goes to the trash, unless it is shared, has a link, or is where things go.
- Hearts, albums, shares and links stay with a photo. On another disk it is a new file (ADR 0044): there the hearts and the albums have the new one.
- Asked a second time, nothing moves. Stopped at any moment, each photo is where it was or where it goes, and asking again ends it.

**The album is written down.** When photos of all albums lie together by date, no folder says any more which album one is of. A phone says it with each upload, and the server writes it down when it takes a photo out of an album's folder. So the
way back to folders by album stays open. A photo of which nothing says it stays where it is, and that is counted.

**A move keeps the date.** Until now a new name or another folder gave a file the date of that moment. A photo from WhatsApp or a screenshot says nothing of itself: the date the phone sent along is all there is, and after a move it stood at
today on the Photos page, for good. Now nothing but new content changes a file's date, as on any disk.

## Not done

- Dates that earlier moves took are not brought back: the server has them nowhere else.
- Putting other people's folders in order, or folders by place or person.
