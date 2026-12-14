# ADR 0037: Dropbox with PKCE and a pasted code

Status: accepted · 2026-11-17. Follows ADR 0036, where Dropbox waited for an app key.

## Context

Files should come in from Dropbox too. A KeptBox server
runs at home, often with no fixed public address; OAuth's usual redirect needs an address registered
with Dropbox for every server. An app secret on every server is a secret to leak.

## Decision

- **Only the app key**, from `KEPT_DROPBOX_APP_KEY` (or `--dropbox-app-key`). Empty: Dropbox is not
  offered. The key is never in the repository; the app secret is not used anywhere.
- **PKCE (S256) without a redirect.** The server makes a verifier per person, keeps it in memory for 15
  minutes, and gives the web app Dropbox's page with the challenge. Dropbox shows a code; the person pastes
  it back; the server trades code and verifier for a short-lived token. No redirect address is needed.
- **Only two scopes are asked for**, `files.metadata.read files.content.read`, in the authorize address
  itself. An app whose console also has team scopes on asked the owner for a work account (2026-11-17);
  asked for these alone, a personal account signs in. The app still needs both turned on in its console.
- **A sign-in is used once**, by the person who began it: right or wrong, the verifier is dropped. A
  wrong code means starting again, so codes cannot be guessed round after round.
- **The token lives for that run only**: not stored, not logged, not in what the status shows.
- **What comes**: everything, into a new folder "From Dropbox" at the top of My files. Folders are made
  parents first. Files are fetched by id, with their own date (client_modified). Paper docs and other
  entries with no file are counted as left out. So is any entry whose folder was not listed, or whose name
  the drive refuses (".." included). Dropbox's 429 is waited out, as long as it asks, up to a minute, five
  times. A full quota or disk ends the run; other failures leave that file out and go on.
- Dropbox is reached on its own hosts only. Tests point the hosts at a fake Dropbox; the dialler's rules
  from ADR 0036 still apply.

## Consequences

- Each owner who wants Dropbox registers a Dropbox app (a scoped app, `files.content.read` and
  `files.metadata.read`) and sets its key. An app in development may be linked by a limited number of
  Dropbox users, plenty for a family; more needs Dropbox's production approval.
- Pasting a code is one step more than a redirect. In exchange it works from any address, including a
  Tailscale name or a LAN IP.
- Dropbox's other features (sharing, Paper) are not brought over; only files and folders.
