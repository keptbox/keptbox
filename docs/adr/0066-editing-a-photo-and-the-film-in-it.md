# ADR 0066: Editing a photo, and the film in it

Status: accepted · 2026-12-22. Adds to ADR 0003 (files on disk) and to the viewer.

## Context

A photo could be turned in the viewer, and lay on its side again the next time. Phones put a short film into many of their photos,
which was stored and never shown.

## Decision

**An edit is a new version of the same file.** Not a second file beside it: the photo keeps its place in folders and albums, its links, its
heart and its date, and what it was is among its versions like any replaced content, or on an attached
disk, which keeps none, in that disk's trash (ADR 0044). `POST /nodes/{id}/edit` with `If-Match`, so an
edit of what someone else has just changed is refused (412). The date stays although content has changed (`drive.WithSameDate`),
since a photo would otherwise go to today in the timeline because it was turned.

**The server does it, not the client.** The app often holds a smaller picture, and a browser's canvas drops what the camera wrote.

**A JPEG that is only turned is not encoded again.** Its EXIF says how it is to be held; that is what changes, and one without gets a small
EXIF. A crop is encoded again at quality 95, with its EXIF and colour profile; the small picture inside the EXIF is wiped, since it still showed
what was cut away, and so is the film of a motion photo.

**A turned photo is longer than it was**, by a remark of a few bytes. A phone knows its own copy of a file by name and length
(ADR 0065), and would otherwise show and offer the photo as it was in place of the edited one.

**The server remembers how long the photo was as it came** (`edited_from`), through further edits, and forgets it when it is as it came
again or other content takes its place. The phone pairs a photo with the server's file by the receipt of the backup, which must have the
file's length; the edited one stood on the Photos page beside the phone's copy, as two photos. Now the receipt may have either length.

**JPEG and PNG only.** HEIC would need an encoder that is not in the binary, and an animated PNG would lose its movement: both are refused (415) with a
message, never half done.

**The film is found when it is asked for** (`GET …/content?motion=1`), wherever the photo can be opened: one's own, an album, the locked folder, a
link. Three ways of writing it are known: Google's XMP (both forms), Samsung's list at the end of the file and the `mpvd` box of a HEIC. Nothing the file says is
believed before a film (`ftyp`) stands at that place, within the file. The app does the same with a photo that is on the phone, without the network
(`mobile/lib/motion.dart`).

**The clients ask with HEAD, and only about a photo that stays on screen** a third of a second. Nothing is noted in the database.

## Consequences

- The phone's own copy stays as it was taken. The two are one on the Photos page. Free up space keeps the phone's copy,
  since the server's current file no longer has its bytes.
- A phone set up anew has no receipts. It then sends the photo as it was once more, beside the edited one.
- Versions are thinned out as for every file: the three newest stay, others for 90 days.
- A photo only on the phone is not edited here, nor one in the locked folder or in the vault.
- An iPhone keeps the film of a Live Photo as a file of its own beside the photo. The two are not joined.

