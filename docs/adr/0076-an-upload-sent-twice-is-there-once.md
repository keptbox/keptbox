# ADR 0076: An upload sent twice is there once

2026-12-23

## Context

A program that is cut off while it sends a file sends it again. The server may still be finishing the first: it has
all the bytes and has not noticed yet that nobody waits for the answer. Both then ended as files, `a.txt` and
`a (2).txt`, with the same content. No look at the list beforehand helps, as the first may end after the second.

## Decision

An upload can be begun with `once` = `1`. When it ends and the folder has a file of that name with the same bytes,
it ends as that file and makes no other. This is decided where the file is put in place, one at a time, so it does
not matter which of the two ends last. Other bytes under the name still get a number, as before.

The sync program and the app say it for every upload that would otherwise be numbered. The web asks the person what to
do with a name that is taken, and somebody who asks for a copy gets one.

## What this costs

One column in `upload_sessions`. A file found under the name whose content was never read is read once, as before a
replacement. A server that does not know `once` ignores it and does as before.
