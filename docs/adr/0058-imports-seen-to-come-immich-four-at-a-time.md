# ADR 0058: Imports are seen to come, and Immich's come four at a time

Status: accepted · 2026-12-09. Changes ADR 0055 (Immich) and the progress of K1310.

## Context

An Immich import looked frozen: the count stayed the same for a long time. It should show the small progress too, come as fast
as it safely can, and lose nothing when it is cut off.

Until now a file counted only once it was whole: a 2 GB video stood still for minutes. When a run found some files there
already, the bar went by the number of files and the time left was not shown. Immich's originals came one at a time, one
request each: with tens of thousands of photos, the wait for each answer adds up to a long time.

Asked whether Immich on the same machine could be read from its disk instead: no. Albums, people, favorites and the archive
are in Immich's database, not in the files, and its library is usually root's, inside Docker. Its API on the machine's
network address does not go over the wire, and the time goes to reading and writing the disk either way. Immich's previews
are not used: KeptBox makes its own in the background, in its own sizes, after the import.

## Decision

- **The bytes count as they come**, for WebDAV, Dropbox and Immich: told every 256 KiB, the file's own size in the end, taken
  back when the file is not kept (broken halfway, refused).
- **The total is what comes**: the bytes of files there already, and of those left out where the size was known, leave
  `total_bytes`. So the bar and the time left go by bytes also on a second run.
- **The web shows the pace**, from what came between two looks (every 1.5 s), smoothed, beside "n of N files, x of y".
- **Immich four at a time**, the people's places too. What is there already is found by name and size, also a second of the
  same name in a year that was made "name (2)"; before, such a one was brought again at every run.
- **Nothing is risked for speed**: each file is still written to a temporary file, synced to the disk and only then put in
  place, so a cut-off leaves no half file; a stopped or failed run stops the other three, and their temporary files go.

## Consequences

- Four requests at a time to Immich; a small Immich server is not swamped by more.
- WebDAV and Dropbox still come one at a time: only their bytes are counted as they come.
- Tested with the fake Immich: four at most at a time and at least two, bytes seen while a file comes, a file broken halfway
  taken back and left out, a second run with the twin found again and nothing in the total.

## Later (2026-12-12)

- **A size Immich leaves out is asked for.** The owner stopped an import, ran it again, and everything came anew. Immich can
  leave `exifInfo.fileSizeInByte` out; without a size, "there already, by name and size" never matched. Now, when a file of
  that name is in the year's folder and Immich gave no size, its original is asked for one byte (`Range: bytes=0-0`) and the
  size is read from the answer, then the file is found as before. Stopping was checked too: a stopped run stays stopped,
  and the next brings only what is missing.
- **The photos and the videos are asked for**, beside the albums and the names.
  `no_photos` and `no_videos` leave them out; both left out is refused, nothing would come. A live photo's moving
  clip comes together with its photo into the same year folder (kept when photos come, even with `no_videos`, and left
  out with its photo when `no_photos` is set). The names are asked for always now, not only where faces are off: with
  faces on, each goes to the face found in its place.

## Since then (2026-12-22)

- Eight at a time now, for Immich only: on this machine's disk 160 files of 2 MB were taken in 3.2 s one at a time, 1.4 s four
  at a time, 1.15 s eight at a time and 1.4 s sixteen at a time. A slow disk was not measured.
- A file is summed while it comes, no longer read a second time from the disk.
- Previews made ahead of need wait for an import: one at a time, resting four times as long as they work.
