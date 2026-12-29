# ADR 0116: A vault folder is where its files say, and what went into the vault is known by its id

- Status: accepted
- Date: 2026-12-29
- Builds on: [ADR 0017](0017-vault.md), [ADR 0029](0029-backup-into-a-locked-vault.md), [ADR 0089](0089-only-what-changed.md)

## Context

Somebody backed up a phone folder with 18 sub-folders into the locked vault (issues #5 to #8). After opening the vault most of the folders were not there, though the phone
said that everything was on the server. The files were there. Emptying the vault and backing up again sent nothing.

A folder in the vault is an item of its own: an empty sealed file with a path. Each file names its folder in its own sealed meta. An open vault takes in what was
dropped while it was locked: it seals each name again with its own key and makes the folders. It did the names first, one after the other, and then the folders, one by one,
and only for the files of that one look. Leaving the vault's page locks the vault. The rest was never made, and nothing looked for it again.

Looking for more of the same kind brought up:

1. Two looks at once, such as the app and the web page, made every folder two or three times. Deleting the one too many deletes everything in that folder, for good.
2. After the vault was started over, or a phone was taken off the list on another device, the phone went on sealing for the old vault. Nobody can open those files, and they counted
   as backed up.
3. The phone knew of a file in the vault only that it had gone. Nothing could tell it that it was gone there too.
4. A backup into the open vault took no part in the one-run-at-a-time rule, asked for the whole list twice for each file, and stopped at the first file that the phone did not open.
5. A folder for the vault on a phone that may not send into the locked one was marked as backed up when the run was over.

## Decision

**A folder is there when a file says it is in it.** The web page and the app add every folder that some file names and no item stands for. It can be opened, renamed,
moved and deleted like any other; the server is asked nothing about it, as it has no item of it. Vaults that lack folders now show them again by themselves.

**Each path once.** Of two folder items with one path the one with the smallest id counts, on every device. The others are empty items: they are not shown, and they are deleted.

**Folders before names, several names at once, one look at a time.** Broken off at any point, what is not through is still a dropped file, and the next look goes on with it. The list is
shown before any of this. In the app the page can be left meanwhile: the vault locks when it is done.

**What went into the vault is known by its id on the server.** The phone keeps it beside what it already remembers. The server cannot read a name in there, but it can say
which of its ids are gone.

- All that went from a folder is gone: all of it goes again, as with a folder of My files.
- Some of it is gone: it was deleted in the vault, and does not come back by itself. **See what would go** counts it as *No longer in the vault*, and **Compare from the start** sends it.
- The server cannot be asked, or does not know the question: nothing is sent again.
- Sent by a version before this one, with no id written down: it is believed as long as something is in the vault. The next time the vault is open, the files are found by their name, size and date.

**A phone's key is for one vault.** With its key the phone keeps two marks of the vault: the hash of its key as sealed for the password, and the same for the recovery key. If neither is
in the header on the server, the phone sends nothing and says that it waits for the vault to be opened. When it is open and the phone is not on its list, the phone forgets the key.

**The open vault goes through the same run as everything else**: one at a time, with progress, Stop, the limits for mobile data and the log.

**What can only go when the vault is open says so**: *Waiting until you open the vault*, with no tick, and no run begins for it.

## Considered

- *Making the missing folder items when they are noticed*: every device would do it, again in the same moment. A rule for what is shown needs nobody to write anything.
- *Joining two folders of one path by moving the files*: there is nothing to move, a file names its folder by path.
- *A list of the vault's files for the locked phone*: it would have to be readable without the vault's key.
- *Sending again whatever is gone*: what somebody deletes in the vault on purpose would be back the next night.

## Consequences

- An older app shows a folder that only its files name no more than before. Its files are untouched.
- A folder that only its files name goes with the last of them.
- Taking the last file of a phone folder out of the vault makes that one go again.
- If both the password and the recovery key are changed while a phone does not look, that phone waits until the vault is opened on it once.
