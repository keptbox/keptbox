# ADR 0059: The disk with the data, attached whole

Status: accepted · 2026-12-12. Changes ADR 0054's "the disk with KeptBox's data cannot be chosen whole" for disks; backup
places keep it.

## Context

A home server often keeps KeptBox's data on its big disk, in a folder on it, beside an archive that was there before. People
want to attach that disk as it is, with what is in it. A folder on it could be attached, the
disk could not: the data folder would have been listed, its files read, and its folders renamed or deleted through it.

## Decision

**A disk may hold the data folder below it**, not be it nor be inside it. A backup place still may not hold it either: a
backup that holds what it backs up grows with each run.

**The folder that holds the data is KeptBox's own there**: the one on the disk's first level on the way to the data (with
the data at `disk/keptbox/data`, `keptbox`). It is passed over as `.keptbox` is:

- **Never listed**: the scanner skips it, so no node is made for anything in it; search, Photos, Clean up and shares
  never see it.
- **Never changed**: every change on a disk is checked first (`checkWrite`); a path that is the data folder, inside it, or
  holds it, is refused (`keptbox_own`, 409), and so is its name in another case, which is the same folder where case does
  not count and a confusing twin where it does. So nothing is made, renamed, moved or uploaded in its place.
- **Never read**: opening a file there is refused too, though without a node nothing could ask for one.

**The chooser says so.** `GET /admin/folders?for=disk` lets such a disk be chosen and names the folder left out (`hides`);
the web app says "everything on it shows, except its folder …". Without `for=disk` it answers for a backup place, as before.

## Consequences

- Tested on a disk with `keptbox/data` on it: attached whole, only the archive listed, nothing found in the data, no folder
  made in its place by name or another case, no rename there, no upload there, the database untouched; a disk inside the
  data folder and a backup place holding it refused. Mutation checks: the scanner's skip, the write check and the other
  case each taken away is caught.
- What the data folder's neighbours are on that level stays the person's: only the one folder on the way is left out, so
  data put deep (`disk/a/b/data`) leaves all of `a` out.
- If the data folder is later moved to another disk (`kept move`), the folder left out follows: it is worked out from where
  the data is, each time.

*A link on the disk does not lead into the data, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
