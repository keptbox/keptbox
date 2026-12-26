# ADR 0110: What a folder of the phone sends, when, and what stays

Status: accepted · 2026-12-26. For 0.10.5. Goes on from ADR 0073 (folders left out) and ADR 0031 (what starts a backup).

## Context

A folder of the phone could leave out hidden files, endings and what is older than a day. "Download, but not Download/Telegram" was not possible. A folder had one time.
Nobody could see before a run what it would do, and a folder whose copy on the server was in doubt could only be removed and added again.

## Decision

**What stays is said by the folder, in one place** (`WatchedFolder.why`): sub-folders, words in the name, size, endings, hidden files, date. It answers with the reason, not only with yes or
no. The backup and the look before it both ask it, through one function (`sortOut`), so the page cannot promise what the run does not do.

- A sub-folder is left out by its path, with all below it. A new sub-folder goes, until somebody says no: a backup that silently leaves out what is new is the worse mistake.
- What is on the server already stays there, whatever is left out later. Leaving out never deletes.
- Sub-folders are read one level at a time, when they are opened: a folder of thousands of files takes minutes to list whole.

**A new folder waits until its page is left**, a quarter of an hour at most. It used to go the moment it was added, so all of it was on the server before anybody could say what stays (seen on the emulator).

**A setting is written into the folder as it is stored now**, never into the one a page read earlier. The background run writes to the same place, and a page took away what the run had just noted.

**A look before it starts** reads the phone's list and what was written down as sent. It writes nothing on either side. It cannot know what a server has that this phone never
sent (after a reinstall), and says so instead of guessing.

**Several times for one folder.** It is due when any of them is. The first time stays where it was in the settings, so an older app still reads it.

**Comparing from the start** keeps what was written down and doubts it: every file is looked for on the server by name, size and date, or by what is in it, and goes if it is not there. It is a mark on the
folder that goes when a run went to its end, so a run cut off does not count.

**Removing from the phone after sending** is off, and chosen for each folder with the age a file must have. A file goes only if, at that moment,
the file at its place on the server holds the very bytes that the phone has just read (ADR 0085: *same*; *edited* is not enough here, nobody is asked). Not for a folder in the
vault: the server cannot read those. Android asks for the right to delete in that folder, once.

After that the server may hold the only copy, and a recorder begins again at "Recording 1". So in a folder that files ever left, a new file never takes the place of another there: it goes beside it, with a
number. That mark is for good. It is also written down apart from the folder's settings, outlives removing the folder, and comes back from the server after a reinstall. What is noted as sent is
forgotten *before* the file is deleted: cut off in between, it is only looked for once more.

**The folders' settings are kept on the server**, for each phone (`/me/phones`, at most 20). A new phone offers them. Where a folder goes in the vault is not said to the server. Signing out does not delete them. Nothing the server answers here can stop a backup. Android lets no app into a folder by itself, so each has to be opened once by the person, at the place where it was.

**The button in the quick settings** is there since 0.10.0, and nobody knew. The app now offers to put it there (Android 13 and up).

## Not done

Folders that go both ways: apart, later. Patterns such as regular expressions: they fill the page and hardly anybody uses them.
