# Threat model

Written on 2026-11-11 from the decision records and the reviews, and brought up to date on 2026-12-13 after the
[review before the release](reviews/2026-12-before-release.md). It
says who we expect to attack a KeptBox server, what stands in their way, and where nothing does.
It is kept up to date with every feature that adds a way in.

## What is being protected

1. The files and photos of each account, and their names.
2. The means of reaching them: passwords, sessions, app passwords, passkeys, share links.
3. Vault files, which even the server must not be able to read.
4. That the data survives: no loss through a fault, an update, or one account acting on another.

## Who attacks, and what stands in the way

| Who | What they can do | What stands in the way | What does not |
|---|---|---|---|
| **A stranger on the network** | Reach the sign-in page, share links, WebDAV, public upload pages | Argon2id passwords, rate limits on sign-in, link unlock, WebDAV and passkeys; optional two-factor sign-in and passkeys; tokens of 256 bits; strict CSP; no debug or info pages | A server put on the open internet without HTTPS. A weak password with no second factor. Flaws we have not found |
| **Someone holding a share link** | Open what was shared, within the link's limits | One check for every route a link can reach; unlock cookies end when the password changes; download limits also hold for partial requests; upload-only links cannot read or replace | A link passed on is a link passed on. Upload-only links can be filled with unwanted files up to their cap |
| **Another account on the same server** | Everything a signed-in person can ask for | Every query is scoped to the asker; shared folders give exactly what was granted | A single missed check on a single route. This is the most common flaw in products like this and the first thing to re-test |
| **A file made to attack** (uploaded, or shared in) | Be parsed for a preview, be opened in a browser | Pictures are decoded in Go, with limits. Videos and PDFs go to ffmpeg and pdftoppm or PDFium, faces to OpenCV, as programs of their own with a time limit (faces see only the server's own preview); ffmpeg may open local files and real video containers only, and what comes back is decoded and encoded again (ADR 0038, 0039, 0041); user content is served as a download or under a sandbox CSP, never as a page of the app; archive paths cannot leave their folder | A flaw in a decoder could crash a request or use much memory. Those programs run as the same user as the server, so a flaw in ffmpeg or a PDF renderer that runs code reaches what the server reaches |
| **A page in the person's browser** (another site, a malicious link) | Send requests with the person's cookies | Same-origin checks on every state-changing route, cookie flags, CSP | |
| **Someone with the disk, a backup or the database** | Read everything stored | Passwords and app passwords are hashed. Vault files and names are encrypted. Backups to a cloud are always encrypted, to a disk if chosen | Ordinary files are plain files: that is the design. Share link tokens are stored readable, so a leaked database gives working links (ADR 0007). Disk encryption is the administrator's to set up |
| **The administrator, or whoever takes over the server** | Read and change everything on it, and change the web app's code | For vault files: keys never reach the server, names are encrypted, contents are bound to their file so they cannot be swapped | A server that sends changed web code can capture the vault password when it is next typed in a browser; the Android app narrows this. The server can hide vault files or show an older list. It sees how many vault files there are, their sizes and times |
| **A lost or stolen phone** | Use the app as its owner until the session is ended | Optional app lock, over everything the app shows; the vault locks and its key is wiped as far as the platform allows; sessions can be ended from any other device | A phone without a screen lock. A phone allowed to back up into the locked vault can add files there until it is removed, but not read it (ADR 0029) |
| **A dependency or the build** | Run as the server or in the page | Few dependencies; `govulncheck`, `pnpm audit` and `osv-scanner` (the app's packages too) before releases; updates of the server are signed (ADR 0024) | No reproducible build, no provenance, no automatic alerts yet. One GitHub account is the root of everything |
| **Ransomware on a synced or backed-up device** | Overwrite good files with bad ones | Versions; going back to a date for a folder or an account (ADR 0022); the trash | Changes made directly on the server's disk keep no version (ADR 0004) |

## What KeptBox does not try to do

- Protect ordinary files from the server's administrator. Use the vault for that.
- Hide that a person uses KeptBox, or how much they store.
- Stay safe on a server whose operating system is compromised.
- Replace a backup. It makes them easier; it is not one.

## Known open points

1. Reviewed by models and tests, not by an outside party; none of the vault's cryptography by a cryptographer.
2. Share link tokens readable in the database.
3. The server can withhold files of the vault, or give an older state of one. An older header of the vault is
   noticed by a device that has seen a newer one.
4. Supply chain: no provenance, no second factor enforced on the account that owns the repository.
5. On Windows the program lives in the person's own folder, so another program running as that person could replace
   it, and it is this program that asks an administrator once, for the status icons. A program that far in can ask by
   itself as well; what the Explorer loads afterwards is where only an administrator can change it.

Closed in December 2026 ([how](reviews/2026-12-before-0.10.md)): fuzzing of what reads strangers' files, a scan with
ZAP, many accounts at the same time, every route asked by every kind of asker, and CI actions pinned to a commit.

Each is on our list, with what to do about it.
