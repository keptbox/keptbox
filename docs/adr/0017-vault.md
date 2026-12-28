# ADR 0017: The vault

Status: accepted by the owner · 2026-11-06 (no outside expert has reviewed it yet)

## Context

Some files should stay secret even from whoever runs the server, or from someone who gets
hold of its disks or backups. The server must never be able to read them: not their
contents, not their names.

## What it protects against, and what it does not

- **Protected:** a stolen disk or backup, a curious administrator looking at files or the
  database, a leaked database, someone with the account password but not the vault
  password.
- **Not protected: a server that is actively malicious.** The web app's code comes from
  the server. Whoever controls the server can send code that captures the vault password
  the next time it is typed. This limit is the same for every encrypted web app. Native
  apps, later, narrow it.
- **Not hidden:** how many files there are, their sizes roughly (padded since 2026-11-12, see
  below), when they were added, and which account owns them.
- **A device in use:** while the vault is open, its key is in the tab's memory.

## Decision

**Keys.** A random 256-bit *vault key* encrypts everything. It is never stored as it is.
It is wrapped (AES-256-GCM) twice, and the wrapped copies are stored on the server in the
*vault header*:

- with a key from the **vault password**: Argon2id, 64 MiB, 3 passes, 1 lane, a random
  16-byte salt, parameters stored in the header. It runs in pure JavaScript
  (`@noble/hashes`), because WebAssembly would need the CSP weakened and WebCrypto has
  no Argon2. The vault password is separate from the account password, at least 10
  characters;
- with a key from the **recovery key**: 256 random bits, shown once as 52 letters and
  digits, derived with HKDF.

**Lost both: the files are gone for good.** There is no reset, by design. The web app says
so before the vault is created, and asks to confirm the recovery key was saved.

Separate keys for separate uses are derived from the vault key with HKDF-SHA256: one wraps
file keys, one encrypts names. All cryptography besides Argon2 is the browser's WebCrypto.

**Files.** Each file has its own random 256-bit key and a random 16-byte ID. It is stored
as a header (magic, version, file ID, wrapped file key) followed by 1 MiB chunks, each
AES-256-GCM with a 96-bit counter nonce. The additional data binds every chunk to the file ID,
its position and whether it is the last, so chunks cannot be reordered, swapped between files,
cut off or added to. Uses of a nonce cannot repeat: each key encrypts one file once.

**Names.** A file's name, type, size and date are encrypted with the vault key into a *meta*
value kept in the database, together with the file ID, which the app compares with the ID
in the file's header, so the server cannot swap two files' contents unnoticed. On the
server a file is called `<random>.kbv`.

**Storage.** Vault files are ordinary files to the server: nodes in a folder called "KeptBox
Vault" in My files, uploaded with the normal tus endpoints. So quotas, the trash, versions,
backups and sync work without new code, and nothing needs trusting: anything that reaches
them gets ciphertext. The database only adds the header (`vault`) and the meta values
(`vault_items`), migration 0009. Deleting a vault file moves it to the trash as usual.

**Protecting the header.** Losing the header loses the vault. It can only be replaced by
naming the revision being replaced, and the previous one is kept on the server.

**Interrupted transfers.** Uploads behave like ordinary ones: a queue, retries with
backoff, and going on from whatever byte the server has, even inside a chunk, also after
a reload if the same file is added again. To allow that, the browser keeps the wrapped file key,
the upload's address and the sealed name in `localStorage`, which reveals nothing without
the vault. Going on means encrypting a chunk again with the same key and nonce, which is
safe only for identical plaintext. So a sealed hash of the chunks being sent is stored
before they are sent and compared on resuming; if they differ the upload is abandoned and
starts over with a new key. A file that is complete but whose meta could not be stored is
finished on the next unlock. Downloads go by range, with retries.

**Locking.** The vault key lives in a variable in memory. A reload, closing the tab or the
Lock button forgets it, and it locks itself after 15 minutes without use, though not during
an upload.

## Not yet

- Sharing and search inside the vault: neither exists, and both need new designs. Files are downloaded to be opened.
- Large files: encrypting streams, but decrypting builds the whole file in memory before
  saving it, so browsers may fail on files of several GB.
- Vault files can be seen, as `.kbv` files, in WebDAV listings by path and in the trash.
- Mobile and desktop apps: the format is documented here so they can read it.

## Tested

`e2e/vault-crypto.spec.ts`: password, recovery key and wrong keys; new password; recovery
key encoding; files of 0, 1 and around 1 MiB and more; no plaintext left and no two sealed
files alike; a flipped bit, swapped, cut, repeated or added chunks; chunks from another
file; another vault; names. `e2e/vault.spec.ts`, in a real browser against a real server:
create, upload, download, reload, wrong password, recovery, a changed file, two files'
contents swapped by the server, rename, trash, a connection that breaks, a server that keeps only
part of a request, a reload in the middle, a file changed in between with the same name, size and
date, cancelling, and a broken download. It also reads **every file in the server's data
folder**, database and write-ahead log included, and finds neither the file's text, its name,
the vault password nor the recovery key. Removing the check that contents belong to their
name makes the swap test fail. API tests cover whose header and items they are, and that a
stale write cannot replace a header.

An outside review of the cryptography is needed before anyone relies on it; the web app
labels the vault experimental until then. Not tested: files over a few MiB in a browser,
Firefox, Safari, phones (Argon2 in JavaScript may take long there).

## The Android app

The app has the same format in plain Dart (`mobile/lib/vault.dart`, packages `cryptography` and
`unorm_dart`), with no native code, so what the tests run is what the phone runs. It is slower
than native AES on big files; how much has not been measured on a phone.

**Proved compatible, both ways, with the web's own code** (`mobile/tool/vault_web.mjs` runs
`crypto.ts` in Node): files the web sealed open byte for byte in Dart (`test/fixtures/vault`,
including a password that needs NFKC, an empty file and one of exactly 1 MiB); files Dart sealed,
at the sizes around the chunk border, open with the web's code. On a real server the web's code
made a vault and a file, the app opened it and added one, and the web's code opened that.
Node's WebCrypto stood in for a browser's; the same steps have not been done by hand in a
browser and on a phone.

**One difference, on purpose.** The app seals a whole file into a temporary encrypted copy, and
the upload sends those fixed bytes. So going on after an interruption never encrypts anything
twice, and needs no sealed check. It costs free space of the file's size for a moment. An upload
does not go on after the app is closed; the web's does.

A file being viewed is decrypted into the app's cache, and another app reads it from there. It
is removed when the vault locks: on leaving the screen, on going to the background, or after 15
idle minutes. While another app shows the file the vault stays open, so that file stays until
the vault locks. Dart cannot promise to wipe a key from memory: the vault key is zeroed, but
copies made by the libraries may stay until they are reused.

If the name cannot be stored after four tries, the upload is reported as failed and the sealed
file stays on the server without a name, in the "KeptBox Vault" folder. The web retries this on
the next visit; the app does not.

## Moving files in and out

Added 2026-11-06. Files of My files can be moved in, and vault files out, in the web app and the
Android app. All of it runs on the client: the server sees a download, an upload and a delete.

**In.** The chosen files wait for the vault to open, so the unlock screen stays the only one;
leaving without opening drops the choice. Each file is fetched, sealed, uploaded, read back from
the server, opened, and compared with what was fetched. Only then does the original go, and it goes
for good: in the trash it could still be read, and this has to be the safest way. It passes
through the trash, which is asked for the revision seen at the start, so a file changed in the
meantime stays where it is, and there are two. If the check fails the copy goes and the original
stays. Reading back costs a second transfer of the file, on purpose: the move ends in a delete.
Name, type and date go with the file. Folders do not move, as the vault has none yet.

**What a move cannot undo.** The server had the file. Backups and daily copies of the database
made before the move keep it until they expire. On a phone, the copy kept for opening a file is
removed, but thumbnails in the image cache stay until the cache clears them.

**Not among My files.** The "KeptBox Vault" folder and its `.kbv` files are left out of folder
listings, search, recent files and activity (`notVault`). They stay ordinary files for backups, the
quota and the trash, where a deleted vault file still shows with its random name.

**Out.** The other way round: the vault's copy goes to the trash only once the server gives back
the same bytes, and otherwise what was uploaded goes instead. The file goes to the top of My files,
under a free name, and the server can read it again, which the app says first. It keeps its date
through the upload's optional `mtime` metadata (migration 0016).

**Deleted for good.** Testing this showed the file's text and name stayed readable in the database
files after a delete, so a delete now really removes them, for every file and not only moved ones:

- `secure_delete` overwrites what is deleted from the database;
- the search index is written anew after a delete, so that its words are nowhere in it. Until migration
  0041 they were overwritten one by one within the delete (ADR 0053);
- the write-ahead log is emptied after a delete, and at every housekeeping in case a long read held
  that up;
- the file's thumbnails and old versions go with it.

Since ADR 0053 this happens in the background, right after the delete: within a second for a file, longer
for a trash with many.

This holds for what the server writes. It does not reach the disk below it: file systems and SSDs
may keep old blocks, and only disk encryption covers that. Free pages from before this change stay
until they are used again.

**Tested.** In a real browser against a real server (`e2e/vault.spec.ts`): moving in once the vault
opens, leaving without opening, and then finding neither the text, a single word of it, the name
nor the thumbnail in any file of the data folder, a copy the server changed, a download cut short,
a file changed in the meantime, what comes back different on the way out, and the date. In Dart (`test/vault_test.dart`) the same against a fake server, and that nothing readable
stays in the vault's temporary folder. Comparing the bytes only matters if the client sealed
something else, as the server cannot make a changed copy open: Dart tests that with a vault that
seals the wrong file, the browser tests do not reach it. On the emulator with the demo server:
creating a vault with a file waiting, and moving a file out. Files of many GB have
not been tried; the web app holds a moved file in a Blob.

The app offers the move under My files, not in the lists of one kind (Photos, Documents) reached
from the home page.

## Folders

Added 2026-11-07. A folder is an empty sealed file of the type `application/x-keptbox-folder`, and
an item's sealed meta has an optional `folder`, a path such as `Trips/2024`, empty at the top. So the
file format and the server stay as they were, and the server learns only that there is one more small
file, nothing of the names or the shape of the tree. Renaming or moving a folder rewrites the meta of
all it holds, one request each: slow for thousands of items, and cut off halfway it leaves those items
under the old path, where they stay readable and can be moved by hand. Old clients show a folder as
an empty file. Trashing a folder trashes all it holds; restoring from the trash is per file.

## Backing up into the vault

Added 2026-11-07, on the phone. A backed-up folder can be marked to go into the vault, under
`Backups/<folder>`. Only an open vault has the key, so these folders are sealed when the vault is
opened, not in the background, and the background backup leaves them alone. Backing up unattended
would need a public key that can seal but not open: that changes the design, and is for after the
outside review.

## Thumbnails

Added 2026-11-07. Showing a grid meant fetching and opening each picture whole. Now the first time a
picture is opened that way a small JPEG of it is sealed as a file of its own, of the type
`application/x-keptbox-thumbnail`, named after the `file_id` of what it shows, and later views fetch
only that. The list leaves these out, and they go to the trash with their file. Cost: the server can
count one more small file per picture, and could guess from its size that a file is a picture.

## The phone's own AES

Added 2026-11-07. Plain Dart is slow on big files, so on Android the chunks go through `javax.crypto`
(`VaultCipher.kt`), which has hardware behind it. The format is the same: keys, the header and every
check stay in `lib/vault.dart`. Before it is used, each time the vault screen opens, `trustCipher`
proves it on this phone: it must give the very bytes Dart gives, open them, and refuse a changed
byte. If not, Dart goes on doing the work. The file's key passes through the JVM's memory for the
call and the array is zeroed afterwards, though the copies a JVM makes cannot be promised gone.
Seen on the emulator: the check passes and files sealed by Dart open. Speed on a real phone has not
been measured.

## A passkey for the vault, on the web

Added 2026-11-07. A passkey can open the vault in the browser, by WebAuthn's PRF extension: the
authenticator gives 32 secret bytes for a stored salt, HKDF makes a key of them, and that key wraps the
vault key in the header's `by_passkeys`. The server stores the credential ID, the salt and the sealed
key, and cannot open it: it never sees the PRF output. It proves nothing to the server either, so no
sign-in or challenge of the server is involved. A changed entry fails its AES-GCM tag and opens nothing;
a server cannot plant a key of its own, as it does not know the PRF output.

The password and the recovery key stay as they are, and changing the password leaves passkeys working:
they wrap the vault key itself. Whoever holds the passkey and its PIN or finger can open the vault, so
it is only as strong as that device: it is a choice, off until made. Browsers and authenticators without
PRF are refused with a message. Tested with a virtual authenticator in Chromium only: a real passkey,
Firefox and Safari have not been tried. The app keeps the field and uses its own fingerprint unlock.

## A link to one vault file

Added 2026-11-07, before the outside review, so it shares the vault's
experimental label. A vault file can be sent to someone with no account. An ordinary share link points
at the sealed file, with its password, end and limit, and the server serves the sealed bytes as it
would anything else. What opens them goes after the # of the address, which browsers send to no
server: the file's own key, its name, type and size (`#v1.<key>.<meta>`, base64url, both clients make
the same line). The page reads it, fetches the sealed file once, and opens it in the browser. The
server has the token and the sealed bytes; the key is stored nowhere.

A key opens that one file: each file has its own. Everything else stays as it was: chunks are bound to
the file and to their place, so a changed, cut or swapped file opens nothing, and the size in the link
must fit. The address comes from whoever sent it, so nothing in it is trusted. It is parsed strictly,
only jpeg, png, gif, webp, mp4 and webm are ever shown, by an img or a video element, and all else
is only saved: a blob opened in a page would run as this site.

**What it does not protect.** Whoever has the whole link can read the file, and so can anyone who sees
it on the way: a chat that is not end-to-end encrypted, a shared clipboard, a browser's history.
A server that turns malicious can send a page that reads the # and passes it on, the same limit as
for the web vault itself. Turning a link off stops the server serving the file, but a key cannot be
taken back: a second link to the file carries the same key, and whoever kept a copy of the sealed
file can still open it. Decrypting holds the file in memory, so very large files may fail in a browser.

Browsers only give a page WebCrypto over https or on localhost. So over plain http, a home address for
one, neither the web vault nor these links can open, and both say so instead of failing as a wrong
password or a damaged file. The app has its own crypto and works at any address.

In Shared links these show as "A file in the vault", with no Copy: their key is not there. The link
is made again from the vault, where the file's key can be read. Links now say the server's public
address in full when it has one, as one made over a home address would lead nowhere.

## Search

Added 2026-11-07. Names are only known inside the open vault, so a search runs there, over all folders,
and what is typed goes nowhere. Case and accents do not count, nor Turkish dotted letters. It finds
names only: not words in files, and not what is in a picture. Those need an index of their own, sealed,
and for pictures a model on the device.


## Later (2026-11-07): moving in without reading it all back

A 1.5 GB move took 8 minutes on a real phone: it downloaded the file, uploaded the sealed copy,
then downloaded the sealed copy again to open and compare it, three times the file over the network.

- **The check is now in two halves, with the same strength.** The sealed file is opened here, on the
  phone, and compared with the original's bytes; then the server's SHA-256 of what it stored
  (`GET /nodes/{id}/sha256`, owner only, reads the stored file) must equal the SHA-256 of that sealed
  file. Together: the server holds bytes that open to the original. Only then is the original
  deleted for good. The server's own hash is BLAKE3, which phones lack, hence a SHA-256 on request;
  the phone computes it with Android's `MessageDigest`, Dart's if that fails. A wrong hash on either
  side can only stop a move, never let a bad copy through.
- **A copy already on the phone is used** (kept offline, or opened before, of this very revision and
  size): then nothing is downloaded at all.
- A move reports how long its parts took (download, sealing, upload, check), so a slow one can be
  told apart: the network or the phone. It goes on with the app in the background, in a notification
  that does not show the file's name, and the vault locks when it ends.
- A picture is made while the file is here unsealed (a photo made smaller, a video's frame, a PDF's
  first page) and sealed beside it, on adding and on moving in. Videos and PDFs had none before.
- The web does the same (2026-11-07 later): it makes the sealed file again from the same key, opens each chunk,
  and compares its SHA-256 with the server's.

## Later (2026-11-07 evening): starting over

Someone who lost both the vault password and the recovery key can open nothing in the vault, and nobody can help.
What is left is to start over: `POST /me/vault/delete` asks for the account password again (limited like a sign-in,
so a session left open is not enough), then every sealed file of the account and the vault folder go through the
trash and are purged, and the header is removed. The apps offer it only under the recovery key ("Lost the recovery
key too?"), after saying that everything in the vault goes for good.

## Only in the app (2026-11-12)

The web app's code comes from the server, so a server taken over can send code that captures the
vault password; the app's code does not come from the server. An owner can choose that the vault
opens only in the app: the server then gives browser sessions no header (nothing to try passwords
against, also with a stolen session cookie) and refuses their writes to the vault (header, names,
starting over). On from anywhere, off only with the app's token. It does not stop a server taken over
from showing a fake page; it teaches that the vault password is never typed into a browser.

The owner decided on the same day that the server never seals files itself, not even with a public
key: what goes into the vault is sealed on the owner's devices only. A move into the vault states
that the server has had the file, and deletes its old versions at once.

## Later

Backing up while the vault is locked: ADR 0029.

## Later (2026-11-12): sizes padded (K509)

A file is sealed at a rounded size, so the server learns little from it: at least 256 bytes, then
PADMÉ (the size rounded up by at most 6.25 % with that floor; a size leaks only O(log log) bits of
itself). Zeros
fill the rest, inside the encryption, so they are checked with the rest; the real size stays in the
sealed name as before. The format is otherwise the same: the opener tells a padded file from one sealed
before by its sealed size, which is either `sealedSize(size)` or `sealedSize(paddedSize(size))`, and
anything else is refused; a padded file cut to the unpadded length fails its last chunk. So names,
links and files sealed before all stay as they are, and nothing needs to be sealed again. The same
function in `mobile/lib/vault.dart` and `web/src/lib/vault/crypto.ts`, tested against the same numbers
on both sides; the phone's AES (VaultCipher.kt) fills the zeros itself and is checked against Dart's,
padding included, before it is used. An app older than this cannot open a padded file: both clients
come from the same server, and a phone updates its app.

## Which sessions are the app's (2026-11-13, review F1)

"Only in the app" first went by how a request carried its token: a Bearer header meant the app. A
browser's session cookie copied into a Bearer header passed, and so did a session the app got through
the server's page (a passkey sign-in, which a stolen browser session can also start). Now each session
has a kind (migration 0030): it is the app's only when the app itself signed in, which the server tells by
the app naming itself in its User-Agent and sending neither `Origin` nor `Sec-Fetch-Site`, which browsers
add to every POST and a page cannot remove. A session the app got through the server's page starts as
not the app's; typing the account password once in the app (`POST /auth/app-confirm`, limited like a
sign-in) makes it so, and only for a session the app started (its User-Agent then, which a page cannot
set): a browser's session never becomes the app's, whoever sends its token with the password. A session
sent as a cookie is never treated as the app's, whatever its kind. Sessions made before by the Android
app keep working: the migration marks them by their User-Agent, which also marks the few the app got
through a passkey before this change. Signing out and in again on that phone ends that.

Tested (API, `TestVaultOnlyInTheApp`): a browser's cookie sent as a Bearer token gets no header, cannot
write one and cannot be confirmed; the app's passkey session gets none until confirmed, then does; a wrong
password, or a request with a browser's signs, confirms nothing; the app's token sent as a cookie gets no
header. Six mutation checks, one per guard, each fails the test. Not tried on a real phone yet.

## Every chunk hashed on the web (2026-11-13, review F3)

A resumed upload in the browser checked only its last batch, from a second read of the file, and not
at all on a retry within the same visit; a server naming an earlier offset had earlier chunks sealed
again from the file as it was then. Now each chunk is read once, its SHA-256 taken from that very
buffer, and it is encrypted only if no other hash was recorded for that index under this upload's key;
the hashes (36 bytes a chunk) are sealed with the meta key and kept with the pending upload before
anything sealed from them leaves. A differing hash abandons the upload and starts over with a new key.
An upload left by an older build starts over once. The app was not affected: it seals into a
temporary file once.

Tested: the hashes round-trip and open in no other vault and under no other label
(`e2e/vault-crypto.spec.ts`); in a browser, a file changed between two visits starts over, and so does
one whose server names an earlier offset after a reload while only the first chunk changed
(`e2e/vault.spec.ts`). Two mutation checks (no comparison; hashes not kept): each fails the run.

## A new recovery key, and what a new password does not reach (2026-11-13, review F2)

The vault key never changes: a new password or recovery key wraps the same key again. So an old header
with the old password (or the old recovery key) opens the vault for good, files added later included.
The server's safety copy (`previous_header`) was exactly such a header; both apps now write the new one
twice, so the live database holds no old wrap. "New recovery key" (both apps, vault open) wraps the
vault key under a fresh key, shows it once, and pushes the old one out the same way. What neither can
reach: copies of the server's data made before (daily backups, a disk copy). Whoever has one of those
and the old password, or the old recovery key, can still open the vault. The change-password screens say
so. Real re-keying (a new vault key, every file sealed again) is not done.

Tested: the new key opens and the old one does not, the password stays (`vault-crypto.spec.ts`, Dart
`vault_test.dart`, which also checks the header is written twice); in a browser the new key is shown
once, the old one is refused and the new one opens (`vault.spec.ts`).

## An older header is said (2026-11-13, review F10)

A server can hand out an older header (a rollback, or a removed phone's dropper key put back). Each app
now remembers, per account, the highest header revision it has seen and that header's SHA-256 (the
phone's settings; the browser's localStorage), and says so when the server offers a lower revision, or
another header at the same one: on the vault's unlock screen, before the fingerprint is used. Starting
the vault over sets the revision back to 1, so the notice offers "I know why, carry on", which takes the
header as it is now; starting over on the same device forgets what it saw. It cannot help a device that
never saw the newer header, nor stop someone with the server's data and an old password (see review
F2 above).

Tested: Dart (a lower revision, another header at the same revision, a newer one taken, carrying on);
e2e (a server answering one revision lower shows the notice; carrying on and a newer header clear it).

## What the app-session check rests on (2026-11-13, sharing review A2 and A4)

The second review read the F1 fix again. The session kind keeps a browser's own session from ever
counting as the app's, but it is not a secret: any program can name itself `KeptBox ` and send no
`Origin`. A page cannot, because browsers add `Origin` to every POST (some let a script set the
User-Agent, so that part alone would not hold). What guards the vault header against someone with a
stolen browser cookie is the account password asked by `app-confirm`, and now the second factor as
well when it is on (it was a way to an app session without the code). An account without a password
passes no such check at all (`ErrNoPassword`), so the planned OIDC accounts will need another proof
before they can confirm the app or start the vault over.

## The recovery key on the phone's clipboard

2026-12-28: from Android 13 on what was copied shows in the corner of the screen, and some keyboards keep it. The recovery key, and a WebDAV
password ([ADR 0009](0009-webdav-and-app-passwords.md)), are copied with Android's mark for secrets now (`copyText` in the app): dots in the
corner, and keyboards that heed the mark leave it out. Chosen by hand it is copied the same way, and the menu has only *Copy* and *Select
all*, not the other apps that would take a text. A browser has no such mark; there it is as before.

Tested: both buttons, the text chosen by hand, and copying where the phone knows no mark; seen on Android 16 (dots for the password, the
address as it is) and pasted there. Not tried: what the keyboards of Samsung and others keep.

## No "Experimental" label any more

2026-12-07: the label frightened people more than it told them. The web app no longer shows it. That no outside party has
audited the vault is said where people read about it: in the documentation's pages on the vault and on security, in SECURITY.md and in the README.
Nothing about the encryption changed.

*The vault's folder is only the one at the top of My files, and an earlier backup that a newer one takes the place of goes to the trash in the web app too, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
