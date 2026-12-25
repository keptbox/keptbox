# ADR 0053: Deleting for good in the background, and nobody waits for long work

Status: accepted · 2026-12-08

## Context

A trash of about 50 GB was emptied. For four minutes nothing changed on the site or in the app, and meanwhile the server was
hardly there: signing in took ten seconds, and uploads crawled.

Measured with 150,000 files, 50,000 of them in one trashed folder, a fifth of those texts:

- The folder was one transaction: 331 s. SQLite has one writer at a time, so every other write waited for it. A sign-in waited the ten seconds a write waits for its turn, and then failed.
- Nearly all of that time went to the search index. Its words were overwritten one at a time, within the delete (`secure-delete`, migration 0017), so that nothing deleted for good stays readable.
  200 small texts took 5.7 s, one text of 1 MB up to 5.5 s.
- Reading waited too: checking a session also writes when it was last seen, and the request waited for that write.
- Each listing of a folder started adding up its folders' sizes, and that went on after the listing had been answered. While files change no sum stays valid, so a hundred of these ran at once and slowed everything else.
- Deleting an account with 100,000 files was one transaction as well: 14 s.

## Decision

**Deleted means gone, at once.** Emptying the trash, deleting an item for good and the trash's own clearing mark the items (`trashed_at` 0) in one short transaction, and the request is answered. From then on nothing lists,
finds, opens, previews or brings them back, the apps hear of it, their names are free, and their size no longer counts towards the quota.
The check is where every path goes through (`node` and `ancestors`), not in each request.

**Then the rows and the files go, in turns.** One worker deletes the rows, what is deepest in first, in transactions of at most about 80 ms. It rests after each for as long as it took while somebody asks for something, so others get their turn, and hardly at all when nobody does (ADR 0103). The files follow, one at a time, with rests.
What was asked for is in the table `deletions` until it is done, and a restart goes on with it. Items that were moved to the trash by themselves before their folder was are still items of their own.
Files on an attached disk that is away wait for the disk.

**The search index is written anew, in steps.** A delete only marks the words. Afterwards the index is merged into one part, a few pages at a time, which leaves the words nowhere; the database overwrites the old pages. An index of 5,000 texts took 0.4 s, the longest step 18 ms.
Edits leave such words too: they are cleared with the next delete, or once a day.

**The same for other long writes.** Folders that vanished from the disk, a disk that is taken away, and accounts go in the same turns. A deleted account is disabled first, so nobody gets in as its owner, and its files are touched only once the account is gone from the database.

**Reading never waits for a write.** When a session or an app password was last used is written beside the request. One walk at a time works out an owner's folder sizes, with at most one more waiting, which answers everyone who asked meanwhile.

**Both clients say what happens.** The trash and the storage page (in the app: the trash and Clean up) show how many files are gone of how many (`GET /trash/deleting`). Unpacking says that it works; then the new folder is brought into view and stays marked, and the notice opens it.

## What this costs

- "Deleted" comes before the disk has the room back. The free space the system reports rises as the files go.
- For a few seconds after a delete the words are still in the index's pages, and the files still on the disk, reachable by nobody through KeptBox. Before, that was over when the request was answered.
- While others use the server, the deleting rests half of the time.
- If deleting an account is interrupted, the account is left disabled, with its files; its trash may be gone. Asking again finishes it.

Not chosen: keeping `secure-delete` and only splitting the work, since one large text alone holds the line for seconds; and doing without clearing the index, since a file deleted for good must not stay readable.
