# ADR 0043: Word, Excel and PowerPoint read in the browser

Status: accepted · 2026-11-22 (K1743)

## Context

Office previews were left out at first (2026-11-21) for what they take on the server
(LibreOffice: hundreds of megabytes, slow on a small machine). The question came back: is there a way for
Word, Excel and PowerPoint files that puts no load on the server? The app may wait.

## Decision

- **In the browser, nothing on the server.** The viewer reads the file's bytes it already has the right
  to and draws them: Word with `docx-preview` (Apache 2.0, pages as HTML), workbooks with SheetJS
  (Apache 2.0, from its own CDN tarball, pinned in the lock file; `.xlsx`, `.xlsm`, `.xls`, `.ods`) as one
  table a sheet, the first 2,000 rows and 100 columns, and decks (`.pptx`) by our own reading of the file
  with `jszip`: each slide's text, titles larger, and its pictures. A preview, not the program: layout,
  charts and fonts are approximate; Download opens it properly.
- **Loaded only when such a file is opened**: each reader is its own chunk; no page carries them otherwise.
  Files over 40 MB are not read here.
- **What a file brings is cleaned** before it is shown, as anyone's file can be (a share link, a shared
  folder): scripts, frames, objects and forms removed; every `on…` attribute removed; links only to the
  web, mail or within the page, opening apart (`noopener`); pictures only from the file itself (`blob:`,
  `data:image`). The page's CSP stays as it is (scripts only from the server itself).
- **Icons of their own**: Word blue, Excel green, PowerPoint orange-red; plain text grey-blue.
- The vault's files are read from their decrypted bytes the same way.

## Not

- Legacy `.doc` and `.ppt`, `.odt` and `.odp`: downloaded as before.
- The app: later, as the owner allowed.

## Tested

e2e with files made in the test: a Word file with a `javascript:` link (removed; the page's title
untouched by a click on it) and a web link (kept, opening apart); a workbook with markup in a cell (shown
as text, no element made) and two sheets as tabs; a deck's two slides in order with the title. The link
cleaning mutation-checked. The icons' colours checked on My files.
