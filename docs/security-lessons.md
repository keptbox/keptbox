# Lessons from real incidents

What went wrong at comparable products, and where KeptBox stands. Input for the full security
test before release (web, mobile, desktop). Researched 2026-11-06 from public reports; each
"checked" below was looked at in this code on that day, which is not the same as a security
audit.

| Incident | What happened | Lesson | KeptBox |
|---|---|---|---|
| ownCloud CVE-2023-49103 (CVSS 10) | A third-party library exposed a PHP info page; in containers it showed environment variables with admin and mail passwords. Mass exploited within days. Disabling the app did not help. | Dependencies are attack surface. No debug pages. Secrets stay out of anything a page can print. | No debug or info endpoint; `/health` gives only a status. `govulncheck` on 2026-11-06 **found two known flaws in compression libraries, now updated**; `pnpm audit` clean. Run both before each release (`make audit`). |
| QNAP DeadBolt, Qlocker (2021–22) | Ransomware on NAS devices reachable from the internet, largely unpatched ones, through open router ports. | Most victims were exposed and behind on updates. Files on the same box are not a backup. | Install guide steers to Tailscale or a TLS proxy. **Open:** a notice in the app when an update exists; off-site backup (in progress). |
| Synology CVE-2024-10443 (CVSS 9.8) | Unauthenticated command injection in a photo service, running as root, zero-click. | Do not shell out. Do not run as root. | Checked again on 2026-12-13: the server starts other programs (ffmpeg, pdftotext, rclone, Python for the search of pictures), each directly with its arguments and never through a shell. Pictures are read in pure Go, the container runs as user `kept`, systemd unit is sandboxed. |
| Dropbox 2012 | An employee reused a password from a LinkedIn breach; a file with 68 million credentials was taken. | One password must not be all that stands in the way. | Argon2id, rate limits, passkeys, optional two-factor sign-in (ADR 0020). |
| Dropbox Sign 2024 | A back-end service account was taken over: emails, hashed passwords, API keys and OAuth tokens. All had to be rotated. | Tokens are as sensitive as passwords. | App passwords are stored hashed. **Share link tokens are stored readable** (ADR 0007, so they can be copied again): a leaked database reveals working links. Google tokens for backup must be encrypted at rest. |
| MEGA 2022 (ETH Zurich) | Keys were not integrity-protected, so a malicious server could tamper with them and recover keys and files. | In end-to-end encryption, the server's data is hostile input. Authenticate everything. | Vault: AES-GCM everywhere, labels separate each use, file ID binds contents to names. **Found and fixed from this lesson:** the server could lower the Argon2 settings in the header; the browser now refuses that. Still open: a server can hide files or show an older list, which the vault cannot notice. |
| Dropbox and Box share links 2014; Box 2017 | Links leaked through the Referer header and search engines; guessable Box addresses exposed hundreds of thousands of documents. | Links must be unguessable, and must not leak. | Checked: 256-bit tokens, `no-referrer`, `noindex`. |
| Nextcloud CVE-2018-16464 | After a link's password changed, those already unlocked kept access. | Access must end when the secret changes. | Checked: unlock cookies are signed over the password hash, so a change ends them. |
| Nextcloud CVE-2026-45282 | A side route to attachments got around a share's password and download limits. | Every route to content needs the same check. | All link routes pass one check (`publicWith`), and the Range bypass of download limits was fixed in the review of 2026-11-05. Re-test with each new route. |
| Nextcloud CVE-2020-8294 and other stored XSS | Saved content ran as script. | User content is never HTML. | Text shown with `textContent`, sandbox CSP on content, strict CSP on the app; a WebDAV XSS was fixed in the review. |
| Ransomware through sync clients (general) | Encrypted files sync over good copies. Restoring file by file is slow. | Versions are the way back, and need a bulk restore. | Versions exist for changes through KeptBox. **Open:** changes made on the disk keep no version (ADR 0004); no way to roll back a folder to a date. Must be solved before the sync clients. |

## What became of the list before the release

Done before 0.9.0: two-step sign-in (ADR 0020), the update notice (ADR 0021) and signed updates (ADR 0024), putting a folder or an
account back to a date (ADR 0022; not for files changed on the disk by other programs), and the full review of the server, the web
app, the Android app and the desktop program, in two rounds ([what it found](reviews/2026-12-before-release.md)).

Done before 0.10.0: fuzzing, a scan with ZAP, many accounts at once and every route as every asker
([what it found](reviews/2026-12-before-0.10.md)).

Done before 0.10.6: three more rounds, on 27 December 2026. What they found is told here about a month after the release, when most servers have it.

Still open, also in the [threat model](threat-model.md):

1. **An outside review**, above all of the vault. So far it was read and attacked by us and by AI models only
   ([the vault's review](reviews/2026-11-vault-review.md)).
2. **Share links can be read in the database**, so that a link can be copied again later. Keeping only a hash would end that. For 0.9
   they stay readable: whoever has the server's disk has the shared files beside them. A copy of the database alone does give away
   links, but not their passwords, which are hashed.

## Sources

- [ownCloud CVE-2023-49103](https://www.helpnetsecurity.com/2023/11/28/cve-2023-49103/)
- [QNAP DeadBolt](https://www.techtarget.com/searchsecurity/news/252518453/QNAP-devices-hit-by-DeadBolt-ransomware-again), [QNAP advice](https://thehackernews.com/2022/05/qnap-urges-users-to-update-nas-devices.html)
- [Synology CVE-2024-10443](https://www.helpnetsecurity.com/?p=315936)
- [Dropbox 2012](https://techcrunch.com/2016/08/30/dropbox-employees-password-reuse-led-to-theft-of-60m-user-credentials)
- [Dropbox Sign 2024](https://securityaffairs.com/162654/hacking/dropbox-sign-production-environment-hacked.html)
- [MEGA: Malleable Encryption Goes Awry](https://eprint.iacr.org/2022/959)
- [Box 2017](https://infosecurity-magazine.com/news/file-sharing-links-leave-data-out-1), [Dropbox link flaw 2014](https://www.csoonline.com/article/545066/data-protection-dropbox-fixes-flaw-that-exposed-user-documents.html)
- [Nextcloud advisories, third-party list](https://cve.imfht.com/vendor/Nextcloud?lang=en) (check against Nextcloud's own page)
