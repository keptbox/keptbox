# Review 2: sharing, sessions and WebDAV (November 2026)

By a reviewer model, following `docs/reviews/2026-11-sharing-review-brief.md`. Code read at commit
ce7c3fa. Nothing was changed. Written as the review went, so the order inside a section is the order
of finding; the summary at the end ranks them.

Status: **finished** (two passes, 2026-11-13). All four sections of the brief were looked at. Nothing
critical, high or medium was found. Not read: the passkey handlers beyond what sign-in needed, the
web's consent page for the app sign-in, albums (one question only), and nothing was run: every
"sure" below is from reading the code.

## What became of the findings

**Added afterwards by the maintainers.** The rest is the review as it was written on 2026-11-13, about the code of that day; only a
working note between its two passes and its summary for the maintainers are left out. The fixes came with tests, and most of the rules
were broken on purpose once to see a test fail.

| Finding | What was done |
|---|---|
| A1 | Fixed. Signing out ends the session on the server, however it was sent |
| A2 | Fixed. Making a session the app's asks for the two-factor code too, when it is on |
| A3 | Fixed. An account without a password never passes "type your password again" |
| A4 | Said in ADR 0017 |
| A5 | Fixed. Wrong passwords are counted for each account too, from anywhere: after 30 they are slowed down, and nobody is locked out |
| S1 | Fixed. A member who only adds can give a preview to a file that has none, not replace one |
| S2 | Fixed. With nested shares the role that allows more counts, and a test says so |
| S3 | Fixed. An upload in progress belongs to whoever started it |
| L1 | Fixed. Previews from 1024 pixels up count as downloads |
| L2 | Fixed. A counted download is good for two hours, and only for the client that made it |
| L3 | Fixed. Names with direction marks are refused |
| L4 | No change was needed: both apps give a new upload link a cap of 1 GB unless another is chosen. A link made through the API without a cap has none |
| D1 | Fixed. WebDAV does not see the vault's folder |
| D2 | Fixed. The name sent with a failed sign-in is not logged |

## Findings

**By severity** (details below, in the order they were found):

| | Finding | Fix is |
|---|---|---|
| low | A1 signing out in the app leaves its session alive on the server | small |
| low | A2 "the app's session" asks for the password, not the second factor | small |
| low | S1 a member who only adds can replace preview pictures | small |
| low | L1 a download limit does not cover previews (2048 px) | small, or say it |
| low | L2 a counted download is a 12-hour pass that can be handed on | say it, or bind it |
| note | A3 an account without a password passes every "password again" (not reachable today; before OIDC) | before K305 |
| note | D1 WebDAV reaches the hidden vault folder by its name | small |
| note | S2 nested shares to one person: the role is not defined | small |
| note | S3 an upload in progress can be touched by any member who knows its ID | small |
| note | L3 a name can hide its type with direction marks | small |
| note | L4 an upload link without a cap can fill the owner's storage | owner's choice |
| note | A4 what the app-session check rests on; A5 no per-account limit on password guessing; D2 the name in the WebDAV log | words, owner's choice |

### L1 (low): a download limit does not cover previews, which are most of a photo

- **Where:** `server/internal/api/api.go:208` (`/public/{token}/nodes/{id}/thumbnail` has no counter),
  `preview.go` (sizes up to 2048 px).
- **How:** a link made with "1 download" to a photo, or to a folder of photos: `GET
  /api/v1/public/<token>/nodes/<id>/thumbnail?size=2048` any number of times, by any number of people,
  never counts, and keeps working until the first full download uses the limit up. For photos a 2048 px
  picture is what most people want. The same for video posters and PDF first pages.
- **Fix:** either say on the link dialog that the limit counts downloads of the original, not
  previews, or make previews above the grid size (768 and up) count like `countDownload` does (with
  the same receipt, so a viewer swiping back does not count twice).
- **Sure:** yes, from the routes; not run.

### L2 (low): a counted download is a 12-hour pass that can be handed on

- **Where:** `share/share.go:392` (`Receipt`), `api/public.go:183` (`countDownload`), `:36`.
- **How:** the first `GET .../content` of a file sets the cookie `kept_download`; with it, that file
  can be fetched whole again and again for 12 hours, also after the link's limit is used up
  (`publicContent` lets an exhausted link through for a receipt). The cookie is a bearer value: copied
  to other machines it works there too. So "max 1 download" means "one person starts, and whoever has
  their cookie downloads for 12 hours". Expiry and turning the link off still end it at once.
- **Fix:** nothing needed if that is said (it exists so that video can seek). To tighten: bind the
  receipt to the client's `limitKey` and shorten it to an hour or two.
- **Sure:** yes, from the code.

### L3 (note): a stranger's file name can hide its type

- **Where:** `server/internal/names/names.go:45` (only `Cc` control characters are refused).
- **How:** through an upload link, `filename` = `invoice<U+202E>fdp.exe` is accepted (U+202E is
  category `Cf`) and shows as `invoiceexe.pdf` in lists. The server serves it as a download with a
  sandbox policy, so nothing runs in the browser; the risk is the owner opening it on a computer.
- **Fix:** refuse the bidirectional controls (U+202A to U+202E, U+2066 to U+2069) and U+200B to
  U+200F in `names.Clean`, for every name.
- **Sure:** yes for the check; the display was not tried.

### L4 (note): an upload link with no cap can fill the owner's storage

- **Where:** `drive/upload.go:193` (`checkSpace`): the link's own cap applies only when the owner set
  one; otherwise the owner's quota and the disk are the only limits, 50 open uploads at a time.
- **Fix:** a default cap for new upload links (say 10 GB, changeable), or say it in the dialog.
- **Sure:** yes.

### S1 (low): a member who only adds can replace the preview picture of files that are there

- **Where:** `server/internal/api/api.go:179` (`PUT /nodes/{id}/thumbnail` is `s.shared`, not
  `s.sharedChange`), `api/preview.go:112` (`putThumbnail`).
- **How:** as a member with `can_change = 0`: `PUT /api/v1/nodes/<owner's video or PDF>/thumbnail?rev=<rev>`
  with any JPEG. From then on everyone sees that picture for the file in grids and lists (the store key
  is node and rev, written over). ADR 0018 leaves the route open on purpose "because it changes no
  file"; but it changes what the others are shown for a file the member may not touch, e.g. a contract
  looking like something else. No data is lost.
- **Fix:** for a member who only adds, allow it only when the file has no preview yet (their own
  fresh upload), or only for nodes they uploaded; otherwise `adds_only`.
- **Sure:** yes for the route; that the store overwrites was read from `StoreThumbnail`'s key, not run.

### S2 (note): two shares of nested folders to the same person: which role counts is not defined

- **Where:** `server/internal/drive/shared.go:24` (`SharedScopeRole`, `LIMIT 1` with no order).
- **How:** share `A` with someone as "can change" and later `A/B` as "can add" (or the other way
  round). For a node inside `B` both rows match and SQLite returns either. No one gets more than the
  two shares together allow, but the owner who meant `B` to be stricter gets nothing for it, and the
  answer may differ between requests.
- **Fix:** `ORDER BY` so that it is defined: the most permissive row (that is what the member has
  anyway through `A`), and say in the People sheet that a share of a folder covers what is below it.
- **Sure:** yes from the query; not run.

### S3 (note): an upload in progress belongs to everyone in the folder who knows its ID

- **Where:** `api/sharedfolders.go:84` (`sharedUpload`), `drive/upload.go:229` (`GetUpload` by owner).
- **How:** any member, also one who only adds, becomes the owner for `HEAD/PATCH/DELETE
  /api/v1/uploads/{id}` of any session going into the shared folder: the owner's, another member's, a
  replace-upload, or one a stranger started through an upload link (the signed-in route does not look
  at `link_id`). With the ID one can cancel it or write other bytes into it. Nothing shows a session's
  ID to anyone but the request that made it (no listing, not in events; checked by grep), and IDs are
  random, so this is not usable today.
- **Fix:** keep who started a session (`created_by`) and let only that account continue or cancel
  it; refuse sessions with a `link_id` on the signed-in route.
- **Sure:** yes.

### A1 (low): signing out in the app leaves its session alive on the server

- **Where:** `server/internal/api/auth.go:306` (`logout` ends only the session in the *cookie*),
  `mobile/lib/api.dart:256` (`logout()` sends `Authorization: Bearer`, no cookie).
- **How:** the app signs out, forgets its token, and the server answers 204 without deleting
  anything. The session stays valid for 30 days after its last use and stays in the Devices list. A
  token that got out some other way (a backup of the phone, a proxy's log) keeps working after the
  person "signed out" exactly because they were worried.
- **Fix:** in `logout`, end the session of `tokenFrom(r)` whichever way it came (the same-origin
  check only for the cookie). A Go test: sign in with a Bearer token, log out, the token gets 401.
- **Sure:** yes, both sides read.

### A2 (low): making a session "the app's" asks for the password but not the second factor

- **Where:** `server/internal/api/vault.go:145` (`confirmApp` → `passwordAgain`).
- **How:** someone with a stolen browser cookie and the account password, but not the authenticator
  (so they cannot sign in): `POST /auth/app-code` with the cookie, `POST /auth/app-token` with
  `User-Agent: KeptBox x` (a new session whose stored User-Agent passes `MarkApp`), then `POST
  /auth/app-confirm` with the password. They now hold an app session: the vault header (to try vault
  passwords against, offline) and the right to turn "only in the app" off. A fresh sign-in would have
  needed the code; this path to the same thing does not.
- **Fix:** when two-factor is on, `app-confirm` takes `code` too and checks it as `login` does
  (with `totpTries`).
- **Sure:** yes from the code; the three requests were not run.

### A3 (note, not reachable today): an account without a password passes every "password again" check

- **Where:** `server/internal/auth/totp.go:72` (`checkOwnPassword` returns nil when `password_hash`
  is NULL).
- **How:** every account made today has a password (`validate`), so nothing to use yet. The column
  allows NULL "for OIDC/passkey-only accounts", and OIDC is planned (K305). From that day, for such
  an account, anything typed passes `passwordAgain`: starting the vault over (`POST /me/vault/delete`
  deletes every sealed file), `app-confirm`, two-factor changes, the admin's storage actions. A session
  left open, or a stolen cookie, would be enough for all of them.
- **Fix:** before K305: for an account with no password these routes need another fresh proof (a
  passkey assertion, or a new OIDC sign-in within the last minutes), never nothing. A test that pins it.
- **Sure:** yes.

### A4 (note): what the app-session check really rests on

- `fromTheApp`'s comment says a page cannot set its User-Agent. Firefox and Safari let `fetch` set
  it. The check still holds for pages, because a page cannot drop `Origin` from a POST (and browsers
  on https add `Sec-Fetch-Site`). Worth correcting the comment so nobody later relies on the
  User-Agent alone.
- `MarkApp`'s condition (the session's stored User-Agent starts with `KeptBox `) is met by any
  non-browser client that names itself so in `/auth/app-token`. It keeps a browser's own session from
  being promoted; it is not a secret. What guards the vault header against a stolen cookie is the
  account password (and, after A2, the second factor). That is enough for what it guards, as long as
  it is described that way in ADR 0017.
- `POST /auth/app-code` turns any live session into one more session without asking for anything:
  normal for this kind of flow, but a stolen cookie can mint sessions that outlive "sign out" of the
  stolen one. They do show in Devices; "Sign out everywhere else" and a password change end them.

### A5 (note): password guessing is limited per address, not per account

- **Where:** `api/auth.go:268`: `loginIPs` (per address) and `logins` (per address and name).
  Two-factor codes are limited per account (`totpTries`); passwords are not.
- **How:** many addresses can each try ten passwords a minute against one account. Argon2 makes each
  try cost the server, not the attacker.
- **Fix (owner's choice):** a slow per-account limit as well (say 30 failures an hour from anywhere,
  then a delay, not a lock-out, so nobody can lock the owner out).
- **Sure:** yes.

### D1 (note): WebDAV reaches the vault's folder by its name, though listings hide it

- **Where:** `server/internal/drive/webdav.go:24` (`ResolvePath` uses `sibling`, which does not
  leave the vault folder out; `Drive.List` does, with `notVault`).
- **How:** the folder's name is fixed and public (`KeptBox Vault`). With an app password (say the one
  given to a media player): `DELETE /dav/KeptBox%20Vault` sends the whole vault to the trash, `MOVE`
  renames it (the apps then make a new, empty one and the sealed files drop out of sight), `PUT
  /dav/KeptBox%20Vault/x.kbv` writes over a sealed file. Nothing can be *read* that way (ciphertext),
  and the trash keeps what was deleted for its days, so this is about damage, and an app password can
  already trash every plain file. But the web and the app go out of their way to keep the vault
  folder out of reach of accidents, and WebDAV does not.
- **Fix:** refuse the path in the WebDAV layer (`resolve` and `parent` answer "not found" for the
  vault folder and below), and consider refusing rename, move and trash of that folder in
  `Drive.Update` / `Drive.Trash` for everyone but the vault's own routes.
- **Sure:** yes for the path lookup; the three requests were not run.

### D2 (note): a failed WebDAV sign-in logs the name that was sent

- **Where:** `server/internal/api/dav.go:77`. The same thing review F12 removed from the web's
  sign-in: clients and people put secrets in the wrong field. Log the address only.

## Checked and sound

### Share links, the public side (`api/public.go`, `share/share.go`)

- Every public route resolves the token first (`publicWith`); a revoked link, a link of a disabled
  account and a token of the wrong length are all "not found"; expiry is checked before anything else.
- A link for one account (`mayUse`) needs that account's or the owner's session cookie; to anyone
  else it does not exist.
- A password-protected link needs the unlock cookie on every route, the info route included. The
  cookie is an HMAC over link ID, expiry and the current password hash, so a new password locks
  everyone out; the rate limit runs before the (costly) password check.
- The unlock HMAC and the receipt HMAC cannot be mistaken for each other (different message shapes,
  link IDs are the server's).
- Reads go through `GetWithin` / `ListWithin` / `PathWithin` / `OpenWithin`: the node must be live
  (not trashed) and have the shared node among its ancestors. Another node's ID gives "not found".
- `TakeDownload` is one atomic UPDATE: two requests cannot both take the last download.
- Uploads through a link: always into the shared folder itself, always `on_conflict = rename`, and
  only the link that started an upload can continue or cancel it (`linkUpload`). The new file's ID
  is not returned.
- `clientIP` takes the last `X-Forwarded-For` value when a proxy is trusted: the one the proxy
  wrote, not one the client sent.
- Changing a link (`Update`, K602): only the owner's own, live link (`created_by`, not revoked); a
  link for one account cannot gain uploads or lose viewing; uploads only for folders; a link must keep
  viewing or uploading; `recipient_id` cannot be set from JSON (`json:"-"`).
- Creating a link or a share: `Drive.Get` by the acting user, so not on a folder one is only a member
  of; not on the root.
- The upload cap of a link counts what is finished plus every open session, under the drive's lock;
  sessions of a link that stopped working reserve nothing and cannot be continued (`sessionLive`).
- Names from strangers go through `names.Clean`: no `/`, `\`, `..`, control characters, reserved
  Windows names; NFC. (But see L3.)
- File content is served as a download unless its type is on a short list (images, PDF, plain text,
  video, audio), always `nosniff`, and with `sandbox` in the policy except for PDF: an uploaded HTML or
  SVG file does not run in the app's origin.

### Shared folders and roles (`api/sharedfolders.go`, `drive/shared.go`, the routes)

- Members are swapped for the owner only on the routes wrapped in `s.shared`, `s.sharedChange`,
  `s.sharedUpload`, plus `createUpload` and `zip`, which call `asMember` themselves. Everything else
  (copy, extract, links, shares, members, rollback, trimming versions, purge, empty trash, sha256,
  search, activity, storage) acts as the member, for whom the owner's IDs do not exist.
- Extra IDs are checked: a move's target (`inScope`), `compress` and `zip` lists (`inScope`), a
  version by `id AND node_id`. The shared folder itself cannot be renamed, moved or trashed by a member.
- A member who only adds is refused: PATCH and DELETE of nodes, version restore, trash restore, and an
  upload with `on_conflict=replace` (exact string; other values are rejected by the drive). `compress`
  and a tus upload always get a free name. Mkdir with `exist_ok` changes nothing. (But see S1.)
- A role change, a removal, the folder going to the trash and a disabled owner all take effect on the
  next request: `asMember` reads the row every time, and `live` refuses anything below a trashed folder.
- The folder trash and trash previews: only items whose own parent chain passes through the shared
  folder. Restore puts an item whose folder is gone into the owner's root: out of the member's reach,
  no leak.
- `PUT /shared/{id}/in-my-files`, favourites (`reachable`) and leaving touch only the caller's own row.
  Members are listed to the owner only.
- Albums (looked at for one question only): only the caller's own photos can be added, so access to
  a shared folder cannot be kept through an album. The rest of ADR 0034 was not reviewed.
- Copying into or out of a shared folder is refused for members (the copy acts as the member). A gap
  for the planned "Copy to My files", not a hole.

### Sign-in and sessions (`api/auth.go`, `api/app_login.go`, `auth/auth.go`)

- Session tokens are kept hashed; a token of the wrong length is refused before the database; a
  disabled or deleted account's sessions stop at once (checked on every request, and deleted when the
  account is disabled); a password change ends every other session.
- The cookie is `HttpOnly`, `SameSite=Lax`, `Secure` on https, `Path=/`.
- Cross-site request forgery: every cookie request that changes something must pass `sameOrigin`
  (`Sec-Fetch-Site` same-origin or none; else `Origin`'s host equal to the request's; `Origin: null`
  fails). Sign-in, setup, app-token and log-out check it too. Bearer requests need no such check: a
  page cannot add that header across sites, and no CORS is offered.
- Sign-in: the same error and the same work for an unknown name and a wrong password; "disabled" is
  said only after a correct password; rate limits before the password check.
- A session sent as a cookie is never treated as the app's, whatever its kind (`app && !viaCookie`).
- With a stolen cookie and **no** password there is no way to an app session: `app-confirm` needs
  the password in every path (but see A2 for the second factor, A3 for accounts without a password).
- The app's code exchange is PKCE: the code is 256 random bits, lives two minutes, is used up by any
  attempt, and is worthless without the verifier that never left the app. Another app that catches
  the `keptbox://` link cannot use it. (The consent page itself was not read.)
- Sessions slide: 30 days from the last use, with no absolute end. Usual for this kind of app.

### WebDAV and app passwords (`api/dav.go`, `dav/dav.go`, `auth/apppass.go`, `drive/webdav.go`)

- Only app passwords sign in: 32 random characters, kept hashed, looked up by hash together with the
  account name; the account's own password is never tried here, so there is no way round two-factor
  through the password. Deleting an app password, or disabling the account, works on the next
  request. Failures are limited per address before anything is looked up.
- Paths are names looked up one by one in the caller's own tree in the database
  (`ResolvePath`), after `path.Clean`: no `..`, no symlinks, no disk paths from the client. New names
  go through `names.Clean`. Only live nodes: the trash is not reachable.
- Another account's files and shared folders are not reachable: the file system is built for the
  signed-in account only (ADR 0018 says shared folders are not on WebDAV yet; true).
- Read-only disks are refused before the upload (`davTouchesDisk`), for the path and for a MOVE or
  COPY destination. Quota and disk space are checked before and while the bytes arrive.
- A browser opening `/dav/` gets every file as a download with the sandbox policy; a request that
  announces another origin is refused.
- Delete goes to the trash; a PUT appears only when whole (`ImportFile` at close).

## Questions for the owner

1. **Download limits (L1, L2):** should "1 download" also stop previews and bind the 12-hour pass to
   the first device, or is it enough to say on the dialog what the limit counts?
2. **Upload links (L4):** a default cap for new upload links, and how big?
3. **The vault folder (D1):** may WebDAV see it at all? Suggested: no.
4. **Password guessing (A5):** a slow per-account limit from anywhere as well?
5. **Before OIDC (A3):** what should an account without a password show for "type your password
   again": a passkey, a fresh sign-in at the provider, or are such actions simply not offered?
