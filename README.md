<div align="center">

<img src="web/static/favicon.svg" width="96" alt="KeptBox logo">

# KeptBox

### Your files, at home.

Your own private cloud for files, photos, music and phone backup.<br>
One small server on a computer you own, with apps for the web, Android, Windows, macOS and Linux.<br>
Free and open source.

[![Latest release](https://img.shields.io/github/v/release/keptbox/keptbox?include_prereleases&label=release&color=2f5bd0)](https://github.com/keptbox/keptbox/releases)
[![License: AGPL v3](https://img.shields.io/badge/license-AGPL--3.0-2f5bd0)](LICENSE)
![Server: Go](https://img.shields.io/badge/server-Go-00add8)
![Apps: Web · Android · Windows · macOS · Linux](https://img.shields.io/badge/apps-web%20·%20Android%20·%20Windows%20·%20macOS%20·%20Linux-555)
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
  <img src="docs/assets/hero.jpg" width="100%" alt="Files and folders in the web app">
</p>

<table align="center">
  <tr>
    <td align="center"><b>~60 MB</b><br>of memory at rest</td>
    <td align="center"><b>1 program</b><br>no database to set up</td>
    <td align="center"><b>10 languages</b><br>and yours is welcome</td>
    <td align="center"><b>3,800+ tests</b><br>before every change</td>
    <td align="center"><b>0</b><br>ads, trackers, paid plans</td>
  </tr>
</table>

## Why KeptBox

- 📱 **Your phone backs itself up.** Camera, WhatsApp and any folder you pick, in the background, to your own disk.
- 🖼️ **Every photo is easy to find.** A timeline, the people in them, a map, albums, memories, and search by the words written in a picture.
- 💻 **Your computer too.** A program for Windows, macOS and Linux keeps folders the same on both sides, or only backs them up.
- 🗂️ **Your files stay plain files.** Ordinary folders on your disk, open to any program. Stop using KeptBox and everything is still there.
- 🪶 **Light enough for an old computer.** About 60 MB of memory at rest. A Raspberry Pi 4 or a server with 1 GB is plenty.
- ⏪ **Deleted by mistake? Go back.** Trash, old versions, and Rewind, which puts a whole folder back as it was on an earlier date.
- 🔒 **Private for real.** Passkeys, two-step sign-in, and an encrypted vault that not even your server can read.
- 👨‍👩‍👧 **Made for the whole family.** An account and a storage limit for each person, shared folders and albums, and links with a password and an end date.
- 🚚 **Moving in is easy.** Bring everything from Nextcloud, ownCloud, Immich, Dropbox, Google Takeout or a NAS.

<table>
  <tr>
    <td width="33%"><img src="docs/assets/photos.jpg" alt="The Photos page of the KeptBox web app: a timeline of a family's photos by date"></td>
    <td width="33%"><img src="docs/assets/map.jpg" alt="Photos on a map"></td>
    <td width="33%"><img src="docs/assets/my-files-dark.jpg" alt="My files"></td>
  </tr>
  <tr>
    <td><img src="docs/assets/share.jpg" alt="A share link with a password and an end date"></td>
    <td><img src="docs/assets/rewind.jpg" alt="Rewind: your files as they were"></td>
    <td><img src="docs/assets/vault.jpg" alt="The vault, which the server cannot read"></td>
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

## Get started in a minute

```sh
mkdir keptbox && cd keptbox
curl -O https://raw.githubusercontent.com/keptbox/keptbox/main/deploy/compose.yml
docker compose up -d
```

Open `http://<your server>:8080` and create your account. That is all: your files are in `./data/files/<username>/`.

No Docker, or want to reach it from outside your home? **[The documentation](https://keptbox.github.io/keptbox/)** shows each way step by step.

## What you get

| | |
|---|---|
| **Photos and videos** | A timeline by day, month and year, the people in them, a map, albums, memories of this day in earlier years, motion photos, a slideshow, turning and cropping. Search finds the words written in a photo. Faces and words are read on your own server, if you turn it on (that needs more memory). |
| **Clean up** | Photos that are nearly the same, blurred ones, screenshots, identical files, the largest and the oldest. You choose what goes. |
| **Phone backup** | New photos, videos and any folder, in the background, sent once and resumed after a cut. Wi-Fi only, a limit for mobile data, folders by album or date. Free up space on the phone once the server's copy has been compared. |
| **Files** | Uploads of any size that resume, search by name and inside documents, favourites. PDF, Word, Excel, PowerPoint, video, music, Markdown, archives and 3D models open right in the browser. |
| **Computers** | Folders kept the same on Windows, macOS and Linux, or only backed up, with status icons on the files. On Linux also files on demand. WebDAV for everything else. |
| **Music** | Your songs by album, artist and folder, with covers, a queue, a sleep timer, and songs kept offline on the phone. |
| **Sharing** | Links with a password, an end date and a limit, links others can upload to, and folders and albums shared with the people on your server. |
| **Private** | An encrypted vault, a locked folder, passkeys, two-step sign-in, and an app password for each program. |
| **Undo** | Trash, old versions, and Rewind for a whole folder. |
| **Running it** | An account and a storage limit for each person, several disks (also ones with files on them already), an SSD for the database if you like, a backup every night to another disk or encrypted to a cloud, signed updates. SQLite inside, or PostgreSQL if you like. |

The whole list, with a page about each: **[everything it does](https://keptbox.github.io/keptbox/start/features)**.

## Apps

The newest version is **0.10.10** ([what is new](docs/releases/0.10.10.md)).

| | |
|---|---|
| **Web** | Everything, in any browser. Comes with the server. |
| **Android** | The APK is on the [Releases](https://github.com/keptbox/keptbox/releases/latest) page, and Obtainium keeps it up to date. F-Droid and Google Play are coming. |
| **Linux** | Keeps folders the same on your computer, or only backs them up, with files on demand: AppImage, .deb, .rpm and Arch, on the [Releases](https://github.com/keptbox/keptbox/releases/latest) page. [How to install it](https://keptbox.github.io/keptbox/use/computer) |
| **Windows** | The sync and backup program for Windows 10 and newer, with status icons on your files: [KeptBox-Setup.exe](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox-Setup.exe). |
| **macOS** | The sync and backup program for macOS 13 and newer, Apple and Intel: [KeptBox.dmg](https://github.com/keptbox/keptbox/releases/latest/download/KeptBox.dmg). |
| **iPhone, iPad** | The web app, in the browser. An app of its own is in progress. |

<p>
  <a href="https://github.com/keptbox/keptbox/releases/latest"><img src="https://img.shields.io/badge/Get%20it%20on-GitHub-181717?style=for-the-badge&logo=github" alt="Get it on GitHub" height="40"></a>
  <a href="https://apps.obtainium.imranr.dev/redirect?r=obtainium://add/https://github.com/keptbox/keptbox"><img src="https://raw.githubusercontent.com/ImranR98/Obtainium/main/assets/graphics/badge_obtainium.png" alt="Get it on Obtainium" height="40"></a>
</p>

## Security you can check

- **Over 3,800 automated tests** for the server, the web app and the Android app run before every change goes in.
- **The tests are tested too.** The code that guards files, accounts and shares is broken on purpose to see that a test catches it.
- **We attack it ourselves.** Sign-in, share links, uploads and the vault have tests that try to break in, and the
  [written reviews](docs/reviews/) say what was found and fixed.
- **Updates are signed,** copy the database first, and never touch one from a newer version.
- **Nothing is hidden.** The [threat model](docs/threat-model.md), the [lessons from others' breaches](docs/security-lessons.md)
  and the [reason for every decision](docs/adr/) are in this repository.

As with any storage, keep a second copy: KeptBox makes a backup every night if you give it a place. Found a flaw? See [SECURITY.md](SECURITY.md).

## Help KeptBox speak your language

KeptBox speaks English, Turkish, Arabic, Chinese, French, German, Japanese, Portuguese, Russian and Spanish. Eight of these were
translated by machine, so a native speaker sees at once what could sound better. **You do not need to be a programmer:**
[here is how to put a sentence right or add your language](https://keptbox.github.io/keptbox/about/translating).

Something not working, or missing? [Report a problem](https://github.com/keptbox/keptbox/issues/new?template=problem.yml) or
[suggest an idea](https://github.com/keptbox/keptbox/issues/new?template=idea.yml). Every report is read.

## What's next

Files on demand on Windows · an iOS app · F-Droid and Google Play · an outside security audit ·
notes kept as plain files. In order, and how to have a say: [the roadmap](https://keptbox.github.io/keptbox/about/roadmap).

## Who makes it

One senior software engineer, who decides what KeptBox is and how it should feel, and runs it every day on a real home server and real
phones. Every change goes through the same tests and reviews, and all of them are here to read and to run.

Want to build it yourself? With Go 1.27+, Node.js 24+ and pnpm, `make build` gives `./bin/kept`. To change it: [CONTRIBUTING.md](CONTRIBUTING.md).

## Support KeptBox

KeptBox is free and stays that way: no paid plans, no ads, no investors. If it is useful to you, you can help it go on:

<p>
  <a href="https://buymeacoffee.com/keptbox"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-ffdd00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Buy me a coffee" height="36"></a>
  <a href="docs/funding.md"><img src="https://img.shields.io/badge/Crypto-2f5bd0?style=for-the-badge&logo=bitcoin&logoColor=white" alt="Crypto" height="36"></a>
</p>

Only trust ways to pay that are listed in [docs/funding.md](docs/funding.md) in this repository.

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
