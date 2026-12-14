# ADR 0021: Update notice

Status: accepted · 2026-11-06 · changed by ADR 0049 (2026-12-06): on by default, asked at the setup, and only a signed release is believed

## Context

Most NAS victims in docs/security-lessons.md were behind on updates. But a server of one's own
that phones home by itself would go against why people run it.

## Decision

- **Off unless set:** `KEPT_UPDATE_URL`, an address giving `{"version":"1.2.3","url":"https://..."}`,
  asked once a day. There is no default, also because nothing is published yet; when it
  is, the install guide will offer the official address, and the owner can decide on a default.
- **The request says nothing:** no version, no server address, no identifier; the check is made
  here. The address's owner sees that some server asked, and from which IP.
- **The answer is untrusted:** the link must be https and the version a number, or it is ignored.
- **It tells, nothing more.** Administrators see a line on the Administration page. KeptBox
  does not download or install anything by itself; `kept update` does, when someone runs it
  (ADR 0024). A build without a version number, like "dev", is never told to update.

## Tested

Version comparison, bad answers (script and data links, plain http, oversize, not JSON), a
failed check keeping the last answer, what the request contains, against a fake server. e2e shows
the line. No real release exists to check against.

## Seeing what is in the vault (2026-11-06)

An opened vault uses the same list, selection, grid and viewer as a folder, through a `FileSource`.
The server cannot show any of it, so the browser decrypts:

- **One open file at a time**, as a `blob:` address in this tab, replaced by the next one. The whole
  file is decrypted first, so a large film takes a while and needs its size in memory. Decrypted data
  is not streamed to the player, because that would take a service worker.
- **Small pictures** of images, PDFs and videos, made one at a time when they come into view. This
  means fetching and decrypting the whole file, so there are limits: 32 MB for images and PDFs,
  64 MB for videos. Larger files keep their icon.
- **All of it stays in the tab.** Pictures are never sent to the server the way those of ordinary
  videos are, and locking revokes every address. The browser may still keep a large blob in its own
  temporary files while the tab is open.
- **Text** shows the first megabyte. A PDF is drawn from its bytes by `PdfView`, because a page has
  no way to fetch a `blob:` address under the CSP and a browser's own reader would need a frame.

Work nobody asked for (pictures) does not count as use, so it cannot keep the vault from locking.
Archives in the vault cannot be listed: that is done by the server.
