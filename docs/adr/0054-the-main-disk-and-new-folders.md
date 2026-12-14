# ADR 0054: Choosing a folder on the main disk, and making one

Status: accepted · 2026-12-08. Changes the allowed roots of ADR 0014, and how choosing starts (ADR 0035). ADR 0059 lets a disk (not a backup place) be the one with the data, its data folder left out.

## Context

Attaching a disk had three faults: the main disk could not be chosen, no folder could be made there, and errors showed far from
what they were about.

- Choosing started from the allowed roots, `/mnt`, `/media`, `/run/media` and `/srv`. The disk the system is on had none that a
  person has anything in, and on a server with one disk there was nothing to choose.
- ADR 0014 left home folders out on purpose: whoever holds an administrator's session must not reach everything the server can.
- A folder could not be made, so it took a console after all. An empty folder counts as a disk that is away (an unmounted disk leaves
  one), so a folder just made would have shown as "Not connected" and taken no files.
- The form is long. Its one line for errors was at the very end, so a folder that could not be opened seemed to do nothing. "Back" from
  `/run/media` asked for `/run`, which is refused.

## Decision

**The main disk is the home folder of the user KeptBox runs as.** `~` in `KEPT_DISK_ROOTS` stands for it, and is in the default. Whoever
set the roots themselves keeps exactly theirs. It has rules of its own, checked on the real path, after links:

- The home folder itself cannot be chosen, nor anything hidden in it, at any depth: `.ssh`, `.config`, `.bashrc` would let whoever
  writes there run programs as the server's user. They are not listed either.
- The folder with the KeptBox program, and those above it, cannot be chosen, for the same reason.
- The data folder stays out, as everywhere.
- There is none when the server runs as root, or where the home folder is a container's own: what is put there goes with the container.
  The systemd service of the guide has its data folder as home, so nothing changes there.

**Choosing starts from disks:** the main disk, then each disk mounted below the roots, with its free space, then the roots that hold
anything else. The disk with KeptBox's data is among them and says so. It cannot be chosen whole, but a folder on it can.

**A new folder is made when the form is sent** (`new_folder` with a disk or a backup place), so it needs the password like every change
here (ADR 0014). It is made with the same rules as choosing. If what it was made for fails, it is removed again, only while empty.

**An empty folder can be a disk.** When one is attached that is surely there, KeptBox writes a mark in it, `.keptbox/disk`. Surely there
is: just made, in the home folder, or on another disk than the system. The mark goes away with the disk, so an empty mount point is still
a disk that is away, and nothing on it counts as deleted.

**Errors are said where they are put right:** at the folder, under the name, under the password, with the cursor there. The rest is beside
the buttons, which stay in sight.

## Consequences

- An administrator with the password can attach folders in the home folder that other programs use, such as a folder with the settings
  of other services. That is their server; `KEPT_DISK_ROOTS` without `~` takes it away.
- A folder that was not empty when attached, and is emptied later, still counts as away until something is in it, as before.
- `GET /admin/disk-places` is gone: `GET /admin/folders` without a path lists the disks.

*What is in a disk's trash also says that the disk is there, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
