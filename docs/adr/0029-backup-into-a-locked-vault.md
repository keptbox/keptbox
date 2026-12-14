# 0029: Backup into a locked vault

Status: accepted 2026-11-07, and built on 2026-11-08 in a simpler
form than first written (see "What changed while building"). Not reviewed from outside yet: the outside review of
the vault (ADR 0017) must include this.

## Context

Backing up a phone folder into the vault only works while the vault is open (ADR 0017, "backing
up"), because sealing needs the vault key, and the vault key exists only while someone has typed the
password. That is of little use: a vault is locked nearly all the time.

Two things are needed: the phone must be able to seal for the vault without the vault key, and the
vault must still know that what turns up in it came from the owner's own phone. Today the second is
free: only a holder of the vault key can make something that opens. A public key gives that up:
anyone who has it, the server included, could make files that open.

## Decision

**A drop box key pair, derived, not stored.** The vault key derives (HKDF-SHA256, info `KBV1 drop box`) a 32-byte
X25519 private key. Nothing new to keep or lose: the recovery key brings it back with the vault key.

**The phone remembers the public key itself.** A phone is given the drop box's public key once, while the vault is
open on it, computed from the vault key, and keeps it with its signing key in the phone's keystore. It is never
read from the server. Otherwise a server could hand out a public key of its own and read everything dropped.

**Phones that may drop, named inside the vault.** Each phone that is to back up while the vault is locked makes an
Ed25519 key pair; the private key stays on the phone. While the vault is open, its public key and a name are added
to `droppers`, a list sealed with the meta key and kept in the header. The server can read neither and cannot add
to it. A phone can be removed from the list while the vault is open, on any device.

**A dropped file is an ordinary sealed file.** The chunks are exactly as in KBV1: a fresh file key, the same nonces
and additional data, the same size. In the header the slot of the wrapped file key is zeros, since nothing there can
be wrapped without the vault's keys. All sizes and offsets stay as they are, and the code that reads files does not
need another format.

**A dropped name.** The meta value is `d1.` followed by the base64 of: a fresh ephemeral X25519 public key (32
bytes), the phone's key ID (first 8 bytes of SHA-256 of its public key), the sealed JSON, and an Ed25519 signature (64
bytes). The JSON is the usual meta (file ID, name, type, size, date, folder) and `file_key`, the file's own key. It
is sealed with AES-256-GCM, label `KBD1 meta`, under HKDF(X25519(ephemeral, drop box), salt = ephemeral public key ‖
drop box public key, info `KBD1 meta`). The signature covers `KBD1 meta signature`, the drop box public key, the
ephemeral key, the key ID and the sealed JSON.

**Opening.** A client takes a `d1.` value only if the key ID names a phone in `droppers` and the signature checks;
otherwise it is listed as unreadable, as a wrong key is today. Then it **adopts** it: the same JSON is sealed with the
meta key as any other meta and written back, and from then on nothing about it differs. A meta with `file_key` opens
its file with that key, and the file ID in the header must match as always. So a phone removed later takes nothing
with it: what it dropped before stays readable, and what it drops afterwards is refused. Of files dropped under one name and folder only
the newest stays at adoption. A file put in the vault any other way is not touched by a dropped one of the same name:
a stolen phone must not be able to wipe a file by naming it.

## What changed while building

The first version added a `KBD1` file format with its own header, signature and key ID, and an open rule that checked
each file against `droppers`. That had two faults: every client needed a second header size in every place it reads
a file, and removing a phone would have made all its earlier files unreadable. Keeping the file's key in the meta
fixes both, and nothing is lost: the chunks are authenticated by the file key and bound to the file ID, the file key is
in a value only the phone could sign and only the vault can read, and after adoption in one only the vault can write.

## Consequences

- The server, holding nothing, cannot make a file that the vault shows as the owner's: it has no phone's signing key.
  It can still withhold or delete files, as before, and hand out an old header, which could bring a removed phone back
  to the list until the next change of the header. That needs both the server and that phone.
- A stolen, unlocked phone can drop files into the vault until it is removed from `droppers`, but it cannot read the
  vault: dropping needs no secret of the vault, and the phone keeps none.
- What a phone dropped is readable by nobody but the vault, also not by that phone afterwards. The file key is
  forgotten once the file has gone.
- Until the vault is next opened, a daily backup of the same name piles up, each a file of its own: the phone cannot
  see what is in the vault. Opening it clears them.
- No small picture of a dropped file until someone makes one, as for any file sealed without one.
- Clients from before this do not understand `d1.` and list such items as unreadable; nothing is damaged.
- Adds X25519 and Ed25519. The app has both in `package:cryptography`; the web uses `@noble/curves`, by the author of
  the `@noble/hashes` already used for Argon2, because WebCrypto has them only in recent browsers.
- Tests: a name signed by an unknown or removed phone, a changed signature, ephemeral key or box, a value sealed for
  another vault, a meta naming another file, the server's own public-key attempt; mutation checks; the app's
  fixture opened by the web's code.

## Two choices after the review (2026-11-13, review F5 and F6)

- **A phone drops only into its own folders.** Each phone on the list now carries the vault's folders
  its backed-up folders go to (`folders` in the sealed list). A drop outside them is not taken in: it
  stays as it is and counts as unreadable, so a stolen phone cannot put files anywhere else in the
  vault. The list can only change with the vault open, so the phone brings its folders up to date once
  per opening, before its drops are taken in; a folder added while the vault is locked waits until
  then. A phone added before this change has no list and drops anywhere until it opens the vault
  itself. Both apps check it (`dropAllowed`).
- **No names of what went into the vault, outside it.** The phone no longer keeps or shows the names of
  what a folder sent into the vault: not in the notification, the list of what was sent (now "12 files
  sent to the vault"), or the log. Names kept by older builds are removed when the list is next read.
  What it does keep is which of its own files it has sent (their paths on the phone), or it would send
  them again.

Tested: Dart (a drop outside the given folders refused and not adopted, then taken in once the places
include it; an older entry drops anywhere; places compared without order; nothing of a name reaches
the list of what was sent); the web opens the app's drop only within the given folders. Two mutation
checks fail them.
