# ADR 0057: Faces chosen by memory at the setup, hidden files out of the lists, and Immich's people

Status: accepted · 2026-12-09. Changes ADR 0056 (faces off), ADR 0055 (Immich) and the hidden files of plan 66.

## Context

Three things were missing:

- A new install should ask how to find faces on its setup screen, with a default that fits the server's memory.
- Hidden files were hidden only inside folders. Added to KeptBox and the kinds' lists should hide them too; search is the
  exception, and finds everything.
- From Immich the albums came; the people named there did not.

## Decision

- **Faces at the setup.** After the first account is made, one more step asks how to find faces: off, Light or ArcFace. Each
  says what it takes, and the one for this machine is chosen already: **off under 3 GB, Light under 8 GB, ArcFace from 8 GB**. The
  memory is what Linux reports (`MemTotal`), or a container's limit (cgroup v2 `memory.max`, v1 `memory.limit_in_bytes`) when that
  is less. The limits leave a margin: a "4 GB" board reports a little under 4 GB, and an "8 GB" machine a little under 8.
  The admin page marks the same one "Recommended for this server" and says the memory. A server set up before keeps `light` when
  nothing was chosen: changing that unasked would read every photo again.
- **Hidden in the lists too.** `GET /files` takes `no_hidden=1`. It leaves out files whose names begin with a dot, and every file
  in a folder that has such a name or is inside one, however deep. The web and the app send it unless "Show hidden files" is
  checked. This covers the kinds, Photos, Added to KeptBox, the map and adding to an album. Search finds everything as before.
  The storage clean-up lists hidden files too, since they take room.
- **Immich's people.** The import asks for each asset's people (`withPeople`). For each photo with someone named and not hidden in
  Immich, it asks `GET /api/faces?id=` where each face is, and keeps the names with their places (`face_hints`, migration 0042).
  When the photo is read for faces, or at once when it was read already, a face takes the name whose place it is in. The middle of
  each box must be inside the other, because two programs draw a face's box a little differently.
  - A face whose person here has a name keeps that name.
  - Someone here who has the name already takes the face, so one person in Immich is one person here.
  - Otherwise the face's new person gets the name.
  - A key that may not read faces (no `face.read`) still brings the names, without places. Then a name goes to a photo only when the
    photo has one face and one name.
  - Named people show in People even with fewer than three faces, because someone named in Immich may be in one photo only.
  - Faces that are off keep the names waiting until faces are turned on.

## Consequences

- One extra request per photo with a named person in it, only for those photos.
- The names wait for the faces found here: Immich's own faces and groups are not copied. Where KeptBox does not find a face
  that Immich did, that name stays unused. Where Immich named someone wrongly, the face here goes to the wrong name; it can be
  taken out as any other.
- Tested with a fake Immich written to its API (v1.1xx to 4.0), not a real one. The orientation of the boxes is the oriented
  picture on both sides (Immich's preview, OpenCV's `imread`), which no test shows.
