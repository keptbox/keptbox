# ADR 0085: Deleting a photo that is in two places

Status: accepted · 2026-12-23. Changes how the app decides a delete on the phone (K1765); the rule that nothing leaves the phone unread stays.

## Context

A photo can be on the phone and in KeptBox. The owner met three faults in one week: a photo on both went to the trash without the question "from where", a
delete ended in "KeptBox could not verify the copies", and a photo with the badge of a backed-up one offered *Back up* and nothing else.

They had one root: the badge, the question and the check each looked in a place of their own.

- The check asked "do you have these bytes among my own files?". A photo rotated in KeptBox, one backed up to a folder somebody shares or to an attached disk,
  and one of more than sixteen files of the same length were all "no".
- The app in front kept its list of what is backed up in memory, and did not see what the backup in the background had written since.
- An error while looking on the phone was taken for "not on this phone". One dropped connection was taken for "not verified".

## Decision

**One question per file.** The app names the file its badge stands for and says what the phone has: `POST /files/compare`. The server answers *same*, *edited*
(the bytes are kept as an earlier version: the photo was changed here since), *other* or *gone*. It looks wherever the person may read: in their own files, in
folders shared with them, on attached disks. Nothing is *same* by a note alone: the file is opened, and where the phone has no trash also read again.

**What is not known is said, never guessed.** The phone does not answer: the app asks "Delete from KeptBox only?". The server does not answer, after two more
tries: nothing is deleted on either side. A photo that left the phone meanwhile is no failure; it is left out.

**No dead ends.** *Same* and *edited* go without another word. For the rest the app says why there is no identical copy, how many, and lets the person decide:
keep those, delete all the same, or stop. Before, they simply stayed.

**The list of what is backed up is read again** when another part of the app has written it.

**The same photo, the same buttons.** A phone photo with a copy in KeptBox opens with everything a photo in KeptBox has. One on the phone alone has Back up,
Delete and Share, and the rest behind ⋮. The bin is red in both. In the choice of from where, only *From both* is red: the other two leave a copy.

## Consequences

- An app with an older server still asks by content (`/files/verify`), with the old limits.
- *Edited* relies on an earlier version, which goes one day by the rules for versions. The photo itself, as edited, stays.
- At most sixteen earlier versions of the same length are read for one answer; beyond them the answer is *other*, and the person is asked.
- Tested: each answer, on SQLite and PostgreSQL, with files changed, rotted and lost behind the server's back, in shared folders and on disks; in the app each
  answer, dropped lines, a silent phone, a silent server. Android's own trash question is seen only on a device.
