# ADR 0078: Markdown notes as Obsidian writes them

2026-12-23

## Context

A folder of notes made in Obsidian is a folder of `.md` files, and KeptBox keeps it like any other. Opened here they were plain Markdown: a
link to another note, a callout, a picture put in with `![[…]]` and the properties at the top came out as signs.

## Decision

The app and the web read Markdown with a parser of their own, one in Dart and one in TypeScript, and draw it with their own parts. No HTML is
ever made from a note, so nothing in one can run, and HTML inside a note is shown as the text it is. The two parsers read the same things, and
their tests hold the same notes side by side: headings, lists and task lists, tables, quotes and callouts (which fold), code with its language,
highlights, tags, footnotes, properties, links and `[[…]]` links.

A `[[…]]` link and an embedded picture are names, not addresses. The name is looked for among the files of whoever reads, first beside the
note, then anywhere, and only among what that person may open. What is not found is said, not guessed.

A picture with a web address is not fetched: opening a note must not tell another server that it was opened. The address stays there as a link.


## What this costs

A note is read, not edited, in this view; the text editor is where it is changed. Mathematics, diagrams, queries and what Obsidian's plugins
add are shown as they are written. Two parsers have to be kept alike, which the shared examples in the tests are for.
