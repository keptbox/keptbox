# ADR 0038: Pictures of videos and PDFs, made on the server where it can

Status: accepted · 2026-11-21 (K115)

## Context

Go reads JPEG, PNG, GIF, WebP and HEIC's thumbnails, not a video or a PDF. Until now their picture came
from a client: the phone right after a camera upload, the browser on first view (`PUT .../thumbnail`,
ADR 0006). A video that came another way (a folder backup like WhatsApp's, WebDAV, an import) had a plain
icon until some browser opened it. So the server makes them, with ffmpeg.

## Decision

- **Optional programs, found at start:** `ffmpeg` for a frame of a video (a second in, or its start when
  shorter), `pdftoppm` from poppler for a PDF's first page. Without them everything works as before. The
  Docker image has both; on a plain Linux, `apt install ffmpeg poppler-utils`.
- **When:** a thumbnail is asked and none can be decoded or is kept: the server makes one, keeps it in
  every size, and answers it. The background preparing of photos does the same for videos ahead of time.
- **They read untrusted files, so:**
  - ffmpeg opens the file protocol alone (`-protocol_whitelist file`) and real video containers alone
    (`-format_whitelist mov,mp4,…,matroska,webm,avi,…`), with the input named `file:<absolute path>`.
    A "video" that is an HLS playlist or a concat list would otherwise make ffmpeg read other files or
    addresses and draw them into the picture (the thumbnailer attacks that hit others). ffmpeg 9 refuses
    those by itself; the distributions' 4.x and 6.x do not, which is why the lists are always given.
  - A time limit of 30 s, a few at a time (the preview workers' slots), at most 2 MB of output.
  - What they make is decoded and encoded again as a picture from a client is: only pixels are kept.
- Clients keep sending their pictures too: on a server without the programs nothing changes.
  `KEPT_FRAMES=off` leaves the pictures to the clients on a server that has them (the browser tests
  run so, to keep testing the browser's way; the server's way has its own tests).

## Tested

The preview package: a real film gets a picture in every size; an HLS playlist named `.mp4` pointing at
another film on the disk, and a concat list, give none and keep none; every ffmpeg call carries both lists
before the input (the test that fails if either is dropped: the playlist test alone passes on ffmpeg 9
without them); a text file, a key leaving the cache, a relative path and a failing program are refused; a
PDF's first page (where pdftoppm is installed; the checks run where it is not, so that test is skipped
there and was run on the host). The API: an MP4 uploaded with no picture answers one (failing without the
change).

## Addition, 2026-12-26: a bound on their memory

A film of 1.5 MB, with one frame of 14,000 × 14,000 pixels, had ffmpeg take 1.6 GB; a PDF of 14 KB had pdftoppm take 1.4 GB, and several at once
could take all a small server has.

- Each program gets its share: half of the memory there is, divided among those that may run together, but never less than 384 MB (a 4K film needs
  256) nor more than 1 GB (an 8K film needs 640). The bound is `RLIMIT_DATA`, set by the server right after the start (`machine.Bound`), so that no
  other program is needed for it and libraries do not count. Not on macOS and Windows, where no server runs. pdftotext has it too.
- ffmpeg opens no film with more pixels than a photo may have (ADR 0006), and keeps to few threads: it started as many as there are cores for each of
  its parts, each with pictures of its own. For one frame that was three times the memory (4K: 598 MB instead of 215 on 16 cores) and no time won.
- They get two minutes of work at most, also when the server that started them is gone.
- One picture is drawn for all who ask for it at the same time. The one who draws has a place already, so that a picture made ahead (ADR 0032),
  which waits behind people, never keeps a person waiting for the same file.
