# ADR 0015: Sharing with other accounts

Status: accepted · 2026-11-06

## Context

People on one server want to share with each other, with a "Shared with me" list. All of
the drive assumes that a node has one owner: every operation takes the user and checks the
owner. Real shared folders, where several people change the same files, reach into quotas,
the journal, conflicts, the scanner and sync. Share links, on the other hand, already give
scoped, tested read access to a file or folder, previews included.

## Decision

- **Sharing with an account is a share link for that account only.** `share_links` gets
  `recipient_id` (migration 0007). The rules of ADR 0007 apply unchanged: scope,
  trash behaviour, what is shown, turning it off.
- **Who can use it:** the recipient and the owner, signed in with a session cookie. To
  anyone else, signed in or not, it answers like a link that does not exist, even if they
  hold the token. The check sits in the one place all link requests pass through
  (`publicWith`) and in the unlock request, which does not pass there.
- **View and download only.** Nothing the recipient does can change the owner's files, and
  what is shared does not count towards the recipient's quota.
- **The recipient** sees it under Shared with me, and opens it in the viewer for links.
  Deleting the recipient's account removes the link, and a disabled owner's links stop
  working, as for all links.
- Usernames are found by their exact name: there is no list of accounts to pick from, so
  an account cannot browse who else is on the server. Trying names does tell whether an
  account exists, to people already signed in on that server. (Since then there is a search of
  people: whoever has an account can find the others by name. Decided so again on 2026-12-13.)

## Not yet

- **Shared folders that others can change.** It needs permissions on nodes, whose quota a
  file counts towards, conflicts between people, and what sync clients do. It deserves its
  own decision with the owner.
- Links from Shared with me open the link viewer, without the app's sidebar.
- Downloads by a recipient are not limited or counted; `max_downloads` is not offered.
