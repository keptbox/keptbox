# ADR 0121: File icons with letters or with symbols, to choose

- Status: accepted
- Date: 2026-12-29

## Context

Files are pages in the colour of their type with a few letters on them (XLS, PPT, ZIP), since 2026-12-21. A symbol (a table, a screen, a box) is easier to make out
in a small list and needs no knowledge of file endings. But people know their files by the icons they have, and a new look for everybody would be a change nobody asked for.

## Decision

- The look is a choice beside the folders' icons: *Settings → Appearance* in the web app, *Style* in the Android app. **Letters** stays what everybody has until they
  choose **Symbols**. As the other choices of looks, it is kept per browser and per phone.
- Page and colour are the same in both. Only what is on the page changes.
- A PDF keeps its letters with the symbols too: they are what everybody knows it by. A file of an unknown type is an empty page in both.
- An APK is a type of its own (`android`) with a robot's head, drawn by us. With letters it looks as before. Programs for computers (exe, msi, AppImage) have a
  window, packages (dmg, deb, rpm) a box, plain text a notepad, so that it is not taken for a Word document.
- The other symbols are Lucide's, which both apps have already. The tables are in `FileIcon.svelte`, `file-signs.ts` and `file_badge.dart`; `file_badge_test.dart` fails when they differ.
- A film without a picture had two play signs in a list, its icon's own and the mark for pictures. The mark lies on a picture only.

## Consequences

- A new type needs a colour, letters and a symbol, in both tables.
- The app takes its symbols from a weight of Lucide's font that nothing else uses, so that a build keeps only those few.
- Nothing is loaded for an icon, and a long list draws only what is near the screen. On the web a symbol is one path, not Lucide's component: in a folder of 5,000
  files the component made scrolling a list cost about a third more, and the path costs what the letters cost (measured in the browser, 2026-12-29). On a phone it was
  not measured.
