# ADR 0070: Many files changed at once

Date: 2026-12-22

## Context

The owner chose this from a report on what good file services do: a warning when many files change or go in a short time. That is what
malware on a computer that syncs does, or a script gone wrong, or a member of a shared folder. KeptBox keeps earlier versions and a
trash, so the files are there; but nobody was told, and versions and trash are kept for a limited time only.

## Decision

**Counted is what does not come from the person's own hand.** Each line of the change log says through what it came: the desktop client,
WebDAV, a public link, a member of a shared folder, or the scan that finds files changed on the disk. What one does in the web or the app
is not counted: one sees it happen, and Undo is beside it. New files are never counted: they harm nothing.

**A warning is 200 files within an hour**, or fewer, at least 50, when that is three in ten of all one has. A folder that goes counts as the
files in it; the same file several times counts once; what is back from the trash, or was put right by hand, not at all. It looks at the last
seven days and is worked out when asked for, from the log. There is nothing to keep up to date and nothing to go wrong in the background.

**KeptBox stops nothing and brings nothing back by itself.** It says so on every page of the web and on the app's Home, and once in a
notification when the app's background check meets it. The person says it was them, or presses Bring them back, which first says what it
would do.

**Bring them back touches the files the warning speaks of and nothing else.** Rewind to a moment would also put away what came since, such
as new photos. A file changed by hand since is left alone. Which version was there before is told by the revision, not by a clock. What the
files hold now stays as a version, so this too can be undone.

## Not done

- A program that says it is a browser is taken for the person. The desktop client says its name; malware on a computer goes through it.
- What is deleted on the disk itself is gone: the warning counts it, and cannot bring it back. Files changed there have no earlier version.
- No mail is sent. A phone whose app has no backup on does not look in the background; it is told when the app is opened.
