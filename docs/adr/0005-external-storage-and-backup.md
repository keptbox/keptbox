# ADR 0005: External clouds are backup targets, not storage

Status: accepted · 2026-11-05

## Context

People ask to connect the clouds they already use. There are two very different
things behind that:

1. **Use another cloud as KeptBox's primary storage** (Nextcloud's "External Storage").
2. **Keep an encrypted copy of my data in another cloud**, so that a dead SD card or disk
   does not mean lost files, and so that the other provider cannot read the data.

## Decision

1. **No external clouds as primary storage.** It is the most complained-about Nextcloud
   feature (API quotas, latency, expiring tokens, half-finished folders), it would break
   "your files are plain files on your disk" (ADR 0001), and it would force the sync
   engine to answer "where is this file right now?". Primary storage stays: local disk,
   anything mounted (SMB/NFS), and later an S3-compatible bucket the user owns.
2. **Encrypted backup to other clouds is a planned optional module** (phase 3, beta):
   - Content-addressed: backup objects are named by the BLAKE3 hash KeptBox already
     keeps for every file, so unchanged or duplicate files are never uploaded twice.
   - Client-side encryption: file contents and names are encrypted before they leave the
     server; the provider sees only random-looking objects. The database is backed up
     encrypted next to them. The key is derived from a recovery passphrase the user keeps.
   - **Providers through rclone** (MIT, Go, 70+ backends: the usual clouds,
     B2, S3, SFTP). The rclone community follows provider API changes
     so we do not. rclone is downloaded on demand as a separate component, not linked in.
   - **Restore is a first-class feature with its own tests**: a backup that cannot be
     restored is not a backup. Restore into an empty server is exercised in CI.
   - The user connects their own account; we never hold their data or credentials.
3. **No plugin system.** Third-party plugins are the main reason Nextcloud upgrades
   break. The core stays one small binary. Heavy features are *optional modules we
   maintain*, shipped as separate containers or components: ML search, office editing,
   backup, hardware-accelerated video transcoding. For everything else there is a stable
   API and webhooks, which cannot break our release cycle.
4. **The server adapts to its hardware without configuration.** On a Raspberry Pi,
   transcoding is off, previews are generated on demand with few workers. On a big
   server more is enabled. Settings exist for overriding, but defaults are right.
5. **Databases:** SQLite is the only supported database today (20,000 files scan in
   seconds). PostgreSQL support is planned for large multi-user installs, towards 1.0.

## Consequences

- We maintain one backup engine, not N storage drivers.
- Users get a plain answer to "what if my disk dies?" and to "I don't trust Google":
  back up to it, encrypted.
- The restore tooling and key management are real work and must ship together with the
  backup feature, not after it.
