# ADR 0064: The locked folder

Status: accepted · 2026-12-21. Stands beside the vault (ADR 0017); does not change it.

## Context

Someone hands their phone over to show a photo, and the other person swipes on. The vault is no answer to that: it is encrypted on
the device, has a password of its own, and nothing in it is in KeptBox any more as a photo is. What is wanted is a place in Photos
that opens with a fingerprint, and that shows nothing of itself anywhere else.

## Decision

**A file in the locked folder is a node with `trashed_at` -1.** Every list, search, album, link and scan asks for `trashed_at IS NULL`,
and the trash with all that empties it asks for more than 0, so neither sees it. ADR 0053 uses 0 the same way. It fails to the safe
side: something written later that has never heard of the locked folder neither shows what is in it nor deletes it. A folder with a
reserved name, as the vault has, would have to be left out of each of some forty queries, and forgetting one would show the photos.

**Only `drive/locked.go` gives these files out.** `node()` and `ancestors()`, which everything else goes through, answer "not found".
The file itself is moved to `.kept/locked/<id>`, out of the folder a network share shows.

**A session does not open it.** It opens for one session, with the account's password, and is closed by the app or the page, or after
ten minutes in which nothing was asked of it; a film being watched counts as asking, though it is one long answer. Which are open is in memory only. The app gets a key for the password once, one for each
session, and keeps it in Android's key store, where only the fingerprint or the phone's PIN gets it out; the server has its hash.
Putting a file in asks for nothing: that shows nothing.

**Locking ends what showed the file:** links to it, albums, its words in the search. They do not come back when it is taken out,
because nobody expects a link they forgot to work again. Favorites and faces stay, unseen, and are there again.

**The journal says "purge"**, so a synced computer or another phone removes its copy and offers nothing to bring back. The entry names
no file and is marked quiet: Recent leaves it out, also when the file has been deleted for good and nothing else would say what it was.
(2026-12-26: on a computer "removes" means into `.keptbox/trash` in the synced folder, as with everything the server takes away there. The
program deletes nothing for good on a server's word, so the file can still be read on that computer until somebody empties that folder.)

**Photos that are only on the phone stay on the phone** (changed 2026-12-21, by the owner's wish; before, they were uploaded). Locking is
asked for to hide something now, often a big film away from home, and an upload is another decision. `LockedPhone` copies them into the
app's own storage, a folder for each account with a file, a small picture and a note beside it: with one note unreadable the rest are
still there, and a file without its note is shown all the same. The copy is written out to the disk, read back for its sum, and has its
final name only then; the gallery's is deleted after it was read once more and found to be the same bytes. The server is asked for
nothing, so it works without one. What was cut off half way is cleared at the next start, as the gallery still has it; one that is whole by
its note's sum, though the power went before its last name was on the disk, gets that name.

The folder is the username's, not the server's: a server set up anew has other ids for everything, and the only copy of a photo must not
vanish from sight with that. Whoever opens it has passed the phone's own lock. A backup asked for on one server is not sent to another.

They go to KeptBox when that is asked for in the folder (`LockedBackup`), with an upload marked `locked`, which makes the node in that
state: it is in no list for a moment either. The file on the phone goes only after `POST /locked/items/{id}/verify` has read the
server's back from its disk and found the same bytes, and not while the folder is open, where it is on screen. That is asked again
right before it goes: one that was deleted there from another device meanwhile is only on the phone again.

Taken out, a file goes back into the gallery, where it was if Android lets an app write there, and the one here goes when the gallery's was
read and is the same, and has been written out to the disk: read back at once, a file comes from the phone's memory, and a power cut
before the phone writes it out would leave an empty file in the gallery and nothing here (seen on the emulator, 2026-12-21). It gets its old date as the file's own. Android lets no app set the day it was added, which is what KeptBox's Photos go
by for a file with no date inside, as most from chats: there it stands under the day it was taken out.

The price is that the only copy of a photo can be in an app's storage, which goes with the app. That is said when they are moved in, in the
folder itself, and at signing out, which leaves them where they are. `hasFragileUserData` makes Android ask before it deletes them with
the app. Without the server the folder opens with the phone's own lock and this phone's key for it, and shows these only. They are not
encrypted beyond what Android does for all of an app's files: as in KeptBox, this is a lock.

What is in KeptBox already is locked there, with nothing sent again, and its copy in the gallery goes only if the server's file was
found to be the same just before. At the very end each is read once more and the server asked whether it still has them, as the first
ones may have been looked at long before the last had gone. The gallery's trash is not used: it shows what is in it for a month. Android asks before it
deletes, and can be refused. The app then remembers which photos these are, so that no backup sends them to where they show, and before
each backup asks `POST /locked/held` which of them are still in the folder. One that was taken out or deleted from another device is
backed up again, and so is one whose file is not on the server's disk any more: a photo that is silently in no backup is worse than one
that shows. Both questions are answered to the app only, so a browser left signed in is not told what is in there.

**Nobody waits for it.** The app writes down what is to go in, takes it off the screen at once and moves it behind whatever is done
next (`LockedMoves`); Transfers shows it, without a name. While it is written down no backup sends it, and one that is sending it at
that moment is asked to let go; a copy it had just finished is locked too. Cut off, it goes on where it was, also after the app was
gone. Android's question comes last, when KeptBox has the bytes, on the phone or on the server, and the app is on screen, once for all that is ready. The price is
that the photo is in the phone's own gallery until then, which the page about it says. Signing out drops what has not gone in: it stays
in the gallery, and is backed up as before.

**In the app** the folder is a page of the Photos kind under a cover. When it closes, the cover goes over whatever is open in it, in
the same frame, and takes it away again after the fingerprint. The window is marked secure. Pictures stay in memory only, the
notification of a film names nothing. A film goes on in a small window, and with its sound when the screen is off, unless the person turned that off in the menu
of a film in here; the general setting does not count. While it does, the folder is as open as the person asked for. If the server says it is closed, to any request, the app closes it too.

**Deleting in there is for good.** The trash would show it.

**Backups have it,** as ordinary files in "Locked folder", whichever folders were chosen. A backup of everything that silently
leaves something out is worse.

**On a computer that keeps its folder** the file goes into the trash there (`.keptbox/trash`), as one that was deleted on the server, and
there anybody at that computer can read it. It does not go for good on the server's word: a server that was broken into could empty a computer
so. The program says that the copies are there and asks (`lockedaway.go`, 2026-12-26). Each one the person says yes to is read, and goes only if
the server has the very same bytes in the locked folder at that moment.

## What it does not do

It is a lock, not encryption. Whoever runs the server can read these files, as they can read all others outside the vault, and
a backup without a passphrase shows them. That is said where the folder is explained.

Files on attached disks cannot be locked: they would have to be copied into KeptBox's own storage, whose room may not be there. They
are refused with that reason. Files somebody else shared cannot be locked either, by anyone but their owner.

How much is in the locked folder shows in the storage overview, so that the numbers there add up.

Another copy of the same photo, in another folder or in the phone's gallery under another name, is not looked for and stays where it is.

A film that is already playing goes on to the end of the part it asked for when the folder closes.

If the server stops while a file is moved in, the next scan puts it back (`interrupted.go`). If it stops while one is taken out,
the file is in its folder and is found there as a new one, and the entry left in the locked folder can only be deleted.
