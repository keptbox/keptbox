# ADR 0007: Share links

Status: accepted · 2026-11-05

## Context

Share links hand files to people without an account. A mistake here exposes someone's
files to the internet, so the design favours few, simple, testable rules.

## Decision

- **Token:** 256 random bits (base64url, 43 characters) in the URL `/s/<token>`. Lookups
  go through its SHA-256 hash. The token itself is also stored, so owners can copy a link
  again later, as in other drives: whoever can read the database can, on a self-hosted
  server, normally read the files too, and database backups are encrypted (ADR 0005).
- **Scope:** a link reaches the shared node and what is inside it, nothing else. Every
  request walks the node's ancestors: it must reach the shared node, everything on the
  way must be live (not in the trash), and the owner must match. Moving the shared folder
  keeps the link working; trashing it stops the link; restoring it brings it back.
- **Separate API:** `/api/v1/public/<token>/...` never uses a session, and the owner's API
  never accepts a link token. Public responses contain only what the link shows: names,
  sizes, types, dates, the owner's display name. They never contain account IDs, emails,
  parent IDs outside the share or content hashes. `Referrer-Policy: no-referrer` and
  `X-Robots-Tag: noindex` are set on the public page and API.
- **Kinds:** *view and download* (files or folders) and *upload only* (folders). An
  upload-only link cannot list or read anything. Uploads always go into the shared folder
  itself, and a name clash always gets a new name. An uploader can never replace or see
  the owner's files, and never learns the new file's ID. An upload can only be resumed or
  cancelled through the link that started it.
- **Password:** Argon2id. Before the password is entered the link reveals nothing, not
  even the name. Attempts are rate limited per IP and link. Entering it sets an HttpOnly,
  SameSite=Strict cookie scoped to that link's API path and valid for 12 hours, signed
  with HMAC-SHA256 over the link ID, the expiry and the current password hash. It cannot be
  reused for another link, and changing the password invalidates it. The signing key is
  generated on first start and stored in `server_settings`.
- **Expiry and download limits:** checked on every request. The download count is taken
  atomically (`UPDATE … WHERE download_count < max_downloads`), so concurrent requests
  cannot exceed it. A download of a file's content counts once per browser: the counted
  request sets a receipt cookie (HMAC over the link ID, the node ID and an expiry, 12
  hours, scoped to that file's content path), and requests that bring it (seeking in a
  video, resuming, downloading again) are free, even after the limit is used up. Every
  request without a receipt counts, whatever its `Range` header says. (Until the security
  review of 2026-11-05 a request counted only if its Range started with `bytes=0-`, so
  `bytes=-1000000`, `bytes=00-` or `bytes=1-,0-` downloaded the whole file without
  counting; and seeking failed once a limit of one was used up.) A browser that was
  counted already holds the file, so letting it fetch the file again gives nothing away.
  Text previews and archive entries are not served in ranges and count on every request.
  Thumbnails do not count.
- **Revocation** is immediate. Revoked links are kept, marked, so that a token can never
  come back to life.
- All content goes through the same handlers as the owner's (ADR 0006): unsafe types are
  downloads with a sandbox CSP.

## Tests

The API tests attack the design: reaching nodes outside the share through every endpoint,
trashed and revoked links, expiry, 12 concurrent downloads against a limit of 3, wrong,
forged and borrowed unlock cookies, rate limiting, uploads trying to replace files or to
escape the folder through metadata, and one link resuming another link's upload.
Deliberately breaking the scope check, the atomic count, the upload ownership check or the
cookie signature each makes a test fail.

## Not yet

- An upload reserves its whole declared size when it starts, so whoever has an upload link
  without a cap (`max_upload_bytes`) can reserve the free disk, down to the reserve,
  without sending anything, until the link is turned off (then everything it reserved is
  released at once; since the security review of 2026-11-05) or the uploads expire after
  a week. A link has at most 50 unfinished uploads at a time. The web app gives new upload
  links a 1 GB cap by default; "no limit" is a deliberate choice of the owner (an API
  client that leaves the cap out gets no cap).
- No QR codes. A link's limits, expiry and password can be changed; what it is for
  (viewing or uploading) cannot: owners turn it off and make a new one.
- Sharing with other accounts on the same server: see ADR 0015.

## Choosing, and saving into one's own files (2026-11-14, K729)

A link's page should do more than show a list. Whoever has a link can tick items and take
them as one zip (`GET /public/{token}/zip?id=…`, at most 1000), sort them and see them as a grid. Each
named item must be inside the link and not in the trash, or nothing is sent and nothing counted.
Someone signed in on the same server may also "Save to My files" (`POST /public/{token}/save`): the
chosen items, or all of it, are copied into their My files or a folder of their own, and the copies are
theirs and count to them. It counts as one download, taken only after everything that can refuse has
answered (the folder is theirs and not the vault's, the copies fit in their space), so a refused save
takes nothing from the link. A password must have been given first; a link for one account works for
that account only, as ever. A vault file's link cannot be saved: its bytes are sealed and open only
in the browser with the key after the #. The request needs the session cookie and comes from our own
pages (`sameOrigin`), so another site cannot make a visitor save.

Tested (API): a zip of the chosen, never more than the link shows, by any ID, nothing from the trash,
refusals counting nothing; saving without a session, outside the link, into someone else's folder,
from another site, past the download limit, beyond one's space, through an upload-only link, before
the password, by an account the link is not for, and a vault file's link: each refused. Ten mutation
checks, each fails the tests. e2e: a stranger chooses two and gets them as one zip, sorts and switches
to a grid; signed in, saves one into My files.

## One link for several items (2026-11-14, K813)

One link carries several items, rather than a link per item. A row in `share_link_items`
(migration 0035) names each item, in order; the link's `node_id` is the first of them. Whoever has the
link sees a folder that is not one, whose id is the link's own and which holds the items; inside an item
everything works as for a link to that item. Every request through a link finds its node with `linkGet`,
which looks for the node among the link's items' descendants in one walk up its ancestors
(`GetWithinAny`), never with `node_id` alone: for several that is only the first item, so a forgotten
path would still reach no more than one of them. A link for several is for viewing and downloading
only: it never takes uploads (refused when made, when changed, and at the upload), and it is never for
one account. Its items are the person's own, out of the trash, not all of My files and not the vault's.
An item moved to the trash leaves the link; with all of them gone the link opens nothing.

Tested (API): the items and what is in them, through every public route; nothing beside them by any
route (their folder, a sibling not chosen, the owner's other files, a made-up ID), the zip and saving
into one's own files of the items only; what may not be an item (one, the same twice, someone else's,
My files, the vault and its files, over 1000), no uploads (made, changed with a folder first, at the
upload), the one-node route not taking items, an item in the trash. Ten mutation checks: eight fail the
tests; two guards against uploads survive, each because the other refusal catches the same request.

*Uploads through a link hold their room from the start, and public answers carry no content hash, also for `HEAD`, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
