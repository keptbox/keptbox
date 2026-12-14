# ADR 0056: Finding faces can be off, and its helper rests

Status: accepted · 2026-12-09. Changes ADR 0039 (faces) and the choice of K1716.

## Context

Finding faces must not be a must: one may choose not to have it, and is told that it takes more memory.
And with it on, the server used about a gigabyte more than its ~60 MB, also when no new photo came for days: the helper can end
then, and be started again when one does.

Measured with the server's own Python and OpenCV 4.14 on real photos, the helper takes about 0.1 GB once started and 0.4 to 0.5 GB
while it reads photos with Light (SFace); 0.8 GB started and 1.1 to 1.2 GB reading with ArcFace. Until now it stayed up, holding
that, from its first photo until the server stopped.

## Decision

- **A third choice, `off`**, beside `light` and `arcface`, in the same server setting. Off, no model is fetched, no helper started,
  and People answers none with `off: true`, on the web and in the app saying "Faces are not looked for on this server" rather than
  "no people yet". The faces found before and the names given are kept, not deleted: turned on again with the model they were
  found with, nothing is read again. `light` stays the default; a server never asked keeps doing what it did.
- **Each choice says what it takes**: off none, Light about 0.5 GB and ArcFace about 1.2 GB while new photos are read, ArcFace
  174 MB to download.
- **The helper rests**: five minutes after the last photo it was asked about, it ends and its memory is free. The next photo starts it
  again (it was already started on demand, and after a failure); one photo after another keeps it up.

## Consequences

- With faces on, the memory is taken only while photos come in: after an import or a phone's backup for a while, then given back.
- Starting the helper takes a few seconds (OpenCV and the model load), once per rest: nothing anyone waits for, it is the background.
- The loop's skipping of `off` has no test of its own (it is in `cmd/kept`, which starts real processes); the choice, the answer of
  People and the resting helper do.

**Later (ADR 0057):** a new server asks at its setup, with the choice for its memory made already (off under 3 GB, Light under
8 GB, ArcFace from 8 GB); the admin page marks that one.
