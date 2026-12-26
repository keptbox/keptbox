# ADR 0108: What a computer believes of the server

Status: accepted · 2026-12-25.

## Context

A computer that keeps a folder the same as the server's takes a file that is gone on one side for a deletion. So every wrong picture of a side is a deletion nobody asked for. An attack on the
desktop program (tests written to break it) found four pictures that were wrong:

- *A server restored from a backup.* The program knew it by the last entry of the change journal it had read, from before its own pass. A backup taken between that entry and the pass was not
  noticed: all the pass had sent was missing, and looked deleted there. When it was noticed and the listing after it failed, the next pass had forgotten it.
- *A listing that was not whole.* An answer with fewer files than the server said there are was taken as all of them. A folder of more than 5,000 files comes in parts, and a file deleted between
  two parts moved another one out of both.
- *A link in the folder's place.* `Stat` follows it and the walk does not: the folder was there, and empty.
- *Two files with the same bytes* whose names differ only in capitals. An upload says "it may be there already" (`once`), for one whose answer was lost. The server then gave the node of the first
  file for the second, and one of the two went to the trash here.

## Decision

- After a pass that sent something, or was stopped after it did, the program reads the journal on to its end and keeps the last entry (`tail`). The next pass looks for that one too. That the
  server went back is kept in the state until a pass has followed it.
- After a server went back, a file whose bytes there are not the ones last seen is not known any more, whatever the number of its version is. Both are kept.
- A listing is whole or an error. Each part begins with the last file of the part before; when that has moved, it starts again, three times at most. A folder that comes twice, or a journal that
  does not go on, is an error too.
- The folder itself has to be a folder. A link in its place, or a mounted disk on Windows, stops the pass with words that say so.
- A node that is another file's on this computer is not taken for the file that is sent now. That one goes under a name with a number. When only one of the two is here, they are the same file, and its
  name there is written in other letters.
- What is new here and differs from what is there only in the size of its letters gets the server's spelling, when it is a folder or has the same bytes.
- Two folders here that are one on the server ("Photos" beside "photos", on Linux) become one here too, the one that the server has. The second one is not written down as a folder of its own: it would
  look deleted there in the next pass, with all that is in it.
- A folder here and a file there (or the other way round) whose names differ only in the size of their letters: the server has room for one of them. The one here gets the name of a conflict copy, as with
  the very same name. Neither could go to the other side before, and the program said so in every pass.
- A state file that says nothing of any file is damaged, not a first one.

- The server says itself that it went back (2026-12-26). Each answer of `/changes` has a `mark`: the number of the newest entry in the journal of all accounts, and a short sum over what that entry says. The
  program sends the last one along, and gets `went_back` when the journal never got that far or has another entry under that number. This also sees what one account's journal does not show: a journal that has
  grown to the same number again, and a folder on somebody else's disk, whose entries are in the owner's journal. An account that is deleted takes its entries along, so a missing one says nothing;
  whether the journal ever got that far is asked of the counter of the database, which stays. A copy of the database (`kept database copy`) carries that counter too.
- What was sent and could not be read back in the journal is written down by its id (`unread`). The next pass looks for each: one without an entry was lost, and goes again. So a dead line at the end
  of a pass costs nothing any more, with an older server too.
- A state that says how far it read and not what was there is taken as one of a server that went back.

## Not done

With a server before 0.10.5 a folder on somebody else's disk is not covered: neither the mark nor the own journal says anything of it. The files are in the trash on the computer (`.keptbox/trash`) in that
case. The endpoint does not answer 410 for a cursor it does not know, as the first description of the API said: programs that are out there would stop for good.
