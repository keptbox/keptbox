# ADR 0071: Text in photos

Status: accepted · 2026-12-22. Adds to ADR 0039 (faces, whose helper this uses) and to the search inside files.

## Context

A receipt, a label or a screenshot is looked for by what is written on it. Search read text files, documents and PDFs that contain text; a photo
was only its name. The text has to be read on the server: sending photos to somebody's service is out of the question. It has to read Turkish well
(ı, İ, ş, ğ), and must add no new program to install.

## Decision

**The models** are PaddlePaddle's own PP-OCRv5, the small ("mobile") ones: one finds lines of text, one reads lines written with Latin letters.
Apache 2.0, 13 MB in three files, each fetched once from a fixed revision and checked against a SHA-256 in the code.

**They run in the OpenCV the faces already use**, in a helper of the same kind: a small Python program, started when there is something to read and ended
five minutes after. A second engine (ONNX Runtime) would have been the usual way, and another 50 MB or more to fetch, to trust and to keep up to date.
OpenCV does not load the reading model as it is published, because its line width is open. So the helper changes the model in memory
while loading it: it writes in the width of the line at hand (rounded up to one of a few), and the three constants that depend on it. The file on the disk
stays the published one. That is about a hundred lines of our own; a new model version may need them looked at again.

**From the prepared preview**, never the original, as the faces do: turned upright, HEIC read, of a known size. At most 32 KB of text a photo.

**The text goes where the text of documents goes**, so the one search finds both, with the same rules about whose files one sees. The details of
a photo show it, with a button to copy. It is not shown on share links.

**Off until the administrator turns it on.** It costs memory and hours of work, which not everyone wants on a small box. Until then nothing is fetched
and nothing is started. Turned off again, no more is read; what was read is still found.

**Behind everything else.** Eight photos at a time, worked on side by side, each on one processor: up to eight, and one for every 512 MB of memory
that is free. One at a time on a small machine and during an import. And never at the same moment as the faces: the two helpers take turns. The helper runs at a low priority, so whoever uses the server goes first. It
pauses between photos only on a small machine and during an import, as the preparing of previews does. *Changed 2026-12-23:* it used to rest as long
as it had worked, on half the processors, and 1,379 photos took two hours on a four-core i5 that had nothing else to do. *Changed 2026-12-24:* it read one photo at a time with its lines side by side, and the finding of the lines, most of the
work in a photo without text, was left to OpenCV's own threads, which gain little there. A photo is marked
read at its revision, with text or without, and read again only when it changes. The vault and the locked folder are never read, and a photo moved
into the locked folder loses its text. An OpenCV that cannot run the models is told to the administrator
in words, and no photo is marked (ADR 0039 learned that the hard way).

## Measured

On the author's laptop, on synthetic pages and a receipt seen at an angle, in Turkish: nearly every word right, 0.5 to 3 seconds a photo, 300 to 350 MB.
Eight pictures with much text (271 lines), on four processor cores: 2.3 seconds a picture and as long a rest before 2026-12-23, 1.2 and no rest
since, with the same text letter for letter; 710 MB at most instead of 430.
On 2026-12-24, on four cores, before and after reading eight at a time, joining the models' fixed steps to the layer before them, and finer widths for
short lines: 39 photos without text, as most are, 234 and 137 ms each; the eight with much text, 1,234 and 873 ms, the text the same but for three
marks in 271 lines. It takes more memory for it: 1.0 to 1.5 GB with four at once, 2.3 GB with eight. Looking for text first on a smaller copy was
tried and not taken: letters 12 to 16 pixels high were lost.
The same answers from OpenCV 4.10 (Debian 13), 4.11 (the Docker image) and 4.14 (the one KeptBox fetches). 4.6 (Debian 12, Ubuntu 24.04) cannot run them.

## Known limits

- Latin letters only. PP-OCRv5 has models for Cyrillic, Arabic, Chinese and Japanese; choosing among them would come later.
- "₺" is read as another sign, and small, blurred or handwritten text is misread.
- Not tried: a real library of thousands of photos, and arm64.
- Scanned PDFs are not read, only pictures.
