# ADR 0003: File name rules

Status: accepted · 2026-11-05

## Decision

- Names are stored **NFC-normalised** (macOS sends NFD, everything else NFC; mixing them creates
  invisible duplicates).
- Names are **unique per folder ignoring case** (`report.pdf` and `Report.PDF` cannot coexist),
  because Windows and macOS clients cannot represent both. The database enforces this with a
  unique index using `COLLATE NOCASE`. NOCASE folds only ASCII, so the API also compares names
  with Unicode case folding.
- Names that are invalid on Windows (`<>:"/\|?*`, control characters, trailing dots or spaces,
  reserved names like `CON`) are rejected by the API with a clear message. Files with such names
  that are found on disk are shown in the web app and flagged, and are never renamed silently.
- Maximum name length is 255 bytes in UTF-8.

## Addendum, 2026-11-19: names from phones and browsers (K1703)

A phone keeps names the API refuses: WhatsApp saves documents and voice clips with no ending as
`DOC-20250916-WA0008.`, and the owner's folder backup failed on every one of them. Refusing such a file
leaves it never backed up, which is worse than a changed name. So the clients, not the server, change a
name the API would refuse into one that looks the same before they upload it, as rclone does:

- a dot or a space at the end → `．` (U+FF0E) or `␠` (U+2420); a space at the start → `␠`;
- `<>:"/\|?*` → their full-width forms (`＜＞：＂／＼｜？＊`);
- control characters → their control pictures (`␀`…`␟`, `␡`); marks that turn or hide text → `�`;
- a reserved name gets `＿` after its base (`con.txt` → `con＿.txt`); longer than 255 bytes is cut, the
  ending kept.

A name the server takes is never changed, and the look-alikes are characters the plain ones never
become, so two names do not turn into one. The server's rule stays as it is. The table in
`mobile/test/data/server_names.json` is read by the app's tests, the web app's (`web/src/lib/names.ts`,
in e2e/mobile.spec.ts), and the server's, which checks that every changed name is one it takes as it is.
What a backup remembers is the phone's own name, so nothing is sent twice. Downloading such a file to a
phone gives it the changed name.

## Addendum, 2026-12-27: KeptBox's own folder

`.keptbox` is the folder of KeptBox's own things on an attached disk and in a folder kept on a computer. It is refused under every name a
system opens it by: in any capitals, under the short name Windows gives it (`KEPTBO~1`), and with joiners or marks of direction in it, which an
old Mac disk (HFS+) does not see. Joiners in all other names stay: Persian and emoji need them.
