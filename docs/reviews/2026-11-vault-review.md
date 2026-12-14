# Review of the vault, November 2026

By a second model (Claude Fable 5.2), from `docs/reviews/2026-11-vault-review-brief.md`, on the
working tree after cb3f008. Read in full: the threat model, ADR 0017 and 0029, `crypto.ts`,
`link.ts`, `vault.dart`, `VaultCipher.kt`, `vault_key.dart`, `VaultLock.kt`, the server's `vault.go`
(both) and `auth.go`; of `session.svelte.ts` the upload, resume and open parts; a few lines elsewhere
where a question led (named in each finding). No code was changed. One thing was run: the web's
`paddedSize` against an exact reference (F8). Everything else is from reading, and says so.

**In one paragraph.** The cryptographic core is sound: I found no way for the server, a database
thief or a link's holder to read a vault file or its name, to swap, cut, extend or reorder chunks, or
to gain from the new padding. What I found is at the edges: one promise in the ADR that the code does
not keep (F1), a limit of the design that is nowhere written down and half of which is cheap to close
(F2), a nonce rule the web's resumed uploads do not fully enforce (F3), and several smaller things on
the phone. None of them lets the server read the vault today.

## What became of the findings

**Added afterwards by the maintainers.** Everything below this section is the review as it was written on 2026-11-12, about the
code of that day; only its summary for the maintainers is left out. Most fixes came with tests, and the most important rules were
broken on purpose once to see a test fail.

| Finding | What was done |
|---|---|
| F1 | Fixed. A session is the app's or a browser's from the moment it is made, and "only in the app" goes by that. One that a browser vouched for counts as the app's only after the account password is typed in the app |
| F2 | A limit of the design, now said in both apps and in ADR 0017: copies of the server's data from before still open with the old password. The server's own copy of the old header is gone after a change, and a new recovery key can be made |
| F3 | Fixed. A resumed upload on the web checks a hash of every chunk, and starts over with a new key if one differs |
| F4 | Fixed. Only a strong fingerprint or face opens the vault on the phone, never the screen lock's PIN |
| F5 | Fixed. A phone on the list can drop files only into its own folders of the vault |
| F6 | Fixed. A picture moved into the vault leaves the app's caches, decrypted files are removed at every start, and the phone keeps no names of what it sent into the vault |
| F7, F8, F9, F12, F13 | Fixed |
| F10 | Fixed. Each device remembers the newest header it saw and warns at an older one |
| F11 | Left as it is: sizes after padding still say a little, as written there |

The questions at the end were answered by these changes. An audit by an outside party has not been done.

## Findings, most severe first

### F1 (medium; a promise in ADR 0017 is false as written): "only in the app" is passed with a stolen session cookie

- **Where:** `server/internal/api/vault.go:13` (`fromBrowser`), `server/internal/api/auth.go:29-42`
  (`authed`), `server/internal/api/app_login.go:70-120`.
- **What:** `fromBrowser` is "the request has no `Authorization: Bearer` header". But a browser's
  cookie and the app's token are the same thing: one `sessions` table with no kind, and `authed` hands
  either to `Auth.Authenticate`. The app itself gets its token by reading `kept_session` out of
  `Set-Cookie` (`mobile/lib/api.dart:224`).
- **How it is used:** whoever holds a browser's session cookie (a copied browser profile, malware on
  the computer, a connection without TLS) sends it as `Authorization: Bearer <cookie value>`. The
  server then answers `GET /me/vault` with the header and lets `PUT /me/vault/app-only {"on":false}`
  through. ADR 0017 says the header is withheld "also with a stolen session cookie": it is not. A
  second way round: with the cookie, `POST /auth/app-code` then `POST /auth/app-token` mint a new
  session whose token comes back in `Set-Cookie`, readable outside a browser.
- **What it is not:** a page's own script (XSS, changed web code) cannot do this: the cookie is
  HttpOnly and it cannot read the new session's `Set-Cookie`. And the header still needs the vault
  password (Argon2id, 64 MiB). What is lost is "nothing to try passwords against".
- **Fix:** give sessions a kind when they are made (`web` or `app`; a migration), decided at sign-in:
  `app` only when the request carries none of what a browser always sends with a POST (`Origin`,
  `Sec-Fetch-Site`) and names itself the app. Judge `app_only` by the session's kind, never by the
  shape of the request. For the app-code flow, where a browser session vouches for the app: make those
  sessions count as `app` for the vault only after the account password was typed once in the app, or
  say plainly that a stolen browser session reaches the header through it. Ask for the account
  password again to turn `app_only` off, as `deleteVault` does. Then correct the ADR.
- **Sure:** yes, from the code; not run.

### F2 (medium; a limit of the design, written nowhere): an old vault password keeps working, and the recovery key cannot be replaced

- **Where:** `crypto.ts:183` (`changePassword`), `vault.dart:142` (`headerWithPassword`),
  `server/internal/drive/vault.go:56` (`previous_header = header`).
- **What:** the vault key never changes. Changing the password only wraps the same key again. So an
  old header together with the old password opens the vault for good, and with it every file, also
  those added later. The server keeps exactly that header on purpose (`previous_header`), and every
  daily copy of the database from before holds it too.
- **How it is used:** a person changes the vault password because they fear it is known. Whoever
  knows the old one and reaches the database (the administrator, a stolen disk or backup: the people
  the vault is for) reads `previous_header`, unwraps the vault key with the old password, and reads
  everything. The same holds for the recovery key, and worse: `by_recovery` is carried over unchanged
  and nothing in either client makes a new one, so a recovery key that leaked (a photo of the paper)
  can never be taken back. The fingerprint copy on a phone and passkey wraps also survive a password
  change; that is by design, but should be said.
- **Fix, in order of cost:**
  1. After a password change, write the new header a second time, so the old wrap leaves
     `previous_header` (the database already overwrites what it frees). Cheap; closes the live
     database. Old backups stay a stated limit.
  2. Add "New recovery key": with the vault open, wrap the vault key under a fresh recovery key, show
     it once, and push the old one out the same way.
  3. Say it in ADR 0017 and on the change-password screen: this protects against someone who gets the
     server's data from now on, not someone who already has a copy of it and the old password.
  4. Later, real re-keying. Note what it can and cannot do: files already sealed stay openable by
     whoever holds the old key and their sealed bytes; only re-sealing changes that.
- **Sure:** yes, from the code.

### F3 (low to medium): the web's resumed uploads do not fully enforce "the same nonce only for the same bytes"

- **Where:** `web/src/lib/vault/session.svelte.ts:640-700` (`sendWith`), `:559` (`resume`), `:511`
  (`read`).
- **What:** three gaps in the check that ADR 0017 relies on.
  1. *Two reads.* The sealed hash is made from one read of the chunks (`plainChunks`), the bytes that
     are encrypted come from a second read (`sealedBytes` calls `read` again). If the file's content
     differs between the two, the stored hash describes bytes that were never encrypted.
  2. *Retries in the same session are not checked at all.* After a failed request the loop reads the
     chunks again, overwrites `check` with a new hash and encrypts again. `sameCheck` runs only in
     `resume`, after a reload. A file that changed between two attempts is encrypted twice under one
     key and nonce, and both go to the server.
  3. *The check covers only the last batch.* On resuming, the client goes on from whatever
     `Upload-Offset` the server names. A server that names an earlier one (or one that really kept
     less) has the client encrypt earlier chunks again, from the file as it is now; those chunks are
     outside `check.first..last`.
- **What it gives:** for the chunk concerned, the XOR of the two plaintexts, and the means to forge
  chunks of that one file (GCM's authentication key). Both plaintexts are the person's own, and it
  needs a file that changes under the same name, size and date (`findPending`), or a browser that
  lets a chosen file's bytes change while it is open. Rare, but it is exactly the case the ADR says
  cannot happen. The app is not affected: it seals into a temporary file once.
- **Fix:** keep a SHA-256 for every chunk this upload has ever encrypted (in the job, and sealed in
  the pending entry: 32 bytes per MiB). Read a chunk once; hash that buffer; if a hash for that index
  exists and differs, abandon and start over with a new key; else record it and encrypt *that same
  buffer*. That closes all three, in a session and across reloads.
- **Sure:** yes for the code paths; not demonstrated with a run.

### F4 (low to medium; the owner's choice): on Android 11 and later the phone's PIN opens the vault, and a new fingerprint does not end it

- **Where:** `VaultLock.kt:36` (`allowed`), `:45-49` (key parameters), the class comment at `:25`.
- **What:** from API 30 the key accepts `BIOMETRIC_STRONG or DEVICE_CREDENTIAL`. So once "open with
  fingerprint" is on, the vault on that phone is as strong as the phone's screen lock: whoever saw the
  PIN and has the phone opens the vault without the vault password. Second, the comment says adding a
  fingerprint ends the key for good. For a key that also accepts the device credential, Android binds
  it to the lock screen's secure ID, not to the enrolled fingerprints, and
  `setInvalidatedByBiometricEnrollment(true)` then has no effect (AOSP,
  `KeyStore2ParameterUtils.addSids`). Since the PIN opens it anyway this adds no new way in, but the
  comment and the "gone" path promise something that happens only below Android 11.
- **Fix:** for a vault the owner calls "military level", accept `BIOMETRIC_STRONG` only on every
  version (then enrolment does invalidate, and a PIN alone opens nothing), with the vault password as
  the fallback. Or keep the PIN and say so in the app where it is turned on. Correct the comment.
- **Sure:** fairly, from Android's documented behaviour; to confirm on a phone with Android 11+: turn
  the fingerprint unlock on, add a second fingerprint, and see whether the vault still opens with it.

### F5 (low): what a stolen phone on the list can do is more than ADR 0029 says

- **Where:** `vault.dart:707-737` (`_adopt`), `:224-250` (`openDropped`), `crypto.ts:229-254`.
- **What:**
  1. *It can have the vault delete earlier backups for good.* At adoption, of the dropped files with
     one name and folder only the one with the newest `mtime` stays, and the others are removed with
     `remove`, which is trash **and purge**. The date is in the meta the phone signs. A thief drops
     junk under the names of the real backups with a later date; the next time the owner opens the
     vault, the app itself purges the real ones. ADR 0029 guards files "put in the vault any other
     way", but not earlier drops.
  2. *It can put a file into any folder of the vault* (`folder` is the phone's to say), for instance
     beside real documents.
  3. *It can make the vault unusable on the phone.* `openDropped` checks `file_id`, `name`, `size`,
     `mtime`, `file_key`, but not that `folder` and `type` are strings. A signed meta with
     `"folder": 1` passes, is adopted, and from then on `VaultFile.folder` throws a `TypeError`, which
     `list()` does not catch. The web's `openDropped` has the same gap.
- **Fix:** at adoption move older drops to the trash instead of purging (or keep the one before);
  check every field's type and that `name` is not empty and has no `/`; make the getters tolerant;
  consider letting a phone drop only below the folders it was given when it was added.
- **Sure:** yes for 1 and 3 from the code; not run.

### F6 (low): what stays readable on the phone

- **Where:** `mobile/lib/ui/widgets.dart:188` (thumbnail caches), `vault.dart:816` (`bringIn`),
  `mobile/lib/screens/vault.dart:185-189`.
- **What:**
  1. After a file is moved into the vault, its pictures stay in the app's caches in clear until the
     cache drops them by itself: the grid's thumbnails and the 2048-pixel view (`viewCache`), which is
     most of a photo. Nothing in `bringIn` removes them (`forgetThumbnail` is only for broken
     pictures). Likely also video posters and the folder list kept for "no connection", which has the
     file's name. ADR 0017 mentions the thumbnails; the 2048 view is worth more than a mention.
  2. If Android kills the app while the vault is open, the opened files stay in `cache/vault` until
     the vault *screen* is next opened (`v.lock()` in `_load`), not until the app next starts.
  3. The names of files a backed-up folder sent into the vault are kept on the phone in clear (the
     recently sent list, the log). They are the phone's own files, so this is small, but it is a
     place a vault's names live outside the vault.
- **Fix:** on a move in, evict that node's keys from both caches and the poster cache, and refresh
  the cached listing; remove `cache/vault` at every app start; keep (3) or drop the names at the
  owner's choice.
- **Sure:** (1) and (2) from the code, not seen on a phone.

### F7 (low): any file can be marked as a vault item

- **Where:** `server/internal/drive/vault.go:110` (`SetVaultItem`).
- **What:** it accepts any live file the account owns, not only files in the "KeptBox Vault" folder.
  A file so marked disappears from My files, search and the kind lists (`notVault`), and shows in the
  vault as unreadable. Someone with a session (not the app-only case, where a browser is refused) can
  hide files this way. It discloses nothing.
- **Fix:** accept only nodes whose parent is the vault folder.
- **Sure:** from the code.

### F8 (note): `paddedSize` on the web leans on floating point where an integer would do

- **Where:** `crypto.ts:276-284`.
- **What:** the first `Math.log2` is corrected by the two loops and is safe. The second,
  `Math.floor(Math.log2(e)) + 1` for the exponent's bit length, is not corrected. I ran the function
  in Node (V8, as Chrome) against an exact BigInt reference: 370 000 sizes, every power of two up to
  2^53 and its neighbours, and all exponents 8 to 52, with no difference. So it is right in V8. It is
  not checked in Firefox or Safari, and a `log2(8)` of 2.999… there would make the web pad to another
  size than the app: files one side cannot open. No secret is at stake, only that.
- **Fix:** `let s = 0; while (2 ** s <= e) s++;` in place of the logarithm. Also: the largest overhead
  for sizes of 256 bytes and more is 6.25 %, not "about 12 %" as the comments and the ADR say (12 % is
  PADMÉ's bound from one byte up; the 256-byte floor removes those sizes).
- **Sure:** yes (run).

### F9 (note): the web's `headerIsSafe` does not check types, the app's does

- **Where:** `crypto.ts:95` against `vault.dart:65`.
- **What:** `"65536" >= 65536` is true in JavaScript. I found no way to weaken the KDF through it (the
  lower bounds still hold, and a changed parameter only makes the password fail), so this is hygiene.
- **Fix:** `Number.isInteger` on `m`, `t`, `p`, as in Dart.

### F10 (note): things the format does not bind, and a cheap guard against an old header

- The wrapped file key's additional data is the label only, not the file ID. Harmless today (another
  file's wrap gives a key that fails every chunk), but binding the ID costs nothing in a next version.
- The header's fields are not bound to each other or to a revision. A server can put an older
  `droppers` into a newer header (ADR 0029 says a rollback is possible; this is the same).
- **A guard worth having:** each client remembers the highest header revision it has seen for the
  account (and a hash of it), in the keystore or `localStorage`, and warns when the server offers an
  older one. That turns "the server can hand out an old header unnoticed" into "noticed on every
  device that saw the newer one", for the old password (F2) and for a removed phone alike.

### F11 (note): what sizes still say after padding

Everything of 256 bytes or less seals to 352 bytes, so folder markers (empty files) are countable as
a class, and a small file uploaded right after a large one is recognisably its thumbnail. ADR 0017
says the second; the first is new with padding. Nothing to fix unless the owner wants folders hidden
too (then a folder could live in the header or in other items' metas instead of a file).

### F12 (note, server): a failed sign-in logs what was typed as the name

`server/internal/api/auth.go:248` writes `in.Login` to the log. People type their password into the
name field by mistake; it then sits in the server's log in clear. Log it only when it names an
existing account, or not at all.

### F13 (note, server): unpacking a zip puts no limit on the folders it makes

From `server/internal/drive/extract.go` as read for this review's context: entries, sizes and paths
are bounded, but one entry's path can be thousands of folders deep, and folders cost no quota. Only
the zip's owner can ask for it, so it is a way to slow one's own server, not to attack another's
account. A cap on depth (say 50) and on folders made would close it.

## Checked and sound

- **Q1, keys.** Argon2id 64 MiB, 3 passes; NFKC on both sides; `headerIsSafe` is called before every
  unlock and change on both clients and holds the floor, so a server cannot weaken the KDF (it can
  raise it and make unlocking fail, which it can do anyway). A server cannot swap in a wrapped key of
  its own: it would need the password, the recovery key or a passkey's PRF output to make a wrap that
  opens. Rolling back to an old password: see F2. The recovery key's encoding and HKDF are right.
- **Q2, files.** The nonce (flag, 64-bit index) and the additional data (magic, file ID, index, last)
  are the same in TypeScript, Dart and Kotlin. A cut file fails because the last chunk's flag is in
  both nonce and data and the length must fit the name; an extended, reordered or swapped file fails
  its tags; a file under another's name fails the ID check before anything is opened; an empty file is
  one authenticated empty chunk. One key seals one file once, except F3.
- **Q4, padding.** A server gains nothing from the two accepted lengths: it holds one ciphertext and
  cannot make the other; cutting a padded file to the unpadded length fails (tests exist, and the
  reasoning holds also where padding adds whole chunks). Dart's integer version equals the reference
  by construction; the web's, see F8. The zeros are inside the encryption.
- **Q5, names.** A meta carries its file's ID, so names cannot be swapped between contents. The server
  can still show an older name, an older folder or a deleted file again, and hide files: that is the
  stated limit (threat model, open point 5), not a new one. F10's guard does not cover items.
- **Q6, links.** A link's holder gets one file's key, name, type and size, nothing of the vault. The
  page shows only what an `img` or `video` element takes and saves the rest as
  `application/octet-stream` with `download`; the fragment is parsed strictly. A hostile server can
  read the `#` with changed page code: stated in the ADR.
- **Q7, drop box.** The phone never reads the box's public key from the server (`newDropper` computes
  it from the open vault's key; it is kept in the keystore), so the server cannot substitute its own.
  The signature covers the box, the ephemeral key, the phone's ID and the sealed name; low-order
  points are refused on both sides; a dropped name cannot pose as a folder or a thumbnail. A stolen
  phone cannot read the vault. What it can do: F5.
- **Q9, the fingerprint key** is used once per prompt through a `CryptoObject`, so the check is the
  system's and not the app's; what is stored in the settings is useless without it. See F4 for what
  "prompt" means on Android 11+.
- **Q10, moving in.** On the server the original, its versions, previews and index entries go, and a
  test reads the whole data folder for the text and the name. What stays is stated: database copies
  and backups made before. On the phone: F6.
- **The link page, the session cookie** (HttpOnly, SameSite=Lax, Secure over HTTPS, tokens stored
  hashed), **the same-origin check** on state-changing cookie requests: right as far as `auth.go`
  shows.

## Not reviewed (budget)

Share links and uploads through them, WebDAV, passkeys and two-factor, the previews' parsers, the
web vault's passkey (PRF) code, `incoming.ts`, the app's handling of what other apps send in. The
brief's second part is still owed, share links first.

## Questions for the owner

1. **F4:** should the phone's PIN be allowed to open the vault, or only a fingerprint (with the vault
   password as fallback)? The second is stronger and matches "military level"; the first is more
   convenient.
2. **F2:** is "changing the password does not shut out someone who already has a copy of the server's
   data" acceptable if it is said clearly, with the two cheap fixes (push the old header out, new
   recovery key)? Real re-keying is a larger piece of work.
3. **F1:** with the vault "only in the app", may a browser session still be used to sign the app in
   (the passkey flow)? If yes, a stolen browser session can reach the header through it unless the
   app asks for the account password once.
4. **F5:** should a phone be allowed to drop into any folder of the vault, or only below the folders
   chosen when it was added?
5. **F6.3:** may the phone remember, in clear, the names of files it sent into the vault?
