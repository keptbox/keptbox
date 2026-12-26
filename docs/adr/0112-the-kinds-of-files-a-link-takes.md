# ADR 0112: The kinds of files an upload link takes

- Status: accepted
- Date: 2026-12-26

## Context

An upload link is open to whoever has it. Someone who asks for a PDF may get an archive or a program. KeptBox never runs a
file, and gives it out as a download or shows it in a page that may do nothing. What reads files on the server are the
programs that make previews; fewer kinds of files are less for them to read. Most harm is done where the owner opens a
file, and a folder for homework fills with what does not belong there.

## Decision

- A link that takes uploads may name the **kinds** it takes: `media` (photos and videos), `audio`, `documents`, or endings such as
  `.pdf`, at most 30. None is every kind, as before. They are kept in `share_links.upload_types` and go with the uploads,
  as the limit of bytes does.
- The **name** is asked at the start, before anything is sent: its last ending counts. Marks that hide an ending are
  refused in every name already.
- The **content** is asked too, for a name is what the sender says. A file must begin as its kind does. A PDF begins with
  its mark at the first byte, though readers take one that begins later: such a file can be a program as well. A Word, Excel,
  OpenDocument, EPUB or iWork file is a zip, and must hold what such a file holds, or any archive could be called `.docx`.
  The same is asked of a zip under an old ending such as `.doc`.
- The **end** is asked as well. A zip is read from its end, so one with a line of a PDF or a whole photo before it begins as
  the one and opens as the other: a file that is no zip by its beginning and ends as one is refused. A PDF must have its mark
  `%%EOF` in its last 1024 bytes, as its readers ask. A zip attached inside a PDF or an old Word file is not its end, and is taken.
- Photos and videos stand for each other, because phones and messengers give them each other's endings. An old `.xls` may be a
  table of text or of a web page, as many programs write it. Of an ending KeptBox does not know, only a program is refused.
- What the sender's program **says** of the file, a type in the upload or in a header, is not looked at.
- The rules were held against more than 80,000 files of a Linux computer and a Mac, 1,960 PDFs among them. What was refused was
  not what its name says, or a rare form: UTF-32 text, a binary list of settings called `.xml`.
- It is asked when the first 4 KiB are there, before more is taken, so that nobody sends gigabytes for nothing, and **again as the file goes into
  the folder**, in the same transaction and with the rule as it is then: a rule made while a file was on its way counts.
- A refused file leaves nothing: its upload ends, and its room is free at once. The sender reads why. The page of the link
  says what it takes before one chooses.
- `documents` has no kind that carries macros (`.docm`, `.xlsm`), and `media` no SVG, which is a page that may hold a script.

## What it is not

It is no virus scanner. A true PDF may do harm in an old reader, and with enough care a file can be made that is of two kinds
in ways these rules do not see. The guide says so.

It is for links only. People with an account on the server add files by copying, moving, renaming, unpacking and WebDAV as
well, and are people the owner knows (the owner, 2026-12-26).
