# ADR 0011: Versions and trash retention

Status: accepted · 2026-11-05

## Context

Versions (kept when a file is replaced) and the trash protect against mistakes, but kept
forever they slowly fill the disk. Nobody notices until the server stops. "Install and
forget" needs both to clean up after themselves, without ever losing something a person
would still expect to find.

## Decision

- **Version history in the web app:** list a file's earlier versions, download any of
  them, restore one. Restoring copies the old content back, and the content it replaces
  becomes a version itself, so a restore can be undone. "Upload new version…" replaces a
  file's content from the web app (WebDAV and rclone already did).
- **Versions are kept for 90 days** (`KEPT_VERSION_DAYS`, 0 = for ever), but **the three
  newest versions of every file are always kept**, however old.
- **The trash empties itself after 30 days** (`KEPT_TRASH_DAYS`, 0 = never), as in other
  drives. The web app says so on the trash page.
- **Version contents are content-addressed and shared:** several versions with the same
  content use one stored copy. Copies are never deleted directly. Rows are deleted, and a
  garbage collection removes copies no version refers to any more (after pruning, or when
  a file is deleted for good). Each copy is checked and removed under the write lock, so a
  replace that is still in progress never loses its copy.
- All of this runs in the hourly maintenance pass, inside the server. No cron.

## Tested

History and restore (including undoing a restore, and that the restored-from version
stays intact), stale revisions refused, other users refused, retention with a moved clock
(seven versions over a week, a three-day limit, the newest three kept, the others' copies
freed), shared copies kept while any version uses them, and trash expiry. Collecting
copies that are still referenced makes two tests fail. A browser test uploads a new
version and restores the old one.

## A file replaced every day (2026-11-08)

A phone folder backup replaces a file of the same name, such as Signal's daily backup of 200 MB, and with
the rules above up to 90 days of those stay: 18 GB of a file that only the newest copy of is wanted. A
watched folder can therefore say how many older copies to keep (none, one, three, or leave it to the
server, the default). After sending a file the app asks `DELETE /nodes/{id}/versions?keep=N`, which only
the owner can, and which refuses without `keep`, so a mistake cannot wipe a history. The space comes back
with the next collection of contents, and going back to a date (ADR 0022) has less to go back to, which
is what was asked for. Not done by default: never lose what someone did not choose to lose.

Sending only the changed parts of a file is not done. A backup like Signal's is encrypted with a fresh
key each time, so every part changes and nothing would be saved, and photos and videos do not change at
all. It would be a lot of machinery for files that do not gain from it.

## Not yet

Versions do not count towards quotas. There is no per-user retention setting.
