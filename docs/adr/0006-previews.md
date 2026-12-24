# ADR 0006: Previews

Status: accepted · 2026-11-05

## Context

Previews run on files from users, and from people users get files from. They are where
media servers most often meet remote code execution (image and video decoders, archive
tools). They must also run on a Raspberry Pi with 1 GB of RAM.

## Decision

- **In-process, pure Go, no external programs.** Image decoding uses Go's decoders (JPEG,
  PNG, GIF, BMP, WebP). Archives use `archive/zip`, `archive/tar`, `compress/gzip`,
  `bodgit/sevenzip` and `nwaples/rardecode` (all pure Go, so the server stays one static
  binary). Nothing is shelled out to, and nothing is extracted to disk.
- **Everything is bounded:**
  - Images over 40 megapixels, or over 160 MB once decoded, are refused *before*
    decoding (`image.DecodeConfig`), so a tiny file that claims 60000×60000 pixels cannot
    exhaust memory. The memory limit counts what Go's decoders allocate per pixel for the
    file's colour model: 16-bit PNGs take 8 bytes per pixel and are limited to 20
    megapixels (until the security review of 2026-11-05 only pixels were counted, so a
    36-megapixel 16-bit PNG took 288 MB). Decoder panics are recovered.
  - *2026-11-12:* phones now take 108-megapixel photos. A JPEG up to 120 megapixels (400 MB decoded) is
    decoded too, but only one at a time and only on a machine with at least 2 GB of memory
    (`/proc/meminfo`); other formats, and smaller machines, keep the limit above.
  - *2026-12-19:* progressive JPEGs (`SOF2`) hold DCT coefficient buffers (`[64]int32` per 8×8 block per
    component) alongside the decoded image (15 B/px for 4:4:4, 7.5 B/px for 4:2:0, 5 B/px for grayscale,
    24 B/px for CMYK), Go 1.27 flex-mode subsampling allocates 4:4:4 (3 B/px), and RGB/CMYK JPEGs
    (including non-JFIF Adobe `APP14` transform 0 and `'R','G','B'` component IDs) allocate a 4 B/px
    conversion buffer alongside them. Pixel limits are checked before inspecting JPEG headers (capped at
    4 MiB before `SOS` and watching `ctx`), post-`SOS` `APP0`/`APP14` markers are refused when they could
    push a 3-component JPEG over the memory limit, and waiting for the big-photo lane stops when the
    request context ends.
  - Concurrency: `KEPT_PREVIEW_WORKERS` (default min(2, CPUs); since 2026-11-07 half the CPUs, 2 to 4: two at a time made a grid of new photos fill slowly) slots shared by
    thumbnails and archive reading. Requests wait for a slot and give up when the client
    disconnects. A slow download of a file from inside an archive does not hold a slot.
  - Archives: at most 10,000 listed entries. Zip central directories over 500,000
    records, and 7z headers over 16 MiB, are refused *before* the library loads them,
    because those libraries hold the whole directory in memory (a 1 GB zip of empty
    entries would otherwise need several GB). For zip the end record cannot be trusted
    for this: `archive/zip` reads directory headers until it meets something else,
    compares only the low 16 bits of the declared count and ignores the declared size.
    So the bytes it may read while loading the directory are capped as well (24 MiB,
    at most ~550,000 entries or ~130 MB); the cap is lifted for reading entries. (Found in
    the security review of 2026-11-05: an end record claiming 10 entries and 100 bytes
    loaded 65,546.) tar.gz reads at most 2 GiB of
    *decompressed* data while listing or searching (the budget sits after gzip, since a
    bomb is tiny going in). Listing has a 10 s deadline, and finding an entry for download
    has a 2 min deadline (7z and RAR included). Both limits are lifted once the entry is
    found: streaming it is paced by the client and bounded by its declared size, at most
    4 GiB. The RAR dictionary is limited to 64 MiB (the library defaults to 4 GB).
  - Text: the first 1 MiB, only if it is valid UTF-8 without NUL bytes.
- **Output is inert.** Thumbnails are re-encoded JPEGs. Text and archive entries are sent as
  `text/plain` or `application/octet-stream` with `nosniff` and a `sandbox` CSP, and the
  web app shows text with `textContent`, never as HTML. The in-browser viewer only embeds
  image, audio, video and PDF types the browser handles natively.
- **Videos and PDFs** get thumbnails from the owner's browser, which already has the
  decoders, so the server gains none. When the web app shows such a file without a
  thumbnail, it takes a frame (`<video>` and a canvas) or draws the first page (pdf.js, in
  a worker, loaded only when needed; the CSP is unchanged) and sends a JPEG with
  `PUT /nodes/{id}/thumbnail`. That picture is untrusted: only JPEG, at most 2 MiB and
  2048 pixels, for the owner's own video or PDF, for the revision it shows; it is decoded
  and encoded again, so only pixels are kept. This never runs for visitors of share links,
  whose viewing counts as a download. A link does show a picture the owner's browser
  already made, as it shows thumbnails of images. A type the browser cannot play simply
  keeps its icon, and that is remembered per browser.
- **Inside archives,** pictures, videos and music can be shown without unpacking anything:
  the entry is streamed to the browser with the same limits as a download. Types are
  taken from a short fixed list by extension (`inlineEntryTypes`); everything else, HTML
  and SVG included, stays an attachment whatever is asked for, and the sandbox CSP stays.
  Video in an archive cannot be seeked (there is no random access into it).
- **Listings** of the last 64 archives stay in memory, by file and revision, so a slow
  archive is slow once. RAR contents are skipped with Seek: the deadline wrapper hid it
  until 2026-11-06, so listing read the whole file (25 s for 1.5 GB). A *solid* RAR
  really has to be read through; only the cache helps there.
- **Thumbnails** are cached under `.kept/thumbs/<node id>-<revision>-<size>.jpg`. A change
  to the file changes its revision, so stale thumbnails are never served; the hourly
  maintenance pass deletes thumbnails of changed or removed files. The web app asks with
  `?v=<revision>`, which lets browsers cache them for a year.
- EXIF orientation is applied, so photos from phones are upright.

## Not covered yet

- HEIC/HEIF, AVIF, RAW and PDF thumbnails, and video posters: they need libraries or
  ffmpeg. They are planned as an *optional* component run in a separate, locked-down
  container, not in the main process. These files show an icon and can be downloaded.
- Video that the browser cannot play (HEVC, MKV...). Browsers play what they support
  with seeking. Transcoding to HLS belongs to the same optional component.
- Encrypted archives are reported as such; passwords are not supported.
- A 7z whose header is itself compressed can expand in memory beyond its 16 MiB
  compressed size while the library decodes it. The deadline bounds the time, not the
  memory. Fixing this needs a change in the library.
- Solid RAR and 7z archives are decompressed up to the wanted entry. The deadlines
  bound this, so a hostile archive can use one worker's CPU for at most 10 s (listing)
  or 2 min (download).

## Moving through media in an archive (2026-11-06)

A file in an archive is a stream, so a player could start a film but not move through it. The
entry endpoint now answers a single `Range` for signed-in users. A compressed file has no way to
jump, so reaching a position means unpacking everything before it, and nothing is written to disk.
That unpacking takes a preview worker slot and stops when the client drops the request. The cost
grows with the position: seeking near the end of a large film takes as long as unpacking it.

Share links do not offer ranges. Each of their requests counts as a download (ADR 0007), so moving
through a film would use the link up, and a free range would be a way around the limit.

## PDFs on phones (2026-11-06)

A phone's browser cannot show a PDF inside a page and mostly downloads it when told to open it,
so a link to "open it on its own page" was no answer. On touch screens, and for everything in the
vault, `PdfView` draws the pages with pdf.js, which was already here for thumbnails. Only pages near
the screen are kept as pictures, because a long document would not fit in a phone's memory.
Computers keep the browser's own reader. The fonts a file does not embed and the character maps
are copied from the pinned package at build time and served from `/pdfjs/`. They add about 3 MB.

## Later (2026-11-07): taking things out of a zip

Two things were wanted: getting one item out of a zip without downloading all of it, and unpacking a zip
on the server. The first was there (the archive entry endpoint answers as an attachment); the apps now offer it.

Unpacking (`POST /nodes/{id}/extract`, zip only, owner only) treats the zip as hostile:

- **Zip bombs and lying headers.** The total the zip states is checked against the free space and the quota
  before anything is written. While unpacking, each file is read through a limit one byte above what the zip
  says it holds; more than that, or a size or checksum Go's reader rejects, stops the whole thing.
- **Paths.** A name that is absolute, has a Windows drive, or contains `..` refuses the whole zip, rather than
  being quietly flattened. Backslashes count as folders. Names go through the same cleaning as uploads.
- **Links and devices** are left out: a link could point anywhere on the server.
- **Too many items** (over 20 000) are refused: cheap to send, costly to unpack.
- **Nothing is overwritten.** It goes into a new folder beside the zip, named after it, "name (2)" if taken.
  If anything fails, that folder goes to the trash, so nothing half unpacked is left behind.
- Password-protected zips are refused with a message, for now. RAR, 7z and tar are not unpacked: listing
  and previews stay as they were.

Tests: each refusal, a lying size (10 bytes stated, a megabyte inside), quota, links, another user. Mutants: 7
of 8 caught; the one left (our own size check) is backed by Go's reader, which rejects the same file.

*The list of what is in an archive has an upper size in memory, and a film without a picture is tried once in six hours, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
