# ADR 0049: Updates people hear about

Status: accepted · 2026-12-06.
Changes ADR 0021 (the notice was off unless an address was set, and unsigned) and extends ADR 0024.

## Context

ADR 0021 made the update notice opt-in: no address by default, because nothing was published and a server
of one's own should not contact anyone unasked. ADR 0024 made `kept update`, signed and careful, but run by
hand on the server. So someone who installed KeptBox never heard of a new version, and most of the NAS
attacks in docs/security-lessons.md hit servers that were behind. Releases are now to be published on
GitHub, and there is a signing key (its public half is built in; the private half is kept
off any server).

## Decision

- **One manifest per release**, `keptbox.json`, a file of the GitHub release, read through
  `https://github.com/keptbox/keptbox/releases/latest/download/keptbox.json`. It names the server's build
  for each platform and the Android app (`android`), each signed (ADR 0024), and has a signature of its
  own over the version, the notes link and `important` (a security fix).
- **The notice believes only a signed release.** Before, its answer was untrusted text checked for an
  https link; now it is shown on every page an administrator opens, so anyone who could answer in
  GitHub's place could show them a false "update" with a link of their own. A build without a key
  believes nothing. `important` is signed, so a fix cannot be made to look routine, nor the reverse.
- **On by default, asked at the setup.** "Tell me when a new version is out (asks GitHub once a day,
  sends nothing about this server)" is checked; the Administration page changes it
  (`server_settings.update_check`, absent means on: no migration). `KEPT_UPDATE_URL` names another
  manifest; `off` turns asking off for good. A build without a release number (dev, a commit) never
  asks: it cannot tell what is newer. Release numbers are `X.Y.Z`, with no suffix.
- **Seen**: a strip under the top bar for administrators, red with "Important" for a security fix,
  put away until the next version (in the browser). The Administration page has an Updates card with
  the setting.
- **Update now, where that is the server's to do**: on Unix outside a container (`/.dockerenv`,
  `/run/.containerenv`), after the account password, the server does what `kept update` does and starts
  itself again (the same exec as after a disk move); the page waits for the new version and reloads. One at
  a time. In a container the strip shows `docker compose pull && docker compose up -d`; elsewhere
  `kept update`. A failure says why; until the final rename the installed binary is untouched (ADR 0024).
- **The app** asks its server (`GET /updates/app`, anyone signed in) for the newest release's app; the server
  passes it on only when the APK is signed in the manifest and downloaded over https. The app compares its
  own number (`--dart-define=KEPT_VERSION`), shows a card on Home once a version, and opens the download in
  the browser. Android's installer then refuses an APK not signed like the installed app.
- **Making a release**: `tools/publish.sh VERSION KEY_FILE [--important]` builds the server and the app with the
  number, signs the manifest with the owner's key and puts everything in `dist/VERSION` to upload.

## Amended 2026-12-06: inform, do not impose

An update is told, not pushed. The
strip over every page is kept for a security fix (`important`) only, put away until the next version. Any
other newer version is a quiet line beside the version at the foot of the sidebar ("1.2.0 is out"), for
administrators, leading to Admin → Updates. The app's Home card is one line with a cross that puts it away
until the next version; Account → App version says a newer one while it is newer, and a tap downloads it
(or asks the server again when none is known).

## Amended 2026-12-07: arm64, and the app's own key

A Raspberry Pi is just the kind of small server KeptBox is for. A release has the
server for linux-amd64 and linux-arm64, both signed in `keptbox.json`, so a Pi hears of updates and installs them
like any other. The Docker image for both is made on GitHub by a workflow that runs only when started by hand,
from the release's tag: the image's last stage needs the other processor, or an emulator for it, which the
computer that makes the releases has not. The helpers KeptBox fetches (ADR 0041) are still for x86-64 only: on a Pi, Docker has them, the
bare program uses the system's.

`tools/publish.sh` refuses to release the app without a signing key of its own, and looks at the finished APK: one
signed with the debug key would have to be removed from every phone later. `tools/app-key.sh` makes that key.

## Tested

`internal/update`: only a signed release is believed (not signed, another key, version, link or `important`
changed after signing, signature cut, script/http/data links, not JSON, too long, no key, plain http);
turned off asks nothing and forgets; the app's build only when signed and https. `cmd/kept`: `kept update
sign` signs the release and keeps the notes and the mark when another build is added. `internal/api`: the
setting, administrators only, Update now only with the password and once installed starts again, refused
in a container, the app's notice for anyone signed in and not once turned off. Mutation-checked: the
release signature, `important` outside it, the password, the setting, the https check. e2e: the box at the
setup, the strip, putting it away, the card, Update now with its password and the reload. The app: the
version comparison, Later, links that are not https, the card. `tools/publish.sh` was tried with a
throwaway key: a 0.0.0 build with that key reports 0.0.1, a build with the owner's key refuses the same
manifest, and a running 0.0.0 server shows it as important with Update now.

Not tested here: a real GitHub release (none is published yet), Update now replacing a real installed binary
and coming back (the install itself is ADR 0024's, tested there; the restart is the disk move's), the app's
card on a phone.

Later (2026-12-26): one update at a time (a lock on the binary's folder); from the web app a second one is refused until the server has
started again. A redirect is followed to https only. The app's address is not covered by its signature, so it is only handed out when it
lies beside the signed address of the notes: the same site and, on GitHub, the same project. Going back tries the older build before
the database goes back.
