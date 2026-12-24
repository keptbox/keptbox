# ADR 0055: Bringing photos in from Immich

Status: accepted · 2026-12-09. A fourth source for ADR 0036, beside WebDAV, Takeout and Dropbox (ADR 0037).

## Context

People who move to KeptBox often have their photos in Immich, which keeps them in
its own folders by upload date and in its database. Copying its upload folder loses the albums, the hearts and which of a live
photo's two files is the photo. Immich has a documented REST API, and every account can make API keys.

## Decision

- **An address and an API key**, as WebDAV takes an address and a password: `POST /me/import` with `kind: immich`, `url`,
  `api_key`. The key is checked at once (`GET /api/users/me`), so a wrong one is said before anything starts; it is used for that
  run and kept nowhere, in neither the database nor the log. The address may end in `/api`, or be a page of Immich's (`…/photos`):
  the API is looked for there, then at the top of the host.
- **Reached as every import is**: through the guarded client, never this server's loopback or link-local addresses, and redirects
  only to the same host, so the key does not go elsewhere. Immich on the same machine is reached at its network address.
- **What comes**: the timeline and the archive (two searches, the same asset counted once); not the trashed and not the locked
  folder. A live photo's moving clip comes together with its photo into the same year folder, so both files are kept side by side
  as KeptBox keeps live photos (changed 2026-12-19; earlier runs left the moving clip out). Files go into *From Immich* at the top
  of My files, a folder for each year in which they were taken on the clock where they were (`localDateTime`), each dated by
  `fileCreatedAt`.
- **Albums and hearts**: each Immich album with something in it becomes an album of the same name, or is added to one of mine of
  that name made by an earlier run; a favorite gets a heart.
- **Once only**: run again, it uses the same *From Immich* and does not bring what is in its year folder already with the same
  name and the size Immich gives. A stopped or failed import goes on where it was, and a later one brings only what is new. Those
  are counted apart (`had`), not as brought or left out.
- **Paging that works from Immich 1.1xx to 4.0**: `POST /api/search/metadata` asked by page number with `size` 1000, following
  `nextPage`, or `nextCursor` where newer servers give it. A page that does not move on is taken as the end, never a loop.
  Album members come from the same search with `albumIds`, which every version still takes; `GET /albums/{id}` no longer lists them.

## Consequences

- Tested against a fake Immich written to its API (two kinds of paging, a live photo, a trashed and a locked one, a name that
  climbs, an album with a trashed photo, a redirect to another host); not yet against a real Immich.
- Faces, descriptions, tags, places and stacks stay in Immich. The photos' own EXIF carries the places, and KeptBox finds faces itself.
- A photo of the same name and size in the same year folder, put there by hand, is taken for the one from Immich.
- The app has no import screen; Immich, as the other sources, is brought in from the web.

**Later (ADR 0057):** the people named in Immich now come along, by name, to the faces KeptBox finds.

**Later (ADR 0058):** four originals at a time, the bytes counted as they come, and the second of a name in a year found again.

**Later (2026-12-09, plan 70):** the form asks what comes besides the photos: the albums (ticked), and, only where faces are off on the server, the names of the people (ticked; they wait for faces). Where faces are on, the names come without asking: they cost nothing then. The API takes `no_albums` and `no_people`; both come unless said. Immich's locked folder stays out: Immich shows it only to a session unlocked with a PIN, not to an API key.
