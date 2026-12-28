# ADR 0008: Accounts, quotas and disk protection

Status: accepted · 2026-11-05

## Decision

- **Administrators** create accounts (no public sign-up; setup only creates the first
  admin). They can change a person's name, email, role and quota, reset their password
  (signing them out everywhere), and **disable** an account. A disabled account cannot
  sign in, its sessions end immediately and its share links stop working. Its files are
  kept. A login reports "disabled" only after a correct password, so it does not reveal
  which accounts exist.
- **Deleting an account** deletes its files, trash, versions, links and sessions for good.
  So it is a separate action from disabling: the web app asks twice, the second time for
  the username typed, and the server refuses without that username. Nobody can delete
  themselves. The database commits first; only then the folder is moved aside in one step
  and removed, so a failure leaves the account whole, and a new account of the same name
  never finds the old files. Before deleting, people can download all their files as one
  zip from the account menu (`/me/export`, streamed, nothing stored).
- **No lock-out:** admins cannot remove their own admin access or disable themselves, and
  the last active admin cannot be demoted.
- **Quotas** count all of a person's files, including the trash (as other drives do), plus
  what running uploads still have to send. The check happens when an upload starts, under
  the same lock that registers the upload, so concurrent uploads cannot exceed a quota
  together. Old versions are not counted yet.
- **Disk protection:** an upload is refused (HTTP 507) if it would leave less than 512 MiB
  free on the data disk, counting running uploads. A full disk would stop SQLite from
  writing and turn a nuisance into an outage.
- **Upload links** can be capped (default 1 GB in the web app). What they received is
  counted in the transaction that commits each file.
- People **change their own password** with the current one. Their other sessions end;
  the current one stays.
- **Guessing passwords** is slowed in memory, without an external service: sign-ins are
  limited per client and account (10 per minute) and per client (60 per minute, also
  for starting a passkey sign-in), password changes per client and account, share-link
  passwords per client and link, failed WebDAV sign-ins per client. A *client* is an IPv4
  address or an IPv6 /64, since one home or server usually gets a whole /64 and could
  otherwise take a fresh address for every attempt. Behind a trusted proxy it is the last
  `X-Forwarded-For` entry, the one the proxy added. At most four Argon2 computations
  (19 MiB each) run at once, whoever asks; the rest wait, so many clients at once cannot
  exhaust memory. Idle limiter entries are collected at most every 10 seconds.
  (IPv6 /64, the Argon2 cap and the collection interval came from the security review of
  2026-11-05: before, every new address was a new client, nothing bounded parallel
  hashing, and 30,000 new clients cost 11 s of CPU under the limiter's lock.)

## Consequences

- Files added on disk outside KeptBox can exceed a quota: the administrator put them
  there. Uploads are refused until usage is back under the quota.
- Versions and thumbnails use disk space not shown in quotas. The disk reserve still
  protects the server.

*Room is held while something is on its way in, and an address the account is signed in from goes on when others used up its tries, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*

## A quota made smaller during an upload (2026-12-27)

Whether a file fits was asked before its first byte. A big one is on its way for hours, and went on to its end though an administrator had made the quota smaller than it meanwhile.
The server now asks again every five seconds, and once more as it puts the file in its place, when nothing else can come between: of several
on their way as many get there as fit. What has no room any more ends there, the half of it is deleted at once, and
the person reads that their space is full. The same goes for a person's limit on a disk (ADR 0044), for the limit of an upload link (ADR 0007), and for copies, unpacking and
WebDAV. Nothing that is there already is deleted by a smaller quota.
