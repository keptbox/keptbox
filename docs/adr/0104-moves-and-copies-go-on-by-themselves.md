# ADR 0104: Long moves and copies go on by themselves, and say how they ended

Status: accepted · 2026-12-25.

## Context

Within one disk a move is over at once. To another disk, and with every copy, the files are read and written, which can take many minutes. The request stayed open for all that time.
Nothing showed that anything went on, and a phone that slept or a proxy with a time limit ended the request without an answer. The end of a move to another disk was
never said: the item is a new one there, with a new number, and both clients looked for the old one.

## Decision

**The client asks for it in the background** (`"background": true` with `POST /nodes/move` and `POST /nodes/copy`). What is over within a second is answered as ever. A longer one is answered with
202 and a `work`. The server goes on with it when the page or the app is closed. `GET /me/work` says how far all of the account's works are, `GET /me/work/{id}` also what went and what did not once it is
over, and `DELETE /me/work/{id}` stops it. Without the word the request is answered at the end, as before, so older clients go on working.

**Copying several is one request**, as moving several was. Three are copied at a time.

**A moved item says which one it was.** `was` is its number before, when it has a new one.

**Stopping leaves everything whole.** What went stays where it went, the rest is where it was. A file is copied, compared and only then taken from its old place, so a stop in the middle loses
nothing. A folder copied by half is deleted for good, as is one unpacked by half: all of it is still where it came from, and in the trash it would only take room (since 2026-12-26; it went to the trash
before). It goes to the trash only when there is anything else in it, put there or changed by a person meanwhile.

**What happens in a folder while it is copied to another disk.** Before the original goes to the trash, what it holds is compared, under the lock, with what was copied. What came into it since is copied
too, up to twenty times, as a phone may be sending its photos there. When something that was copied has changed, or more keeps coming, the original stays beside the copy, and the item is
answered as one that changed. What was deleted from it meanwhile is in the copy.

**Both clients say it the same way.** A bar shows the folder it goes to, how far it is, and Stop, on every page. The end is a message with Undo, on whatever page one is by then. In the app it is among the
jobs too. What ended while the page or the app was closed is said when it is opened again on the same device, without Undo.

**Works are kept in memory only.** They are forgotten ten minutes after their end. When the server is started again in the middle, the client finds its work gone and says that it was not finished. It is not
taken up again: what had not gone is where it was, and the person can see that and ask again.

**Rights are asked at the time of the work**, not only of the request: a copy that waited, or goes on for long, asks for each item whether it may still be read, and put there.

**Limits.** One account has at most three going at a time and fifty waiting. Disabling or deleting an account stops its works first, and lets none begin.

## Not done

- Moving and copying over WebDAV waits for its end, as the protocol wants.
- Several servers behind one address would each know only their own works.
