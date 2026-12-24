# ADR 0036: Bringing files in from other services

Status: accepted · 2026-11-16.

## Context

People should be able to move in from other systems, from Settings and right after setup, through ways
that do not keep breaking. Most self-hosted clouds and NAS boxes speak WebDAV; Google's own way out is
Takeout, a set of zips; Dropbox has a stable API but needs an app key registered with Dropbox.

## Decision

- **WebDAV** (Nextcloud, ownCloud, Synology, QNAP, pCloud and others): the server walks the folder with
  PROPFIND and fetches each file into a new folder "From host" at the top of My files, with its date.
  The address and password are asked at the start and checked at once, used for that run only, never
  kept. Only what lies below the given folder, on its host, is taken; redirects to another host are not
  followed, so the password goes nowhere else.
- **The server is not a way into itself.** Connections to loopback, link-local (169.254/16, where cloud
  metadata lives), unspecified and multicast addresses are refused when dialled, after name resolution,
  so a name that later points there is refused too. *2026-12-19:* the server's own listen address on
  local interfaces is refused as well, while other services on other ports of the same machine (such as
  Immich) stay allowed. The home network stays allowed: a Nextcloud or a NAS at home is the main case.
  Total metadata kept across pages, albums, WebDAV listings and pending folders is bounded too (Immich
  search pages and albums are streamed under the budget with people capped per asset; WebDAV PROPFIND
  XML is parsed token by token with tag, depth, attribute and propstat caps).
- **Google Takeout**: the zips are uploaded like any file, then unpacked as a Takeout: the top "Takeout"
  folder left out, Google Photos' sidecar .json read for when each photo was taken (checked for overflow
  and believable dates like other file dates), which its file then
  keeps, and the sidecars themselves left out. Everything the zip rules of extract.go hold (no paths out,
  no links, no zip bombs, limits) still holds.
- One import per person at a time, in the background, with files, bytes and what was left out shown; a
  Stop that keeps what came.
- **Dropbox waits** for an app key registered for KeptBox with Dropbox. (Done since: ADR 0037.)

## Consequences

- A running import is lost if the server restarts; what came stays, and it can be started again (names
  that exist are numbered, nothing is overwritten).
- Mega and iCloud have no stable API to use; iCloud's export zips can be uploaded as files.
- Immich came as a fourth source in ADR 0055: an address and an API key, photos by year, albums and hearts, and run again it
  brings only what is new.
