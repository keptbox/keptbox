# ADR 0109: Asked again at the end

Status: accepted · 2026-12-26.

## Context

Whether someone may do a thing was asked once, as the request came in. What follows takes as long as they like: a file sent for hours, a few lines of JSON sent a letter a minute, a film that is
being fetched. Somebody signed out, put out of a shared folder, or whose link was turned off meanwhile, still got what they had asked for. A review with tests found such places in most of what takes long.

## Decision

- Each way in (a session, an app password, a link, a place in a shared folder, the open locked folder) also says how to ask again: `drive.WhileAllowed` puts the question into the request's context.
- It is asked again when it counts: after the body was read, after a password was checked, and before a file that was sent is put in its place. An answer that takes long asks every ten seconds and
  is cut off when the reply is no, so that what came is not taken for the whole.
- A link's settings and two-factor sign-in are changed only from the state that the question was about, so two changes at once do not undo each other.
- A copy, an import or a zip that the server makes by itself after the request goes on when its session ends. It is a person's own work, and they sign out too. An import ends when the account is disabled.

WebDAV had another form of the same fault: the checks, the package that answers, its locks and the files each read a path in a way of their own, so a check looked at another file than the one that
was changed. `davPaths` writes the path and the Destination in one way before anything looks at them, and locks are kept by the key of a name (ADR 0009).

## Consequences

- One more question to the database for each upload that ends, and one every ten seconds for each long download.
- A right that is taken back in the instant between the last question and the change still counts once. That is as if the change had come first.
- Files that a computer or phone has already are theirs. For the locked folder see [ADR 0064](0064-the-locked-folder.md).
