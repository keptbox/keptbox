# Review brief 2: sharing, sessions and WebDAV (November 2026)

For a reviewer model with a small budget. Read this whole file first and keep to it: read only the
files named here, and those only as far as a question needs (`grep` before reading whole files);
change no code; run no long checks (`tools/check.sh`, builds, the emulator, Playwright). A short Go
test to prove a point is fine (`cd server && CGO_ENABLED=1 go test -run Name ./internal/api/`);
delete it afterwards.

## Why

KeptBox is a self-hosted home for files and photos (Go server with SQLite, SvelteKit web, Flutter Android
app). The first review (`docs/reviews/2026-11-vault-review.md`) covered the vault; its findings are
fixed. It ran out of budget before the parts strangers and other accounts can reach. Those, and the
security code written since, have had no second pair of eyes. It comes before the
project is published. Attackers to keep in mind: a stranger on the internet with a link, another
account on the same server, someone with a stolen browser cookie or a stolen phone. The server's
administrator is trusted here (the vault covers that case, not this review).

## Already known, do not report again

- A share link's token is stored in clear next to its hash, so the owner can copy the link again
  (ADR 0007). A database reader can use live links: accepted.
- Members of a shared folder act as its owner inside it (ADR 0018); its files count to the owner.
- Anything the vault review listed, and its fixes (R1 to R13, in the maintainers' work log).

## What to look at, by risk (stop where the budget ends; write as you go)

### 1. Share links and uploads through them (most exposed)

Read: `docs/adr/0007-share-links.md`, `server/internal/share/share.go` (429),
`server/internal/api/public.go` (380), `server/internal/api/links.go` (209), and for uploads through a
link `CreateUploadVia` in `server/internal/drive/upload.go` (its `linkID`, `linkMax`).

- With a link (view, upload-only, with password, expired, revoked, download-limited), can one read,
  list or change anything the link does not show: another node by ID, the parent folder, a trashed
  item, a version, a preview, a zip of more than the link covers?
- An upload-only link must not list or read the folder and must not overwrite anything. Check
  names (`..`, `/`, NUL, Unicode tricks), `on_conflict`, the size cap (`max_upload_bytes`) against
  parallel uploads, and an upload left half-way.
- Password: how it is checked, rate-limited and remembered (cookie); a new password must lock out
  everyone who entered the old one. Download limits under parallel requests.
- New (K602): `PATCH /links/{id}` now changes `name`, `allow_download`, `allow_upload`. A link for
  one account (`recipient`) must stay a view link; uploads only into folders; only the owner's links.

### 2. Shared folders with roles (new, K603)

Read: `docs/adr/0018-shared-folders.md` (the last section is new),
`server/internal/api/sharedfolders.go` (188), `server/internal/drive/shared.go` (197), and in
`server/internal/api/api.go` the routes wrapped in `s.shared(`, `s.sharedChange(`, `s.sharedUpload(`.

- A member is swapped for the owner route by route, and other node IDs in a request are checked
  with `inScope`. Find any route or parameter that lets a member reach outside the shared folder.
- A member with `can_change = 0` may add only. Find any way to change or delete what is there: copy
  or move over an existing name, compress or unpack into an existing name, a version restore or
  delete, the trash, renaming through an upload, a favourite or thumbnail write, a tus upload that is
  someone else's (`sharedUpload`). Does a role change take effect on the next request everywhere?
- `PUT /shared/{id}/in-my-files`: only the member's own row?

### 3. Sign-in and sessions

Read: `server/internal/api/auth.go` (329), `server/internal/api/app_login.go` (126),
`server/internal/auth/auth.go` (519), and only where needed `passkeys.go` (273), `totp.go` (66).

- Cookie flags, CSRF (`sameOrigin` for cookie requests that change something), session expiry and
  sliding, sign-out and a disabled account ending sessions at once, rate limits (`allowPassword`, in
  `totp.go`).
- New (review F1 fix): sessions have a kind (`sessions.app`). `fromTheApp` decides it at sign-in
  (User-Agent `KeptBox `, no `Origin`, no `Sec-Fetch-Site`); a session sent as a cookie is never the
  app's; `POST /auth/app-confirm` marks a passkey-made app session with the account password, only if
  its stored User-Agent starts with `KeptBox `. Can a browser page, or someone with a stolen cookie
  and no password, end up with an app session? Is the User-Agent check enough for what it guards
  (the vault header only)?
- The app's code exchange (`/auth/app-token`): can another app or page take the code?
- Two-factor: can a password-only path skip the TOTP step (WebDAV, app-token, app-confirm)?

### 4. WebDAV and app passwords

Read: `docs/adr/0009-webdav-and-app-passwords.md`, `server/internal/api/dav.go` (322),
`server/internal/dav/dav.go` (328), `server/internal/auth/apppass.go` (142).

- Basic auth with app passwords: rate limits, can the account password be used, does revoking work at
  once. Paths: traversal, symlinks, names the web refuses. Can WebDAV reach the vault folder, trashed
  items, another account's files, or a shared folder beyond what ADR 0018 allows? Can it write where
  the web cannot (read-only disks, the vault's `.kbv` files)?

## What to write

One file: `docs/reviews/2026-11-sharing-review.md`, in English, written as you go, with:

- **Findings**, most severe first: severity (critical, high, medium, low, note), title, where
  (file:line), how it could be used (concrete request), a suggested fix, how sure you are.
- **Checked and sound**: one line each, so it need not be checked again.
- **Questions for the owner**: decisions only the owner can take.

Do not fix code: findings are fixed afterwards the usual way (tests, mutation checks, the gate).
