# ADR 0079: What came through an open link is said

2026-12-23

## Context

An upload link lets people without an account put files into a folder. Whoever made the link heard nothing when they did: they had to open the
folder now and then to see. The owner chose this from a list of what was missing.

## Decision

The server says how many files came through one's links and into which folders, since one last looked: `GET /me/arrivals`, from the change log,
which already says through what each file came. It looks at the last seven days, so nothing is kept up to date in the background. A file that is in the
trash meanwhile is not counted.

It is said at the top of every page of the web, on the app's Home, and in a notification when the app's background check meets it. **Open**
goes to the folder the newest came into. Opening it or putting it away is kept with the account (`arrivals_seen`), so the other devices stop
saying it too. The notification comes again only when more has come.

It says how many and where, never who: a link asks nobody for a name (ADR 0007).

## Not done

- A phone with no backup turned on does not look in the background. It is told when the app is opened.
- No mail is sent.
- What a member puts into a shared folder is not said, only what comes through a link.
