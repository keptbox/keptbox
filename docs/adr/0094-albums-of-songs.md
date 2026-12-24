# 0094: Albums of songs

2026-12-24, accepted.

## The question

Music (ADR 0077) shows the albums the files name. The owner wanted to make albums of their own there, and to put chosen
songs in them, as with photos.

## Decided

An album (ADR 0034) has a kind: `photos`, as all were, or `music`. One table, one set of rules for sharing and for what a
member can reach; only what may go in differs. An album of music takes one's own songs.

- **Order.** Songs have a place: the order they were put in, or arranged to by the owner. Photos go by when they were
  taken, as before.
- **What is left out of Music** (ADR 0047's lists of folders) still plays from an album: the song was chosen by name.
- **The picture** is that of the first song with one, up to four, one of each record.
- **Apps from before** ask for albums without a kind and get those of photos only. They would have shown songs as photos
  that do not open.
- **To a member**, a song does not say the folder it lies in, as a photo does not.

## Not taken

- *Files with a list of songs (M3U) in the user's folders.* They would be there without KeptBox, but every move or rename
  of a song breaks them, and two apps writing one file lose changes. Exporting one is possible later.
- *A table of their own.* Sharing, leaving, disabled accounts and the trash would have needed the same rules twice.
