# ADR 0062: What the review before the first release changed

Status: accepted · 2026-12-13

## Context

Before the first public release the whole source was read once more in ten subjects, by a reviewer model with no
knowledge of how it was written. The findings and what became of each are in
[docs/reviews/2026-12-before-release.md](../reviews/2026-12-before-release.md). Most were put right where they were.
Some changed a rule that other decisions rest on. Those are here, and the older records point to this one.

## Decision

**Room is held, not looked at** (0007, 0008, 0018, 0044). Asking whether something fits and then writing it lets
several that fit one by one go over together. So everything on its way in holds its room first: an upload its whole
size from the start, a copy, a zip, a WebDAV `PUT` or an import for as long as it runs (`drive/holds.go`). What comes
without a size holds more as it comes, and stops where the room ends.

**What KeptBox itself moved is never missing** (0004, 0022, 0025). A file is moved on the disk before the database
is committed, and put back if that fails. A process that is killed puts nothing back, and a power cut can take the
last commits. The next scan then found nothing in the file's place and forgot it. Now what is missing is first looked
for where KeptBox puts things: the trash, the stored versions, and the name a replaced file waits under
(`drive/interrupted.go`). The scanner's own guard, that a disk with nothing on it is away and not emptied, counts only
what is not in the trash already.

**No link is followed on an attached disk** (0044, 0059). Others can write there, and since 0059 the disk may hold
KeptBox's own data. Paths on it are opened folder by folder, and a link ends the way, also one that stays on the disk.
In the data folder itself links that stay inside go on working. `.keptbox` is a name nobody else can use.

**What outlives a session asks for the second factor** (0020). A passkey, an app password, the app's own session and
turning two-factor off ask for the password and, where two-factor is on, a code. An administrator's new password for
an account ends its app passwords too. Passkeys stay, as the person's own way back in.

**Guessing is slowed for a day, and the owner is let in** (0008, 0020). 30 wrong two-factor codes in a day, then only
a recovery code or a device whose address the account is signed in from. The same addresses go on when someone else
has used up the tries for a password.

**What goes by age waits for a clock that is right** (0022). The trash and old versions are emptied by date. A small
computer without a clock of its own can start in the wrong year. After a jump, or a week without running, nothing is
removed for a day, and dates given by the wrong clock are put right (`cmd/kept/clock.go`).

**The vault's folder is the one at the top of My files** (0017). One of the same name elsewhere is a folder like any
other: before, it was hidden everywhere. It cannot be shared as a folder.

**A backup is turned on only where its disk is** (0019). The folder a disk leaves behind when it is not mounted is
refused (409 `target_gone`): a mark made there would say from then on that the system's disk is the backup.

**The app's lock covers the app** (0023). It lay over the main screens only, and a notification or "share to KeptBox"
opened beside it. Now it lies over everything the app draws, and what was open is still there after it.

**A home address proves itself even when it is the only one** (0026, with the details there).

### The second round (2026-12-14)

Six more subjects were read by another model, the changes above among them. These are the rules that changed again:

**Members see what was deleted since it is shared** (0018). The trash of a shared folder is shown to members who may
delete, and to them only. What went to the trash before the folder was shared, or before it was moved into the shared
one, is the owner's alone. So every file knows when it last moved (migration 0044, `nodes.moved_at`).

**A link for one person has no password** (0007, 0015). They sign in, and "Shared with me" would name the file
before the password is typed. One that has a password from before keeps it until it is taken away.

**Dates move only with a clock that jumped forward** (0022). A clock going back changes nothing. Time that the
computer slept counts as time. Dates in the future are put right after the clock has held for a day.

**Deleting on the phone needs the same bytes** (0023). "From KeptBox and this phone" found the phone's file by name
and size. Now the rule of "Free up space" holds there too: the phone reads its file, and the server says that it holds
these very bytes. On a phone without a trash the server reads its own copy again first.

**What others send waits for the lock** (0023). A tap on a notification, a shortcut and a shared file used to open
behind the lock. Now nothing is opened before the person is in. From Android 13 on the list of recent apps shows
nothing either while the lock is on; on older ones that would cost every screenshot, so it is not done.

**A session's address stays the first one** (0008, 0020). It opens the way for the owner when others used up the tries.
If it moved with the session, whoever steals one would open it for themselves.

## Consequences

- A copy or an import can now be refused while an upload is under way, though there would have been room for it alone.
- A program of one's own that makes app passwords or passkeys through the API has to send `code` when two-factor is on.
- `GET /api/v1/server/info` needs a session. `/health` stays open and tells a status only.
- Moving a folder into a shared one hides what was deleted from it before from the members, for good.
- "From KeptBox and this phone" takes as long as reading those files on the phone.
- A link to somewhere else on an attached disk is no longer seen in My files.
- Whoever installs a server anew at the same home address has to sign in again in the app.
