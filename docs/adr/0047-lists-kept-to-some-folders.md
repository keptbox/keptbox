# ADR 0047: A kind's list can be kept to some folders, and that only ever narrows it

Status: accepted · 2026-12-05. Builds on K1704 (folders left out
of a kind's list) and ADR 0044 (disks).

## Context

Photos, the map, On this day, people and albums, and each kind's list (Documents, Audio and so on) show
everything of the person's, less the folders they leave out (`type_exclusions`). With a phone backup, a
WhatsApp folder and two disks, most folders are ones they do not want there, and leaving each out in turn
is the long way round: they know the few they want.

## Decision

**A second list per person and kind, the folders the list is kept to** (`type_inclusions`, migration 0038,
`/me/included/{category}`, `media` for the Photos page's one list as with exclusions). None: the whole tree,
as before. With any: only what is inside them, less what is left out inside them. Each folder is checked as
for exclusions: the person's own, or inside a folder or disk shared with them; not the vault; alive.

**It only ever narrows.** The trees the lists are read from still start at the person's own top folder and
at the folders shared with them, and walk with a flag, "inside a folder kept to"; what is not flagged is
dropped at the end. A folder kept to that is not on that walk (someone else's, or in a folder no longer
shared) adds nothing: keeping to a folder can never show more than the whole tree would. Albums and people
leave out the person's own photos outside the folders kept to, as they leave out those in folders left out
(K1726); someone else's photos in a shared album are theirs.

**Folders shared with one keep their own switch** ("Show in Photos", K1710): switched on, they are on
Photos whole, whichever way the person's own folders are chosen. They are not the person's tree to keep to,
and the switch is already the choice for them.

**The apps show two ways, not two lists**: "All, except these" and "Only these". Going back to all empties
the list on the server at once, so that what the screen says is what the server does; the folders come back
if "Only these" is chosen again before the screen closes. A folder's own "Show in Photos" switch follows
both lists: on, outside every folder kept to, adds it; off, one kept to is taken away, and left out instead
when it was the last one (an empty list would put every folder back) or when one above it is still kept to.

## Costs

The tree queries carry a flag and one more lookup per folder; the walk is as long as before, since it must
start where it did to stay narrowing. Two lists per kind to explain instead of one. A folder's switch needs
the folders above it when Photos is kept to some, one more request in that case.

## Suggestions (the same day)

The owner, once "Only these" was there: "the album backups should show; the other folders added to Files
sometimes hold pictures that are a program's". Finding those folders by hand is the work the choice was meant
to save, so the Photos page's list suggests them (`/me/included/media/suggested`).

**A camera's photos say when they were taken; a program's pictures do not.** The server already reads the
date in each photo, in it (EXIF) or in its name as phones and WhatsApp name them (`photo_facts`). A folder is
suggested when it and every folder below it is mostly dated: at least 60% of the photos and videos directly in
each, a folder with one or two counting as fine. The topmost such folder is suggested, not each below it, with
three or more in all; a folder with a program's pictures in it or below it is not, the folders beside it are.
The user's own tree only, less what is left out of Photos, never the vault; the fullest first, at most 12. Other
kinds get none: a document says nothing of who made it.

**The phone knows what it backs up.** The app lists the folders its camera backup sends to first, as "Backed up
from this phone", and the first time "Only these" is chosen Photos is kept to them at once: that is what the
choice means for most people. They can be taken away as any other.

**Not chosen: hiding small pictures by themselves.** The server does not keep pictures' sizes, and a size rule
would hide stickers and screenshots someone wants. The default stays "All, except these": changing it quietly
would make photos seem lost.
