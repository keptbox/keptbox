# ADR 0034: Albums

Status: accepted · 2026-11-11 (K301). The server and its API; the web and the app follow.

## Context

People want to gather photos by event, not by folder ("Summer 2026"), and a family wants one album
everyone puts their photos in. Moving files into a folder is
not that: a photo can be in several albums, and its folder is its owner's business.

## Decision

- **An album holds references, never files** (migration 0025). Putting a photo in or taking it out,
  deleting the album: no file is moved, copied or deleted.
- **Only photos and videos, and only one's own.** A member of a shared folder cannot put its files
  into an album: an album must never become a way to pass on what someone else shared with you.
  The vault's files and folders never go in. What cannot go in is counted and left out, without
  saying why for each.
- **Sharing:** the owner shares an album with accounts, each either allowed to add their own photos
  (the default: the family album) or only to look. Taking away the right to add takes out what that
  person put in, and so does leaving or being removed: their photos are not shared any longer.
- **What a member reaches is exactly the album's items, through the album's own routes**
  (`/albums/{album}/items/{id}/content`, `/thumbnail`). Never as nodes: being in an album opens
  none of the `/nodes` routes. Each request checks again that the album exists, the asker is in it,
  its owner and the item's owner are enabled, and neither the item nor a folder above it is in the
  trash or the vault. Of someone else's items a member does not see the folder or the hash.
- **Who does what:** the owner renames, chooses the cover, shares, removes members and any item,
  deletes the album. A member with the right to add puts in and takes out their own. Anyone in it
  can leave. To anyone else, and to members while the owner is disabled, the album does not exist.
- Files keep counting towards their owner's quota.
- **The phone's albums chosen for backup become albums of the same name** (K1713, the app; a switch on
  the Backup page, on by default). A photo joins once it is on the server, found by its name in the
  folder it went to. Each is made once: one deleted on the server is not made again. The phone keeps
  which album is which per server and account, so another server is not told of albums it never had.
- **An album's photos, and those to choose from, show as Photos does** (K1713): by day, with the rail,
  chosen by a hold and a drag in the app and with Shift on the web.
- **A photo goes into an album from wherever it is shown** (K1714): Photos, My files, the viewer; never
  from a folder shared with you, as the server would refuse it anyway.

## Not yet

- Live updates for albums: a member sees new photos on the next load.
- Albums in WebDAV, search, and the type pages.
- Partner sharing (K302) is separate: a person's whole timeline, not chosen photos.

## Tested

API tests: members see and add their own; a viewer cannot add; a stranger gets 404 on every route;
being in an album opens no `/nodes` route and no file outside it; only the owner changes the album;
access ends when a member leaves, is removed or loses the right to add, when a photo or its folder
goes to the trash or into the vault, and when an account is disabled. 23 mutation checks, one per
guard. Two survive, both behind a second guard: the query's `owner_id = added_by` (an item is only
ever inserted by its owner, and owners do not change), and the drive's owner check in sharing (the
API checks ownership first).
