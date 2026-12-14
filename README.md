<div align="center">

<img src="web/static/favicon.svg" width="96" alt="KeptBox logo">

# KeptBox

### Your files, at home.

A fast, private, self-hosted home for your files and photos:<br>
a web app and an Android app, one small server you own.

[![Latest release](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](LICENSE)
![Server: Go](https://img.shields.io/badge/server-Go-00add8)
![Apps: Web · Android](https://img.shields.io/badge/apps-web%20·%20Android-555)
[![Sponsor](https://img.shields.io/badge/sponsor-♥-db61a2)](#support-keptbox)

**English** · [Türkçe](docs/readme/README.tr.md) · [Español](docs/readme/README.es.md) ·
[Deutsch](docs/readme/README.de.md) · [Français](docs/readme/README.fr.md) ·
[Português](docs/readme/README.pt.md) · [中文](docs/readme/README.zh.md) ·
[日本語](docs/readme/README.ja.md) · [Русский](docs/readme/README.ru.md) ·
[العربية](docs/readme/README.ar.md)

**[Documentation](https://keptbox.github.io/keptbox/)** ·
[Get started](#get-started-in-a-minute) ·
[Features](#what-you-get) ·
[Apps](#apps) ·
[Security](#security-you-can-check) ·
[Roadmap](#whats-next) ·
[Support](#support-keptbox)

</div>

<p align="center">
  <img src="docs/assets/files.jpg" width="100%" alt="Files and folders in the web app">
</p>

<table>
  <tr>
    <td width="33%"><img src="docs/assets/document.jpg" alt="A Word document opened in the browser"></td>
    <td width="33%"><img src="docs/assets/search.jpg" alt="Search by name and inside documents"></td>
    <td width="33%"><img src="docs/assets/share.jpg" alt="A share link with a password and an end date"></td>
  </tr>
  <tr>
    <td><img src="docs/assets/vault.jpg" alt="The vault, which the server cannot read"></td>
    <td><img src="docs/assets/rewind.jpg" alt="Rewind: your files as they were"></td>
    <td><img src="docs/assets/photos.jpg" alt="The Photos page of the KeptBox web app: a timeline of a family's photos by date"></td>
  </tr>
  <tr>
    <td><img src="docs/assets/map.jpg" alt="Photos on a map"></td>
    <td><img src="docs/assets/music.jpg" alt="Music played in the browser"></td>
    <td><img src="docs/assets/administration.jpg" alt="People, disks and backups"></td>
  </tr>
</table>

<p align="center">
  <img src="docs/assets/phone-home.jpg" width="23%" alt="The Android app's home: free space, latest photos and files">
  &nbsp;
  <img src="docs/assets/phone-files.jpg" width="23%" alt="My files on the phone">
  &nbsp;
  <img src="docs/assets/phone-backup.jpg" width="23%" alt="The app's Backup page">
  &nbsp;
  <img src="docs/assets/phone-photos.jpg" width="23%" alt="The Android app's Photos">
</p>

<p align="center"><sub>A made-up family's library. The photos are from Unsplash (see <a href="#thanks">Thanks</a>).</sub></p>

---

KeptBox keeps your files and photos in your own home: your
files on your own disk, your photos backed up from your phone, sharing with family, and nobody
else in between. No ads, no telemetry, no account with us.

It is built for the box under the TV: **one program, no database server, no Redis, no cron**. A
Raspberry Pi 4 or a 1 GB VPS is enough.

## Why KeptBox

| | |
|---|---|
| 🗂️ **Your files stay plain files** | Every file is a normal file on your disk. Stop using KeptBox and your folders are still there. Copy files in with a file manager, rsync or SMB: they show up within seconds. |
| ⚡ **One small program** | A single Go binary with the web app inside it. Nothing else to install, update or keep running. |
| 🛡️ **Upgrades that cannot hurt your data** | Each new version copies the database before changing it, upgrades from any earlier version, and refuses to touch a database from a newer one. Tested against data folders left by real older builds. |
| 🗑️ **Nothing is deleted silently** | Everything goes to the trash, old versions are kept, and a folder can go back to how it was on any date. A disk that is not mounted is never taken for "everything was deleted". |
| 🔄 **Sync done right** | Stable file IDs, revisions and a change journal on the server. Renames are followed, both sides of a conflict are kept, interrupted uploads resume. |
| 🔒 **Private by design** | Passkeys, two-step sign-in, an encrypted vault the server cannot read, share links with passwords and expiry dates. |

## What you get

**Files**: folders, resumable uploads of any size, trash, versions, going back to a date, favourites,
search by name and inside documents, previews of pictures, video, audio, PDF, text, archives and
Word, Excel and PowerPoint files, right in the browser.

**Photos**: a timeline by date, a map, albums shared with other people, and the people in your
photos found and grouped, on your own server.

**Phone backup**: camera and any folder you choose (WhatsApp included), in the background, with
the phone's albums kept as albums.

**Sharing**: links with a password and an end date, folders shared with other accounts, albums.

**For the family admin**: accounts with storage limits, several disks (shared, or one per person),
encrypted backup to a second disk, SQLite or PostgreSQL (which KeptBox can set up and run itself), WebDAV for any file manager and rclone,
import from Google Takeout, Dropbox, Immich and other WebDAV servers.

**Languages**: English and Turkish, plus Arabic, Chinese, French, German, Japanese, Portuguese,
Russian and Spanish (machine translated). [Help put one right](https://keptbox.github.io/keptbox/about/translating), or add yours.

## Get started in a minute

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Open `http://<your server>:8080` and create the administrator account. Your files end up in
`./data/files/<username>/`.

From outside your home, with HTTPS: Tailscale (the simplest), Cloudflare Tunnel, Caddy or nginx,
each with a tested configuration. **[The documentation](https://keptbox.github.io/keptbox/)** covers these, every
feature, backups, updates and troubleshooting. [The install guide](docs/install.md) is also here as one page.

## Apps

| | |
|---|---|
| **Web** | Everything, in any browser. Comes with the server. |
| **Android** | Files, photos, backup, offline files, the vault, sharing. The APK is on the [Releases](https://github.com/keptbox/keptbox/releases/latest) page, and Obtainium keeps it up to date. Google Play and F-Droid are coming. |
| **Desktop** *(coming)* | Folders kept the same on your computer and your server, both ways. A Linux preview is being tested now, with Dolphin showing on each file whether it is kept; Windows and macOS follow. See [what's next](#whats-next). |
| **iOS** | In progress. |
| **Anything else** | WebDAV: Windows Explorer, macOS Finder, Dolphin, Nautilus, rclone. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Get it on GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Get it on Obtainium" height="40"></a>
</p>

The app and the server tell you when a new version is out, and only believe a release signed with the
KeptBox key. Updating is one command, or one button in Administration where KeptBox may replace its own program.

## Security you can check

A file server holds what matters most to people, so everything behind the claims above is in
this repository, to read and to run:

- **Over 2,000 automated tests, run before every commit.** 889 Go tests for the server (the whole suite
  a second time against PostgreSQL), 269 browser tests that click through the real web app, 903 tests of the
  Android app. A change goes in only after every one of them passes.
- **Tests that are tested.** The code that guards files, accounts and shares is broken on purpose,
  one rule at a time, to prove a test fails when it should: over a hundred such mutation checks so
  far, each written down with what it broke.
- **Attacked, not just tested.** Sign-in, share links, uploads through links, the vault and
  anything that reads files from strangers have tests that try to break them, and written reviews:
  [sharing](docs/reviews/2026-11-sharing-review.md), [the vault](docs/reviews/2026-11-vault-review.md),
  [the whole source, before the first release](docs/reviews/2026-12-before-release.md).
- **Every decision written down.** 62 [architecture decision records](docs/adr/) say what was
  chosen and what it costs.
- **Mistakes written down too.** [Security lessons](docs/security-lessons.md) and a
  [threat model](docs/threat-model.md).
- **Reporting a flaw:** see [SECURITY.md](SECURITY.md).

Version 0.9 is the first public one, after daily use on a real home server. An outside audit has not been done yet and is
on the list below. Keep a backup, as with any storage: KeptBox makes one every night if you give it a place.

**Something not right, or missing?** [Report a problem](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) or
[suggest an idea](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Every report is read.

## What's next

- **Desktop app**: the Linux client out of testing, with files on demand (everything on the
  server visible on your computer, downloaded when opened); then Windows and macOS
- **iOS app**
- **KeptNotes**: notes kept as plain Markdown files in your own folders, so search, sharing, backup
  and the vault work on them too
- **Google Play** release of the Android app
- **An outside security audit**
- Office documents edited in the browser, as an optional integration

In order, and how to have a say: [the roadmap](https://keptbox.github.io/keptbox/about/roadmap).

## How it's built

KeptBox is teamwork between one software engineer and Claude, an AI. The engineer decides what
KeptBox is and how it should feel, runs it every day on a real home server and real phones, tries every
build, and sends back what is not good enough. Claude writes most of the code. Hundreds of rounds of that, not one
prompt, brought it here. What makes it safe is the gate every change goes through, whoever wrote it: the full test suite above, the
mutation checks, and a written reason for each decision ([ADRs](docs/adr/)). Do not take our
word for any of it: the tests, the reviews and the decision records are all here to read and to run.

```
api/       OpenAPI contract, the source of truth for all clients
server/    Go server (single binary, embeds the web app) and the desktop client
web/       SvelteKit web app
mobile/    Flutter app
desktop/   desktop notes and the Dolphin plugins
site/      the documentation site
deploy/    Dockerfile, compose file, Caddy, nginx and systemd configurations
docs/      decision records, guides
tools/     the checks and release scripts
```

Building from source needs Go 1.27+, Node.js 24+ and pnpm: `make build` gives `./bin/kept`,
`tools/check.sh` runs every check. See [CONTRIBUTING.md](CONTRIBUTING.md).

## Support KeptBox

KeptBox is free and open source, and stays that way: features people need will never be paid,
and no free feature will move behind a paywall. No ads, no telemetry, no investors: it is paid for
by the people who use it. If it is useful to you, you can help it go on:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Buy me a coffee" height="36"></a>
  <a href="docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Crypto addresses, and what the money goes to: [docs/funding.md](docs/funding.md). Only trust ways to pay that are listed in that file in this repository.

## License

- Code: [GNU AGPL v3](LICENSE). Use it, change it and host it freely. If you distribute it or
  offer it as a network service, publish your changes under the same license.
- The KeptBox name and logo are trademarks, not covered by the code license:
  [TRADEMARK.md](TRADEMARK.md).
- Contributions are accepted under the [Contributor License Agreement](CLA.md).

## Thanks

The photos in the screenshots and the promo video are by photographers on
[Unsplash](https://unsplash.com), served by [Lorem Picsum](https://picsum.photos). Who took each one
is listed by [promo/dataset/photos.py](promo/dataset/photos.py) in the `credits.txt` it writes.
How the video is made: [promo/README.md](promo/README.md).
Thank you, and thanks to the open-source projects KeptBox is built on: Go, SQLite, PostgreSQL,
Svelte, Flutter and the libraries listed in `go.mod`, `package.json` and `pubspec.yaml`.
