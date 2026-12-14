# ADR 0041: The server fetches its own helpers

Status: accepted · 2026-11-22 (K1717)

## Context

Pictures of videos and PDFs need ffmpeg and a PDF renderer (ADR 0038); faces need Python with OpenCV
(ADR 0039). Until now they came from the system: `apt install ffmpeg poppler-utils python3-opencv`. Whoever
runs KeptBox the simplest way, the `kept` program and a start script, should have nothing else to do:
no sudo, no packages. And what the system gives is not always enough: Debian 12 and Ubuntu 24.04 install
OpenCV 4.6, which runs only the older face finder (K1715).

## Decision

- **On Linux on x86-64, the server fetches what is missing, once, into its data folder**
  (`.kept/helpers`): python-build-standalone's CPython 3.12, and from PyPI OpenCV (headless), numpy,
  pypdfium2 (PDFium) and imageio-ffmpeg (a static ffmpeg 9). About 185 MB to fetch, 500 MB unpacked.
  Nothing is installed on the system and nothing needs root.
- **Each file is named in the code with its address and its SHA-256**: a release of
  python-build-standalone, and PyPI's files, which PyPI never lets change. A file that is not the one named
  is refused before anything of it is unpacked.
- **Unpacking writes only inside the folder**: no absolute name, no "..", no link pointing out or written
  through, no hard link or device, no file over another; a size limit per file. The new set is unpacked
  beside the old and takes its place only when complete.
- **Who uses what:** ffmpeg: the fetched one (a known, new version) over the system's. PDFs: pdftoppm where
  installed, else PDFium through the fetched Python (`pdfpage.py`), with the same time limit and the picture
  decoded and encoded again as before. Faces: `KEPT_FACES_PYTHON` if set, else the fetched Python, else the
  system's.
- **When:** in the background at the start; the server serves at once. Faces start after the first try,
  with the fetched Python when it worked, else the system's. Without the network it tries again every
  hour. Pictures of videos and PDFs that came before are made when they are first looked at.
- **Off:** `KEPT_HELPERS=off`. The Docker image (Alpine, musl, where these glibc builds do not run) has
  Alpine's own ffmpeg, poppler and OpenCV 4.11 and sets it off. The browser tests set it off.

## Not

- Other machines (ARM, macOS, Windows) for now: they use what the system has, as before.
- Updating the set by itself: a new set comes with a new KeptBox, named in its code.

## Tested

Adversarial unpacking tests (".." and absolute names, links out, absolute links, writing through a link,
over a link, hard links, devices; a file that is not the one named), each guard mutation-checked; the
real set unpacked and run (OpenCV 4.14, ffmpeg 9.0.2, a PDF page drawn); in a bare Debian 12 container
with no Python at all: faces (7, as on this machine), a PDF page, ffmpeg. Alpine 3.22's OpenCV 4.11 with
the real helper: 7 faces.
