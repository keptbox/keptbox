# Undoing mistakes

## The trash

What you delete goes to the **Trash** and stays there for 30 days. Bring it back with **Restore**. Deleting over
[WebDAV](/use/webdav) goes there too. Only the [vault](/use/vault) has no trash.

## Old versions

When a file is replaced, the old one is kept. Right-click the file and choose **Version history…** to look at an
earlier one, download it or restore it. Versions are kept for 90 days, and the three newest of each file for as long as the file exists.

Your administrator can change [how long](/run/settings) both are kept.

## Rewind

**Rewind** shows your files as they were at a moment you choose.

<Shot name="rewind" alt="My files as they were on an earlier evening" />

Open a folder there, look at files as they were, and bring back one of them. Or press **Make it as it was then** for the whole
folder. It tells you first what would change, and it can itself be undone: what it replaces is kept as a version, and
what is newer goes to the trash.

This is the way back when a program has changed or encrypted thousands of files.

It cannot do everything:

- Files changed directly on the server's disk have no versions. They are listed and left alone.
- Moved and renamed files stay where they are now.
- It goes back only as far as the versions and the trash do.

::: warning Not a backup
All of this is on the same disk as your files. For a broken disk or a stolen server you need a [backup](/run/backups).
:::
