# Undoing mistakes

## The trash

What you delete goes to the **Trash** and stays there for 30 days. Bring it back with **Restore**. Deleting over
[WebDAV](/use/webdav) goes there too. Only the [vault](/use/vault) has no trash.

## Old versions

When a file is replaced, the old one is kept. Right-click the file and choose **Version history…** to look at an
earlier one, download it or restore it. Versions are kept for 90 days, and the three newest of each file for as long as the file exists.

Your administrator can change [how long](/run/settings) both are kept.

## Rewind

**Rewind** shows your files as they were at a moment you choose. It is in the menu on the left; in the app it is in **Settings**.
For one folder, open the folder's ⋮ menu and choose **Go back to a date…**: the calendar then marks the days something changed in that folder.

<Shot name="rewind" alt="My files as they were on an earlier evening" />

Open a folder there, look at files as they were, and bring back one of them. Or press **Make it as it was then** for the whole
folder. It tells you first what would change, and it can itself be undone: what it replaces is kept as a version, and
what is newer goes to the trash.

This is the way back when a program has changed or encrypted thousands of files.

It cannot do everything:

- Files changed directly on the server's disk have no versions. They are listed and left alone.
- Moved and renamed files stay where they are now.
- It goes back only as far as the versions and the trash do.
- Taking all of *My files* back leaves the vault and any added disks alone. Take a disk, or a folder on it, back on its own.

::: warning Not a backup
All of this is on the same disk as your files. For a broken disk or a stolen server you need a [backup](/run/backups).
:::

## When many files change at once

If a program changes or deletes many files in a short time, KeptBox says so at the top of every page and in the app. A program here
is the desktop client on a computer, something connected over WebDAV, a public link, a member of a shared folder, or something that
works on the disk itself. What you do yourself in the browser or the app is not counted.

- **That was me** puts the warning away.
- **Bring them back** first says how many files would come back, then does it. Only the files the warning speaks of are touched.

If it was not you, stop what did it first: turn that computer off, or sign it out under *Settings → Devices*.
