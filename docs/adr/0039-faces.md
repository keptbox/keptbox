# ADR 0039: Faces in photos

Status: accepted · 2026-11-21 (K1711)

## Context

Wanted: the people in one's photos found and grouped, named, and a person's
photos one tap away. That takes two models: one that finds faces in a picture, one that turns a face into numbers
that are close for the same person. Go has no way to run them, and the server must stay one program that
works on a small box with nothing else installed.

Photo apps commonly run InsightFace's models in a Python service of their own. Their weights are for
non-commercial research only, which an AGPL project offered to offices cannot rely on by default.

## Decision

- **Models:** OpenCV Zoo's YuNet (finds faces, MIT, 230 KB) and SFace (128 numbers a face, Apache 2.0,
  38 MB). Fetched once from the OpenCV Zoo repository on first use, checked against a SHA-256 written
  here in the code, kept in the data folder (`.kept/models`).
- **Where they run:** an optional helper, as ffmpeg is for videos (ADR 0038): `python3` with OpenCV
  (4.5.4 or newer: `apt install python3-opencv`; not in the Docker image yet, where it would add about
  150 MB: a variant of the image later). The server writes the helper script
  (embedded in it) next to the models, starts it once, and talks to it a line at a time: a picture's path
  in, each face's box, score and numbers out. Without Python and OpenCV the feature is absent: no tab, no
  scanning, nothing else changes. `KEPT_FACES=off` turns it off on a server that has them.
- **What it reads:** the server's own 2048-pixel preview of each photo (ADR 0032), never the original:
  turned upright already, HEIC read already, and of a known size. One's own photos only, not those of a
  shared folder nor the vault's (the server cannot see those).
- **Scanning:** in the background, a photo at a time, after the previews are made, slowly enough not to
  be felt. Each photo is marked scanned at its revision, faces or none, so it is not read twice; a new
  revision is read again.
- **Grouping:** each owner's faces apart. Among the few people whose average is nearest, a new face joins
  the one with a face of their own closest to it, when that cosine similarity is at least 0.42 (SFace's
  own threshold is 0.363; stricter, as a wrong grouping is worse than a person split in two, which the
  owner can merge) and the face is like the person as a whole too (0.30): an average alone drifts into an
  "average face" that draws everyone in, and nearest faces alone chain A to B to C. Otherwise it starts a
  person of its own. A person shows once they have three faces, as other photo apps do, so that strangers in the
  background do not fill the list.
- **Faces smaller than 80 pixels in the 2048 preview are left out.** Measured on a crowd photo: at 40 to
  60 pixels 54 of 946 pairs of different people were as close as one person; at 80 and more, none (the
  closest 0.33).
- **What one does:** name a person, merge two, take a wrong photo out of a person, hide a person. Names
  are the owner's alone.
- **Where it shows:** on Albums, as a card among the albums with four faces in circles (the owner's
  wish); behind it the people with their names, and a person's photos as Photos shows them: by day, with
  the rail, chosen by dragging. Web and app alike.

## Later: OpenCV 4.6 (K1715, 2026-11-21)

The first build fetched YuNet's 2023 model, which needs OpenCV 4.8. Debian 12 and Ubuntu 24.04 install
4.6 (`apt install python3-opencv`), where it fails on every photo; each was then marked as read with no
faces, silently. Measured in a Debian 12 container: the 2023 model fails on 4.6 even with the picture
padded to multiples of 32; the 2022 model runs on 4.6 and fails on 5.1. So:

- The detector is chosen by OpenCV's version: the 2022 model before 4.8, the 2023 one from 4.8. Every
  model is fetched from a fixed commit of OpenCV Zoo and checked by its SHA-256.
- The helper tries the detector once on a blank picture before saying ready. An OpenCV that cannot run
  the models is said in the log with its reason, and no photo is marked.
- The models in use are remembered; with other ones, the photos read without a face are read again.
  Faces already found stay, names and all.
- With the 2022 model the landmarks are rougher, and SFace's numbers for different people come closer
  (on 4.6: two people at 0.42, the same person at 0.47 and above). A face then joins someone at 0.46,
  not 0.42. The log suggests a newer OpenCV from pip in a venv, given with `KEPT_FACES_PYTHON`; measured
  on Debian 12: OpenCV 5.1, the 2023 model, the same 7 faces as on this machine.

## Later: ArcFace as a choice (K1716, K1723, 2026-11-22)

There is a more accurate recognizer beside the light one, for whoever wants it: InsightFace's
ArcFace (buffalo_l, w600k_r50). Its weights are for non-commercial research only, so it is a choice, never
the default. The admin page tells what each does well and what it costs; the
licence is told here. KeptBox has no commercial licence, only optional donations; an office set up
for a fee should keep the light one.

- The administrator chooses on the admin page: light (SFace) or more accurate (ArcFace). Fetched once from
  InsightFace's own buffalo_l package of its v0.7 release (289 MB), checked by SHA-256, and the model taken
  out of it and checked as itself (174 MB). OpenCV runs it alone, also 4.6: YuNet's five points turn the
  face into InsightFace's 112 by 112, ArcFace gives 512 numbers.
- Measured on the test photos: the same person 0.82 and up, different people 0.20 at most on OpenCV 5.1
  (SFace: 0.67 and 0.33); on 4.6 with the older detector 0.75 and 0.25. A face joins someone at 0.50, a
  distance of 0.5 as is usual with it.
- Another recognizer cannot compare with the old numbers: every photo is read again, and a name given goes
  to the new person found in the same place of the same photo (boxes overlapping by half); the old people
  go as their faces do. Until a photo is read again, faces are compared only with numbers of their size.
- What an earlier build stored for this choice under another word reads as ArcFace.

## Not yet

- Searching by a name in the search box.
- People in shared albums: an album's members do not see the owner's names.
- Re-grouping everything with another threshold.

## Tested

- The helper's protocol with a fake helper: faces answered, a helper that hangs or dies started again,
  models fetched and checked against their sums, `KEPT_FACES=off` (`server/internal/faces`).
- Grouping: the same person joins, a stranger starts a person, a person shows at three faces, merge, a
  photo taken out, a new revision read again, only one's own photos (`drive/faces_test.go`; the threshold
  and the guard broken on purpose once and seen to fail).
- Through the API, and a server without the helper answering `available: false`.
- Once by hand with the real models on this machine (OpenCV 5.1 in a venv): a crowd photo and an
  example, 44 faces found, seven people of three faces each, as they are.
- App: the People card, the people, a person named and a photo taken out (widget tests); web: the same
  with the server's answers given (e2e), as the test server has no helper.
- Not tested: a real phone, and a big library's scanning time on a small server.

## Later: one person once in a photo, and what a switch keeps (K1747)

After the owner's switch to ArcFace two faces of a group photo were put with one person, and the second
showed with the first's name. A face is now matched the surest first, and one whose person is already in
the photo goes to the next nearest or starts someone new; a name carried over by place is given to one
person of a photo only. A switch of model keeps who was hidden as it keeps the names. Photos from before
with a person twice are read again once (server setting `faces_grouping`).

Since ADR 0056 finding faces can be turned off, and the helper ends after five minutes with nothing to read.
