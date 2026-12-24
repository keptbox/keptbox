# ADR 0014: Attached disks are read-only

Status: accepted · 2026-11-06

## Context

People want to reach other disks through KeptBox, such as `/mnt/d` on WSL. All of a
user's files live in `files/<username>/`, with the trash, versions and uploads in `.kept/`
on the same file system. Renames are instant and atomic because of that.

A second disk breaks that assumption everywhere at once. A move, a trash or an upload
across file systems becomes a copy, inside the single write lock, for as long as the copy
takes. Folders cannot be moved at all yet (`moveAcross`). And a disk can vanish: an
unmounted disk leaves an empty folder that looks as if all its files had been deleted.

## Decision

- **A disk is a folder elsewhere on the server, attached to one account:**
  `KEPT_DISKS=alice:Photos=/mnt/d/Photos;bob:Backup=/mnt/e`. It appears as a top-level
  folder. Besides this setting, an administrator can attach one in the web app: see "Attaching
  in the web app" below.
- **Read-only.** Browsing, previews, downloads, search and share links work. Every change
  is refused (`ErrReadOnlyDisk`, 403 `read_only_disk`) in `safefs.go`, where all writes
  below `files/` already pass, and uploads are refused before the file is sent. KeptBox
  has no trash, versions or backup for those files, so the safest rule is that it never
  touches them. That also removes the cross-disk problems above.
- **Paths:** an attached disk keeps a path below `files/<username>/<name>`. Only
  `inUserRoot` translates it, opening an `os.Root` at the disk. So the symbolic link rules
  of ADR 0004 apply unchanged inside it.
- **An unmounted disk changes nothing.** If the folder is missing or empty, the scanner skips
  it and logs why: nodes, share links and identities stay, and come back with the disk.
  Opening a file meanwhile fails. Consequence: a disk that really is empty is shown as it
  was last seen.
- **Quota:** files on a disk do not count; they do not use KeptBox's storage.
- **A real folder of the same name wins,** and the disk is then not attached (logged), so
  attaching cannot hide files. A disk may not contain, or be inside, the data folder.
- Deleting an account leaves its disks alone.
- Over WebDAV a disk is a folder too. Changes are refused before anything is sent, with 403.
- Each disk has its own entry in the sidebar, with its free space, or "Not connected". Two
  disks are deliberately not merged into one view: names would clash, and a disk going
  away would look like half a folder vanishing. Search and the type pages already span all.

## Not yet

- **Writing to attached disks.** It needs a trash and upload area on each disk, moving folders
  across disks, free space per disk, and copies outside the write lock. To be decided
  with the owner, who may prefer it.
- Instant updates: the watcher covers `files/` only, so disks change on the periodic scan. (Watched since [ADR 0096](0096-watching-instead-of-looking.md).)
- A disk's first scan hashes every file in the background, which is slow on a large disk.
- An inode on one disk can equal a lost inode on another, which the scanner would take for
  a move. It changes only the database, and needs a file to vanish in the same scan.

## Tested

Go tests with a temporary folder as the disk: reading; every change refused with the disk
byte for byte the same; a disk that goes empty or missing and comes back with the same
identities; quota; links on the disk; deleting the account; the real-folder rule; another
user. Each guard was broken once to prove its test, with one exception: without the
scanner's skip of an unmounted disk the test still passes, because the removal step checks
again and finds no proof that the disk is gone. So that case has two guards. Not tried on
real WSL `/mnt/d` (a 9P file system) or a real unmount.

## Attaching in the web app (2026-11-06)

This ADR first said no: an administrator's session must not read everything the server can. The
owner decided that a console is too much to ask, and that was the wrong trade. The danger stays real,
so the choice is limited instead of refused:

- **Allowed roots.** (ADR 0054 adds the home folder, with rules of its own.) A folder can only be chosen below `KEPT_DISK_ROOTS`, by default `/mnt`, `/media`,
  `/run/media` and `/srv`, where disks are mounted. Only whoever runs the server can change that. So
  `/etc`, home folders and the data folder are out of reach, also through `..` or a symbolic link:
  paths are compared after following links, and links leading out are not even listed.
- **The password again**, for each change, limited like sign-ins. A session left open or stolen
  is not enough. An account with passkeys only has no password to ask, and is not asked.
- **Still read-only**, and a disk can neither hold the data folder nor be inside it.

Taking a disk away changes nothing on it. The same applies to backup folders. A backup place in use
cannot be removed, and neither can what is in the server's settings.

Tested: every way out above, as an API test. Breaking each check once made a test fail: the root check,
following links, the data folder, the listing, links in the listing, the password, the rclone remote,
and a place in use. Not tried on a real `/mnt/d` of WSL.
