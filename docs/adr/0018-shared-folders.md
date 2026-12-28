# ADR 0018: Shared folders

Status: accepted · 2026-11-06

## Context

Wanted: folders people work in together: everyone in one can see it, add to it and
delete from it, each other's files included. Sharing with accounts so far is view and
download only (ADR 0015). All of the drive assumes one owner per node, down to the paths on disk.

## Decision

- **A shared folder stays a normal folder in its owner's tree,** on the owner's disk. A row in
  `shared_folders` (migration 0010) makes an account a member. Moving the folder or the
  scanner need nothing new. Its files count towards the **owner's** quota.
- **Inside it a member acts as the owner.** The API swaps the acting user for the owner, so
  uploads, previews, versions and the trash behave as they do for anyone. This is powerful,
  so it has two rules. It is applied **route by route** (`s.shared(...)`), never everywhere.
  And any handler that takes more node IDs than the one in its path (a move's target,
  compress, zip) must check them with `inScope`. New routes are closed to members by default.
- **What members can do:** everything inside: read, upload, new folders, rename, move
  within the folder, delete, versions, restore.
- **What only the owner can do:** rename, move or delete the shared folder itself, manage
  members, make share links, and delete for good.
- **Deleting is safe by design:** a member's delete goes to the trash, and everyone in the
  folder can see what was deleted from it and restore it. Items leave the trash for good only
  by the owner or after the retention time, so one member cannot destroy another's work
  for good. Versions are kept as usual.
- **Members see nothing above the folder:** the path starts at the shared folder.
- **Ending it:** the owner removes a member, a member leaves, the folder goes to the trash,
  or the owner's account is disabled. Each ends access at once.
- **Live updates** reach members. They say only that something changed, in any of that
  owner's files; a member refreshes what it can see.

## Not yet

- Who did what: the journal does not record which member made a change.
- Read-only members. ADR 0015's link covers viewing.
- Shared folders over WebDAV, in search and in the type pages.
- Moving a member's own files in: they have to be uploaded, because a move between owners
  would have to change the owner on disk.

## Tested

API tests: a member works inside; a member cannot reach anything outside through any route,
including a move target, compress and zip lists, uploads and the trash; a stranger gets
nothing, not even someone's upload in progress; only the owner changes the folder itself;
membership ends in each of the ways above. Nine mutation checks, one per guard. One survives:
without the trashed-folder check in `SharedScope` the tests still pass, because the drive
refuses anything below a trashed folder anyway. e2e with two accounts: add, delete, restore.

## Roles and My files (2026-11-13, K603)

Two people who share a folder need a choice of what each may do.

- **Three roles.** *View* stays ADR 0015's link for one account. A member *adds*: reads, uploads and
  makes folders, but renames, moves, replaces, restores and deletes nothing (migration 0031,
  `can_change = 0`). A member who *adds, changes and deletes* has everything above. The server checks
  the role on every request: the changing routes go through `sharedChange`, and an upload that would
  replace a file (`on_conflict=replace`) is refused to someone who only adds. Adding someone already in
  changes their role. Left open to them on purpose: putting a preview picture (`PUT .../thumbnail`),
  which the app does for the videos it uploads; it changes no file. The apps still show the change
  actions to someone who only adds, and the server's refusal says why.
- **Nothing lands in the other person's files by itself.** A shared folder shows under Shared with me.
  The member may choose "Add to My files" (`in_my_files`, theirs alone to set): it then shows at the
  top of their My files with the people mark, still the owner's, still counted to the owner. Leaving,
  or the owner ending the share, takes it away with the membership; nothing is copied.

Tested (API): someone who only adds can upload and make folders, and is refused renaming, moving,
deleting, restoring from the trash, bringing back an older version and replacing; changing the role
takes effect on the next request and keeps "Add to My files"; that choice is the member's alone and
ends with the membership. Eight mutation checks, one per guard, each fails the tests. Not tried on a
real phone yet.

## Four tick boxes (2026-11-14, K712)

The owner found two roles too few. What a member may do besides looking is now three rights of its own
(migration 0033): **add** (files and folders, a zip made there, the first preview of their own upload),
**edit** (rename, move, replace a file by uploading over it, an older version back, replacing a
preview) and **delete** (to the trash, and back from it). Viewing is always there: a member who may do
nothing else still sees the folder, which a link for one account (ADR 0015) does for a single file. The
server checks the right on every request (`sharedWith`). Members made before keep what they had; an
older client that sends only `can_change: false` still means "adds only". With shares of nested folders
to one person the scope is the outermost and the rights are what any of them allows. Both apps show
four tick boxes for someone new (view and add to start with) and for each person in.

Tested (API): each right alone (looking only refuses a folder, an upload and a rename; editing renames
but neither adds nor deletes; deleting trashes and restores but does not rename; adding makes a folder),
and an older client's request. Widget test and the two-account e2e for the tick boxes.

## Shared with me, used as one's own (2026-11-14, K713 to K718)

- **Copying across** (K713): what a member sees in a shared folder can be copied into their own files,
  whatever else they may do there; their own files go into it with the right to add. The copy belongs
  to, and counts for, whoever owns where it lands (`CopyAcross`). The apps offer only what the member
  may do there and call it "Copy to My files".
- **What I share** (K715): `GET /shared-by-me` lists my folders with members and the links I made for
  one account; the apps show them as the People tab of Shared links.
- **In Photos if chosen** (K718): a member may show a shared folder's photos and videos in their own
  Photos (migration 0034, `in_photos`, off by default, theirs alone to set); the kind lists walk those
  folders too, each node once. Leaving ends it with the membership.

Tested (API): copying out with looking only, a folder with what it holds, in without and with the right
to add, nothing of a stranger's; the People tab's list (nobody else's, not what is in the trash); a
shared photo in Photos only when chosen, the owner's list unchanged, gone after leaving.

*A folder in the trash is shared with nobody, and an inner shared folder is moved or renamed by its owner only, since 2026-12-13, and members see only what was deleted since it is shared, if they may delete, since 2026-12-14: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*

