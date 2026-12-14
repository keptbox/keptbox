# Review brief: the vault, before KeptBox is published (November 2026)

For a reviewer model working in this repository with a small budget. Read this whole file first and
keep to it: read only the files named here (others only to answer a specific question), change no
code, run no long checks (`tools/check.sh`, builds, the emulator). Short Go or Dart tests to prove a
point are fine; delete them afterwards.

## Why

KeptBox is a self-hosted home for files and photos (Go server with SQLite, SvelteKit web, Flutter Android
app). Its **vault** encrypts files on the person's devices so the server cannot read them (ADR 0017).
The ADRs say an outside review is still owed: everything was designed and written by one model,
without a second pair of eyes. The review comes before the project is published on GitHub,
because a vault that fails quietly is worse than no vault.

## What to read (in this order)

1. `docs/threat-model.md` (49 lines): who attacks, what is out of scope.
2. `docs/adr/0017-vault.md` (339 lines): format, keys, links, moves, padding (last section).
3. `docs/adr/0029-backup-into-a-locked-vault.md` (77 lines): the phone's drop box (X25519).
4. `web/src/lib/vault/crypto.ts` (436): the reference implementation.
5. `web/src/lib/vault/link.ts` (59): links that carry one file's key after the `#`.
6. `mobile/lib/vault.dart` (1081): the app's twin of crypto.ts plus the open vault; read the crypto
   parts fully, skim the rest.
7. `mobile/android/app/src/main/kotlin/app/keptbox/keptbox/VaultCipher.kt` (78): the phone's AES,
   trusted only after `trustCipher` in vault.dart checks it.
8. `mobile/lib/vault_key.dart` (91) and `.../VaultLock.kt` (112): the key kept behind the fingerprint.
9. `server/internal/drive/vault.go` (161) and `server/internal/api/vault.go` (141): what the server
   stores and the "only in the app" mode.
10. Only if needed: `web/src/lib/vault/session.svelte.ts` (uploads that resume, moving in and out).

## Questions to answer

Each with a verdict: **sound**, **weak** (explain), or **broken** (show how).

1. **Keys.** Argon2id settings and `headerIsSafe`; the recovery key; changing the password. Can a
   server that rewrites the stored header (it is the server's to give) weaken the KDF, swap in its own
   wrapped key, or roll the header back to an old password?
2. **Files.** A per-file key wrapped by the files key; 1 MiB AES-256-GCM chunks; nonce = counter plus
   a last-chunk flag; AAD = magic, file ID, index, last. Look for any way to reorder, swap, cut, extend
   or replay chunks or whole files, and for nonce reuse.
3. **Resumed uploads** encrypt a chunk again with the same key and nonce. ADR 0017 says this is safe
   only for identical plaintext, enforced by a sealed hash of the chunks (`sealCheck`). Is that check
   complete (which chunks it covers, a file changed between the check and the read)?
4. **Padding (new, K509).** PADMÉ with a 256-byte floor; the opener accepts either
   `sealedSize(size)` or `sealedSize(paddedSize(size))` (`plainIn`) and truncates. Can a server gain
   anything from the two accepted lengths? Is the floating point in the web's `paddedSize` exact for
   every size up to 2^53, and equal to the Dart version?
5. **Names.** The sealed meta binds `file_id`. Can the server swap names between files, replay an old
   meta, or move a file into another folder unnoticed? Is that in scope or a stated limit?
6. **Links.** `#v1.key.meta`: browsers send nothing after `#`. What does a link's holder learn beyond
   the one file; what can a server do to someone who opens a link?
7. **Drop box (ADR 0029).** The phone seals new files to the vault's public key while the vault is
   locked. Can the server substitute its own public key and read what phones drop? What does a stolen
   phone give away, for how long?
8. **Only in the app (`app_only`).** `fromBrowser` is "no `Authorization: Bearer` header". Can a
   browser session (cookie) obtain or forge a Bearer token, so that someone with a stolen cookie gets
   the header anyway? Look at `server/internal/api/auth.go` for how Bearer tokens are looked up.
9. **The phone.** Plain copies opened from the vault: where they live, when they go, whether previews
   of a file made *before* it was moved in (the app's thumbnail caches) stay on the phone in clear.
   The fingerprint key: is it invalidated when a new fingerprint is enrolled?
10. **Moving in.** The original and its versions are purged once the sealed copy is checked
    (`TestDeletedForGoodLeavesNoTrace` covers the server). Anything left: previews, search index,
    photo facts, the activity log, backups of the database?

## Then, only if budget remains

The server's surface for strangers, by risk: share links and uploads through them
(`server/internal/api/share*.go`), zip unpacking (`server/internal/drive/extract.go`), WebDAV,
sign-in and sessions (`server/internal/api/auth.go`). Same verdicts.

## What to write

One file: `docs/reviews/2026-11-vault-review.md`, in English, with:

- **Findings**, most severe first: severity (critical, high, medium, low, note), title, where
  (file:line), how it could be used, a suggested fix, and how sure you are.
- **Checked and sound**: what you looked at and found right, briefly, so it need not be checked again.
- **Questions for the owner**: decisions only the owner can take.

Write the file as you go, so that nothing is lost if the budget ends early. Do not fix code: the
findings are fixed afterwards by the usual way of working (tests, mutation checks, the gate).
