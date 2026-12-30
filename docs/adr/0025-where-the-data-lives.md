# ADR 0025: Where the data lives, and what happens when the disk does not behave

Status: accepted · 2026-11-06

## Context

A home server is often a small system disk or memory card with a big disk beside it: a Raspberry
Pi with a 64 GB card and a 1 TB disk. `./data` on the card fills the card. Moving the data folder
to the big disk brings new ways to fail, and people should not be the first to find
them. So they were measured, on real file systems: the server's test suite with its temporary
folders on the disk, and scenarios against a running server. The disks were a USB stick with kernel
ntfs3, ntfs-3g, exFAT and FAT32, and NTFS images in a container.

What that showed:

- The file system matters less than expected. The database and drive tests pass on NTFS with both
  drivers. On exFAT and FAT32 the only failures are tests that need symbolic links, a case-only
  rename made outside KeptBox, and a timestamp finer than the disk keeps. `names.Clean` already
  refuses what Windows refuses, everywhere.
- What the disk does at the wrong moment matters more. With the disk gone under a running server,
  uploads went to the system disk, in the empty folder a mount leaves behind, and files answered
  404. On a disk filled to the last byte nobody could sign in, because signing in writes to the
  database, so nobody could make room. A disk that is not mounted at start gave an empty new server.

Nextcloud answers the unmounted disk with a marker file, `.ocdata`, and refuses to run without it.
Another photo app writes marker files into its folders and checks them at start. Both are there for the same
reason: an empty mount point must not look like a server whose files were deleted.

## Decision

- **One folder holds everything, and the disk is chosen for that folder.** A split between files
  and database would work (`moveAcross` copies between disks), but one folder is one thing to back
  up and one thing that is either there or not. It also takes the database off the memory card.
- **Ask only when nobody has said.** A new server on the default `./data`, on a machine with more than
  one real disk, asks on its first page. Whoever named the folder with `--data-dir` or
  `KEPT_DATA_DIR` has chosen, and so have Docker and the systemd unit. Choosing restarts the server
  there, in the same process. The question can name only a disk from the list, and closes with
  the first account.
- **A signpost keeps the start command.** `./data/location` names the real folder. Everything that
  opens the data follows it, so `kept backup` and the others cannot work on the old copy.
- **The database is the marker.** `.kept/db.sqlite` cannot be there by accident, and its folder can:
  requests left a `.kept` on the system disk in the measurements.
- **No data, no start.** With a signpost, a missing folder stops the start. Without one, a new data
  folder under `/mnt`, `/media` or `/run/media` that is on the system disk stops it too, unless
  `--new-data` says this is meant. A service manager simply tries again until the disk is there.
- **Every API request asks for the disk first**, with a stat and a statfs. A few seconds of caching
  was tried and let uploads through to the system disk. Nothing is written, so a card does not wear
  and a disk can spin down. Without the disk the answer is 503 `storage_offline`, also for files that
  would otherwise be 404. Maintenance waits. Everything comes back by itself with the disk.
- **A disk that comes back brings the server back.** A file handle does not survive the disk being
  pulled out, so with the disk right there everything would go on failing. The server looks every
  five seconds, also with nobody using it, and starts again by itself once the disk returns. An I/O
  error from the database on a disk that is there does the same, for a disk that went and came back
  between two looks.
- **Room to sign in.** A 64 MB file, `.kept/reserve`, is given up when under 32 MB is free, and set
  aside again with 1 GB free. Its bytes are random: zeros take no room on a compressing file system.
  A second, smaller piece is kept for longer (ADR 0135).
- **System errors get names:** full is 507, read-only and I/O errors are 503, too big for the file
  system is 413. A read-only disk at start explains the two usual causes.
- **The disk is tested, not looked up.** A report says the kernel's ntfs3 refuses shared memory, and
  that SQLite then accepts WAL and fails at the first write. It did not happen here, on a new kernel,
  but Raspberry Pi and WSL kernels are older. So `db.Open` writes through WAL once on the disk itself
  and falls back to a rollback journal, which is slower and just as safe. A list of file systems
  would be out of date.
- **What the tests cannot see is said.** FAT32 is advised against because of its 4 GB limit, network
  folders because the database cannot rely on their locks. NTFS and exFAT get a warning that they have
  no owners, exFAT also that it keeps no journal. `kept move` refuses the first two without
  `--force`. A running server only warns: it may be a setup that has worked for years.
- **Damage is found at start.** `quick_check` runs before anything else, and a damaged database
  stops the server with the path of the newest copy. Files are plain files and are not affected, but
  accounts, shares and versions live only in the database, so a copy is made every day and seven are
  kept. Before this there were copies only before upgrades.
- **`kept move <folder>` takes the data along.** It refuses to run beside a server, into a used folder
  or into itself. It checks the room first, folds the WAL into the database so that any disk can
  open it, copies with times intact because the scanner goes by them, then reads both sides and
  compares every byte. Only then does the signpost change. A failure leaves everything as it was. The
  old copy stays until `--remove-old`, which needs the new one in reach. `--found` is for a disk that
  came back under another path, which automounters do.
- **Several disks are the system's business.** LVM, btrfs and ZFS show them as one folder. KeptBox
  does not reimplement that.

## Consequences

- A file on a disk that is failing slowly still gives I/O errors per request; they are named, but
  the server cannot tell a bad sector from a bad cable.
- The check is one stat per API request. On FUSE that leaves the kernel, which was not measured
  to matter.
- A disk that fills up while the ballast is gone has nothing left. By then uploads have been refused
  for 512 MB, so only something else writing to that disk gets there.
- A data folder outside the mount roots, on a disk mounted elsewhere, is not protected at the first
  start. With a signpost it is. `kept move` gives one.
