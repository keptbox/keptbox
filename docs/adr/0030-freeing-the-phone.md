# Freeing the phone only for what the server really holds

Date: 2026-11-09. Status: accepted.

The app can delete photos, videos and watched-folder files from the phone once they are on the server.
That is the one place where the app deletes the only other copy a person may have, so the question is
what counts as "on the server".

The server's `content_hash` is BLAKE3, and it is a record: it says what the file held when it was
written. It says nothing of a file that rotted or changed behind the server's back. So:

- `POST /files/verify` takes SHA-256 and length, and the server reads its own candidates of that length
  from the disk and hashes them now. Nothing recorded is trusted. It answers yes only for a file the
  person can reach: not in the trash, not inside anything in the trash, not sealed in the vault, whose
  bytes the server could not give back as they were. Empty files are refused: they prove nothing.
- This costs reads, so a phone asks a few at a time (20 files or 200 MB), at most 100 per request, and at
  most 16 files of one length are read. A file beyond that is not called safe and simply stays.
- The phone asks twice: to list a file, and again just before deleting it, with the file read again on the
  phone. If the server cannot be reached then, nothing goes.
- Android asks about photos itself, and going back keeps them all. For a watched folder it does not, so the
  app asks; such a folder is picked read-only, and deleting needs that same folder allowed once more.
- Vault-bound folders are left out: what the server holds of them is sealed, not these bytes.

The server is told nothing it does not already hold, and only about the person's own files.

The cost is minutes of reading for a big library, on a page that says how far it has come. Keeping the
wrong answer cheap was not an option here.
