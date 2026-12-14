# ADR 0027: Backing up to places, as people really use them

Status: accepted · 2026-11-07. Builds on ADR 0019.

## Context

The first real backup to a cloud ran for ten minutes with nothing to see but "Running…",
and ended in "the backup target is full" with a page of Google's JSON. The Drive was not full. Google
had said `rateLimitExceeded`, and its text mentions a quota, which is what the code looked for. A
place in use could not be removed, restore existed only as a command, and a person had one target.

The cause of the limit was one `rclone rcat` per object. Each process starts from nothing: it finds
its way through the folders again with requests of its own, has no pacing to share with the one
before it, and rcat cannot retry a stream.

## Decision

- **"Too fast" is not "full".** It is looked for first, and gets its own short message.
- **Waiting is part of the job.** The engine waits 1, 2, 5, 10 and 20 minutes and goes on, saying so.
  If the place stays busy the run ends, what was sent stays sent, and a run that failed comes back within
  the hour, not after a day. One that a person stopped waits for its day.
- **Small files go in batches.** Up to 300 files or 256 MB are sealed into a staging folder on the
  server and sent by one `rclone copy`, with pacing and retries. Bigger files go alone: a copy on
  the server would cost more than the requests it saves. Nothing unencrypted is staged. A snapshot is
  only written after everything it names has arrived. Restores come down in batches the same way.
- **People see what happens:** files, bytes, what it waits for, and a Stop that also ends a wait.
- **Room is asked for,** with `rclone about`, kept five minutes, shown per place and checked before a
  run. Providers that cannot say are not held back.
- **One backup per place, as many places as there are.** `backup_jobs` replaces `backup_settings`. A
  disk at home and a cloud are different things, with different folders.
- **A place in use can go.** The server says whose backups stop and asks once more. Nothing on the place
  is deleted. The place is the administrator's to withdraw, the files on it are not.
- **Restore is in the web app,** as a new folder in My files, so that it can never replace anything.
  A backup the server has no key for opens with its passphrase, which is the case on a new server.
  Guessing is limited like a password.
- **Any rclone remote can be a place.** `rclone listremotes` fills a list. Mounting it as a disk would
  work, but rclone talking to the service directly is faster and fails more clearly.

## Consequences

- Google allows only a few new files per second however it is done, so a first backup of many small
  files stays slow. Packing small files together would fix that, and needs a new repository format.
- rclone's default client is shared by everyone who uses rclone, which makes limits come sooner. A
  client ID of one's own helps, and is not offered in the web app yet.
- Vault files come back as files, but a vault also needs what the snapshot's extra part holds, and the web
  restore does not put that back. `kept restore` writes it out.
- The staging folder needs up to 256 MB free on the data disk.
