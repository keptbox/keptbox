# ADR 0122: The vault from a computer

- Status: accepted
- Date: 2026-12-29

## Context

The vault took files from a phone (ADR 0029) and single files from the web app. Whoever wanted a folder of a computer in it had to pack it into a zip file, and do that
again for each change. The files people most want sealed, such as papers, tax returns and work, are on their computers.

Two ways are missing: a folder put into the open vault by hand, and a folder that is backed up into the vault by itself.

## Decision

### In the web app: folders into the open vault

- A folder is dropped on the open vault, or chosen with **Upload folder**. It goes in with its folders, into the folder that is open. It is sealed in the browser, as
  single files are.
- What is in the vault already, the same by folder, name, size and date, does not go again, and the page says how many those were. So a folder that was cut off in the
  middle is added once more and goes on.
- An upload that was cut off is found again by its folder too, not by name, size and date alone. Before, the same file added in another folder went on with the first
  one's sealed name and landed in the first one's folder.
- The sealed name is made before anything is sent. When it is longer than the server takes, the file is refused in plain words, and nothing of it lies on the server.
- While many files go in, the list is read again every five seconds, not after each file. The page shows thirty of the uploads and how many there are.

### In the desktop program: a folder backed up into the vault

- **Back up into the vault** is a third way for a folder, beside keeping both the same and backing up only. It is chosen when a folder is added, not changed to later:
  what the server has of a folder in plain does not become sealed by a switch, and the program must not look as if it did.
- It works as the phone does (ADR 0029). The vault's password is typed once, on the computer. The computer makes a signing key, writes itself on the vault's sealed list and
  keeps the public key of the vault's drop box, worked out from the vault's key and never taken from the server. The password and the vault's key are forgotten at once.
  From then on it seals each file for the vault while that is locked, and can read nothing in it, not even what it sent.
- It only adds. What is deleted or renamed on the computer stays in the vault. A changed file goes again, and the one before goes to the trash as long as the vault has
  not taken it in; afterwards the vault keeps the newer one itself when it is opened. Deleted in the vault, a file does not come back until it changes on the computer.
- The way is written in the settings twice, as the way and in the folder's number, which no server has. An older version of the program that reads these settings finds
  nothing to send to. It never takes the folder for one to keep in plain.
- Nothing goes whenever it is not certain that this is the vault the files are for: another vault, a changed one, one that opens only in the app, or a list without this
  computer. The window says which it is, and asks for the password where that mends it.

### Seen to be taken off the list

A computer cannot read the list, which is sealed. So the header has the short numbers of those on it in the open (`dropper_ids`: the first 8 bytes of the SHA-256 of
each public key). A dropped name has the same number in the open, so the server learns nothing new. A computer that does not find its own stops and says so. Whoever
changes the list writes them: the desktop program, the web app and the phone app. The numbers are no protection. What a removed device sends is refused by its signature,
as before.

### Deleting only what is one's own

A computer deletes an earlier copy of a file through `DELETE /api/v1/me/vault/items/{id}`, which asks for the SHA-256 of the sealed name it gave the file. Once the vault
has taken the file in, it has another name, and the request is refused. A computer cannot delete by it what the vault made its own.

## Consequences

- The originals on the computer stay as they are, readable to whoever uses the computer. The vault protects the copy on the server. The documentation says so.
- What the server sees is what it saw before: how many files, how large, when.
- There is no search in the vault's files, and no recovery when both password and recovery key are lost.
- A file is on the server for a moment before it has its name. When the program or the computer stops just then, the program names it at the next pass. If its
  settings are lost in that moment too, a sealed file without a name stays in the vault's folder, which nobody can open and which only takes room.
- A version of the web app or the phone app from before this one changes the list without the numbers. A computer that was removed with such a version goes on sending,
  and the vault goes on refusing it.
- Tested against a server that lies (another vault, another box, other bytes, other files in place of ours, a vault of an earlier day), with a line that breaks at each
  step, and by taking each protection out once to see a test fail.
