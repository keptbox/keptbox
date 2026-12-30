# ADR 0019: Backup

Status: accepted · 2026-11-06. Builds on ADR 0005.

## Context

A copy on the same disk is no backup (the lesson of QNAP's ransomware waves, see
docs/security-lessons.md). So KeptBox needs an optional, encrypted backup to somewhere else.
RAID was discussed and rejected: it belongs to the operating system, a bug here could
damage both copies, and it does not protect against deleting or encrypting files. A backup
job to a second disk gives most of what was wanted from it, with the same code.

## Decision

- **Optional, per user,** under Account → Backup. Nothing leaves the server otherwise.
- **Targets are set by whoever runs the server:** `KEPT_BACKUP_TARGETS=disk=/mnt/e/backup;drive=rclone:gdrive:KeptBox`.
  A web account cannot point the server at a path or remote of its own. A target is a
  folder, or any remote of **rclone**, which brings some 70 clouds (ADR 0005). rclone
  is a separate program; the remote is set up once with `rclone config`, and its tokens
  stay in rclone's own configuration, not in KeptBox. It is the one external program KeptBox
  runs: without a shell, with a remote from the settings and names from a narrow alphabet.
- **On a disk of one's own, a plain copy is the default** (the owner's correction: encryption
  is for places run by someone else). `<target>/<username>/files/` holds ordinary files, readable
  without KeptBox. A copy that follows every change would also follow a mistake or ransomware,
  so a file deleted or replaced at the source moves to `.deleted/<time>/` there and goes after
  30 days (not while the server's clock cannot be believed, as with the trash). A marker file proves the disk is there: an unmounted disk leaves an empty folder,
  and nothing is written into it. A source that suddenly holds nothing changes nothing. Whoever
  holds the disk can read a plain copy, so encryption stays a choice for folders. Clouds
  are always encrypted.
- **Encryption:** a passphrase of at least 10 characters gives a key (Argon2id, 64 MiB, 3
  passes). Each object has its own key from a random salt, and AES-256-GCM chunks of 1 MiB
  bound to the object's name, position and being last. Names on the target are HMACs of the
  content hash, so the target learns neither names nor contents nor hashes. It does see
  how many objects there are and their sizes.
- **The server keeps the key,** or daily backups could not run on their own. It protects what
  is on the target, against the provider. It is no protection against the server, which
  holds the files anyway. Vault files are ciphertext to begin with, so they stay protected.
- **Content-addressed:** unchanged and duplicate files are sent once. A run that is cut off
  goes on where it stopped. A snapshot is stored only after all it lists is stored.
- **Choosing folders:** everything, or chosen top-level folders; files directly in My files
  always go in. For a large disk backing up to a small one. A folder taken out of a plain copy
  moves to `.deleted` there, and goes after 30 days.
- **A full target:** on a folder target the room needed is worked out first, and a run that does
  not fit stops before writing anything, with a clear message. A cloud or disk that fills up
  during a run stops it the same way; no snapshot is stored, and the next run goes on.
- **What is in a snapshot:** live files and folders with dates, plus what vault files need
  (their header and sealed names). **Not in it:** trash, old versions, share links, attached
  disks. It restores files, not a whole server; for that, also keep `kept backup` of the database.
- **Keeps the last 14 snapshots.** Blobs no kept snapshot needs are removed, and nothing is
  removed if any kept snapshot cannot be read.
- **Restore needs nothing but the target and the passphrase:** `kept restore --target ...
  --to <empty folder>`. It finds the repository, checks every file against its hash, and
  never leaves a damaged file behind. A file that changes during a backup is left for the
  next run instead of stored wrong.

## Differs from ADR 0005

The database is not in the backup, because a backup here is per user and the database holds
everyone. Also rclone is installed by whoever runs the server, not downloaded on demand.

## Not yet

- A "Connect Google Drive" button in the web app. For now `rclone config` is run once on
  the server, and the account of whoever runs the server is what it connects.
- Restoring from the web app, and a scheduled test restore. (Both are there since.)
- Scheduling other than daily; bandwidth limits.

## Tested

`internal/backup`: restore of all sizes, including empty files and exact multiples of a chunk;
dates and empty folders; nothing readable on the target; only changes sent; old snapshots;
pruning, and refusing to prune when a snapshot is unreadable; flipped bits, cut files, swapped
and missing objects; wrong passphrases; files that cannot be read or change while read;
runs cut off; paths leaving the folder. Each guard was broken once; two survive because a
second check also catches them (the nonce also binds position, and the content hash also
catches swapped objects). **The same tests ran with a real rclone 1 build, against a local
remote.** An API test restores through the whole path, and e2e turns it on in the browser.

The plain copy has its own tests: ordinary files, dates, a second run sending nothing, deleted and
changed files kept for 30 days and no longer, an unmounted disk, an empty source, files that
cannot be trusted, paths leaving the folder. Each guard was broken once. Removing the marker
check alone changes nothing in the test, because opening the missing folder fails as well.

**Not tested: a real Google Drive account, or a real unmounted disk.** Provider limits, tokens expiring and very large
files are unknown.

## Connecting Google Drive from the web app (2026-11-06)

Administration offers it, so that nobody needs `rclone config`. The server runs `rclone authorize
drive`, which waits on 127.0.0.1 for Google to send the browser back. For a browser on any other
device that page cannot load, so the person pastes the address it tried. Only its `code` and
`state` are taken and sent to the port rclone opened: what is pasted cannot make the server call
anything else. The remote is then made with `rclone config create`.

rclone must be installed: `sudo apt install rclone`. KeptBox does not download programs by itself.

Known limits: rclone's default scope reaches all of the Google Drive, not only what it wrote, and
the token sits in rclone's own config file, as it does for anyone using rclone. For a moment it is
also visible in the process list of the server.

**Tested with a stand-in for rclone only.** Nobody has connected a real Google account yet: the
address format comes from running real rclone up to the point where Google is needed.

*A backup is not turned on in the empty folder of a disk that is not mounted, and only its own cost for a passphrase is paid, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*


## A plain copy knows what its files hold (2026-12-27)

A run took a file for up to date when its size and date were those of the person's. Some programs keep both: an encrypted container is as large as before
whatever is put in it, and its program puts the date back so as not to tell; editors of a photo's facts can do the same. The copy then stayed at what the file held first, without a
word. The encrypted backup goes by the hash and was right.

The copy has a list of hashes now, `.keptbox-sums` beside its files, one line for each file, and a run compares that as well. A file that nothing is known of is read, once. A copy
from before can fill a disk, so one run reads for ten minutes at most, and the next goes on; what is known to have changed does not wait for that. The list is a help and nothing more: without
it, or with one that cannot be read, the files are read again.

Two places still go by size and date alone. The scanner takes a file that was changed on the server's disk, outside KeptBox, for the same when size, date and inode are ([ADR 0004](0004-changes-outside-keptbox.md)).
The program on Windows does so as well; on Linux and macOS it looks at the time of the last change of any kind, which no program can put back.
