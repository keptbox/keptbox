# ADR 0009: WebDAV and app passwords

Status: accepted · 2026-11-05

## Context

People want to open their files from the system file manager (Windows Explorer, macOS
Finder, Dolphin, Nautilus), from rclone, and from phone apps, before KeptBox's own
sync clients exist. WebDAV is the protocol all of them speak. It authenticates with HTTP
Basic: the client sends a password with every request.

## Decision

- **WebDAV at `/dav/`**, using `golang.org/x/net/webdav` with an adapter onto the drive
  (`internal/dav`). Every operation goes through the same code as the web app: name rules,
  versions on overwrite, quotas, the change journal, live updates. A WebDAV **DELETE moves to
  the trash**, so a client's mistake can be undone. Writes go to a temporary file and are put
  in place in one step when the client finishes, so nobody sees half a file. OS clutter
  (`.DS_Store`, `._*`, office lock files) is accepted and dropped.
- **App passwords only.** WebDAV never accepts the account password. An app password is
  160 random bits, shown once, named after the device, and can be turned off on its own. It
  is stored as a SHA-256 hash: these secrets cannot be guessed, and a slow hash on every
  request (file managers send many) would overload a small server. Disabled accounts' app
  passwords stop working.
- **Hardening:** failed sign-ins are rate limited per IP. Requests that announce another
  origin are refused, because browsers send cached Basic credentials automatically. Lock
  tables are kept per user. A bad name or a full quota is answered before the upload with
  a clear status (403, 413, 507), instead of the misleading codes the library would give
  later. `GET`/`HEAD` responses are always `Content-Disposition: attachment` with the
  sandbox CSP: a browser can open `/dav/` URLs too, and the library serves files with
  their own type, so an `.html` file uploaded through a link would otherwise run as a page
  on KeptBox's origin with the owner's session cookie (found in the security review,
  2026-11-05).
- **PUT bodies:** a file is put in place only if its body arrived whole. The webdav
  package closes the file even when copying the body failed, and closing is what imports
  it, so a body that broke off (a malformed chunk, a limit) used to replace a file with its
  first part. A PUT without `Content-Length` cannot be checked in advance, so the quota
  and the disk reserve are enforced while it arrives: the server stops reading at the
  limit and answers 413 or 507 instead of writing everything to disk and refusing it
  afterwards (both found in the security review, 2026-11-05).

- **File times:** the `X-OC-Mtime` header (an ownCloud extension that rclone and other sync
  tools send) sets the file's modification time on disk and in the database. Without it, a
  sync tool cannot tell a changed file of the same size from an unchanged one, because the
  time it sees is the upload's. For rclone, use vendor `owncloud`.

## Tested

API tests cover all operations (PROPFIND, PUT, GET, MKCOL, MOVE, COPY, DELETE, LOCK and
UNLOCK). They also cover the account password being refused, revoked and disabled
credentials, one user's password with another user's name, user isolation with identical
paths, `..` paths, invalid names, overwriting a folder, quota, cross-origin requests and
password guessing. Breaking the username match or the disabled check makes a test fail.
rclone 1.75 was run against a real server: copying 202 files (150 MB) took 6.6 s,
`check` found no differences, a sync with deletions and renames worked (deleted files went
to the trash), and a 150 MB file came back byte for byte. With vendor `owncloud` the file
times are kept, a change that keeps the size is synced, and a second sync transfers
nothing. With vendor `other`, rclone compares sizes only and misses such changes; the
web app's instructions say to use `owncloud`. KDE's KIO client (what Dolphin uses) was run
against a real server: copy (including a
Turkish file name), list, read and move. A browser e2e test creates an app password in
the UI and uploads with it.

## Not tested yet

Windows Explorer, macOS Finder, GNOME/GVfs (not installed on the development machine)
and phone apps. Windows only accepts Basic auth over HTTPS, so it needs a reverse
proxy with TLS in front of KeptBox.

*App passwords ask for a code as well, when two-factor is on; setting a property changes nothing in the file, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
