# Privacy and security

## What leaves your server

Nothing about you or your files goes to the project: no telemetry, no account, no ads. The server itself asks others only for this:

| What | Whom | Turn it off |
|---|---|---|
| Whether a new version is out, once a day | GitHub | *Administration → Server → Updates*, or `KEPT_UPDATE_URL=off` |
| The programs for faces, videos and PDFs, once (not with Docker) | GitHub and PyPI | `KEPT_HELPERS=off` |
| The face models, once | GitHub | `KEPT_FACES=off` |
| The models that read text in photos, once, only if you turn that on | Hugging Face | Leave it off: *Administration → Photos and search* |
| Backups to a cloud, or bringing files in | The service you choose | Do not set it up |

Your browser or phone fetches the pictures of the [map](/use/photos#the-map) from OpenStreetMap, and satellite pictures from Esri, after
you allow it.

## What protects it

- Passwords are stored as Argon2id hashes, and guessing is slowed down. There are [passkeys and two-factor sign-in](/use/signing-in).
- On a home network without HTTPS, the phone app and the computer program make sure that it is really your server before they send anything. On another Wi-Fi, a stranger's device can have
  the address your server has at home.
- The database is copied before every upgrade, and a disk that is missing is never taken for files that were deleted.
- Updates are installed only if they are signed with the project's key.

## How it is checked

- **By tests, all of them before every change**: more than 3,800, for the server, the web app and the Android app. Code that guards files and accounts is broken on purpose, to see
  that a test notices.
- **By attacking it.** Sign-in, links, uploads and the vault have tests that try to break them, and written [reviews](https://github.com/keptbox/keptbox/tree/main/docs/reviews).
- **By using it**, every day, on a real home server and real phones.
- **By you.** All of the code is open, and so are [the reasons behind every decision](https://github.com/keptbox/keptbox/tree/main/docs/adr).

## What is up to you

- **Ordinary files are not encrypted on the server's disk.** They stay plain files, so that they are always yours. If the disk could be stolen, encrypt it, and keep the
  most private files in the [vault](/use/vault).

The [threat model](https://github.com/keptbox/keptbox/blob/main/docs/threat-model.md) goes through who might attack a server,
what stands in their way, and where nothing does.

## If you run a server

1. Do not put it on the open internet without HTTPS. [Tailscale](/start/outside#tailscale-simplest-private) is the simplest safe way.
2. Turn on two-factor sign-in for the administrator.
3. Keep a [backup](/run/backups) somewhere else.
4. [Update](/run/updates) when a security fix is out. KeptBox shows those at the top of every page.

## Found a flaw?

Please do not open a public issue. Use **Report a vulnerability** on the repository's
[Security tab](https://github.com/keptbox/keptbox/security).
[SECURITY.md](https://github.com/keptbox/keptbox/blob/main/SECURITY.md) says what to expect.
