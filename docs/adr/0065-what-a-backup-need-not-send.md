# ADR 0065: What a backup need not send

Status: accepted · 2026-12-22. Adds to ADR 0034 (albums) and to the phone backup.

## Context

A library had been brought in from another program: photos in folders by year, and its albums. Then the phone backed up all its
albums. It asked the server about a photo only when the folder it was going to already had a file of that name and length, so
nearly all of it was sent a second time, and each album was made a second time beside the first. The phone also stood still now
and then during a long backup.

## Decision

**The bytes decide, wherever they are.** Name and folder no longer matter. The phone asks in two steps: which of these lengths the
server has at all (`POST /files/sizes`, 500 at a time), and only for a photo of such a length its SHA-256 (`/files/verify` with
`backup`). A new photo nearly always has a length the server has never seen, so it costs no reading. If a question fails, the
photo is looked at closer, never skipped.

**`backup` is not the question "may this be deleted from the phone".** A copy on an attached disk is a reason not to send, and no
reason to free the phone. The stricter question stays as it was. A copy on a disk that is not plugged in now does not count, nor
does the remembered sum of a file that another program has written over since: it is read again.

**Copies of one photo on the phone go once.** The first of those in hand says which file on the server holds them, and the others
take it without a question of their own.

**An album whose photos were all there elsewhere gets no folder**, and the phone remembers that it has none. A missing folder would
otherwise look like a deleted one, which sends the whole album again.

**A photo that was there gets a receipt like one that was sent**, so the phone shows it as backed up and albums can point at it.

**The photos no backup looks at are compared as well.** An album not chosen for backup, or a photo an older version had sent without
noting as which file, stood on the Photos page twice: as only on the phone and as only on the server. So the page compares all of the
phone's photos by itself, at most once an hour and never beside a backup, and Clean up does it when asked. The same rule holds: lengths first,
then the SHA-256 of those that could be there, and only equal bytes count. Name and length alone never do, since "backed up" is what
people delete by; how many had the length of a file there but other bytes is said in Clean up. The sums are kept, so a photo is read
once. The files that photos are already paired with are asked about too (`/files/gone`): one whose copy went, by the clean-up of
identical files or by hand, is compared again and takes the copy that stayed, or is no longer called backed up. Two photos of the phone with the same bytes are both backed up by the one file.

**An album of one's own with the same name is that album.** The phone fills it. An album the app had made a second time is put into
the older one once, and removed only when the server says everything is in it, nobody shares it and it still has the phone's name.
No file is touched.

**Cleaning up duplicates keeps what the copy stood for:** its places in albums, a cover, a heart go to the file that is kept.

**Long lists do not live among the settings.** Android writes all settings again for each that changes. The photos sent, the queue,
the files of watched folders and the album links have files of their own; the first is added to at its end. What must be known
afresh for every photo, whether it went into the locked folder meanwhile, is asked for by itself and not with all the settings.
Signing out waits for a run of the background task before these lists are forgotten.

## Consequences

- The server reads a file once for its SHA-256 the first time a phone asks about one of its length, and remembers it. The first
  backup against a large imported library keeps its disk busy for a while; the phone sends nothing meanwhile.
- A server older than this one is asked the old question about all photos: slower, with the same answer.
- An empty file is never "there already": it is sent, also after the phone forgot what it sent.
- A photo in the trash or in the vault is not counted, and is sent.
