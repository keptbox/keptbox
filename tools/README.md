# tools

What the work on KeptBox is done with. All find the repository from their own place and write logs to
`~/.cache/keptbox` (set `KEPT_WORK` for another folder).

They need Go and Node.js with pnpm; podman for the PostgreSQL checks; Playwright's Chromium for the browser tests; and for the app Flutter,
the Android SDK with its NDK (for `flutter test`: the build of pdfrx wants its clang) and a JDK. What is already on PATH is used; `env.sh` also
looks in `~/.local/opt` and `~/Android/Sdk`, and is the place to name others.

| Tool | What it does |
|---|---|
| `check.sh [server postgres web site e2e api mobile]` | Every check a change has to pass, a line each. Ends with 0 only if all passed |
| `commit.sh <message file>` | The checks, then a commit of everything, only if all passed. Do not edit the repository while it runs |
| `postgres.sh` | Starts the PostgreSQL container the `postgres` check runs every Go test on again (ADR 0040) |
| `managed-postgres.sh` | KeptBox's own PostgreSQL tested for real: its tests built here and run in PostgreSQL's container, where its programs are (ADR 0048). Part of the `postgres` check |
| `dolphin.sh [--look D]` | Dolphin's plugin built in a container and tried against the desktop program's socket; `--look` draws Dolphin with it into D (ADR 0046). Not in the gate: run by hand when `desktop/dolphin` or the socket changes |
| `desktop-packages.sh VERSION FOLDER` | The desktop program for Linux as an AppImage, .deb, .rpm and Arch's package, built in containers (ADR 0083). Only podman is needed |
| `desktop-packages_test.sh FOLDER [name…]` | Installs them on eight systems in containers, starts them there, and removes them. Not in the gate: `publish.sh` runs it |
| `package-repo.sh key\|make\|sign …` | The repository those packages are updated from with apt, dnf and zypper (ADR 0102). The key is the owner's |
| `package-repo-check.py REPOSITORY VERSION` | Whether it is the one KeptBox signed: `sign` asks it, and so does the workflow that publishes the site (ADR 0128). `package-repo-check_test.py` tries it |
| `package-repo_test.sh REPOSITORY.tar.gz OLD_FOLDER [name…]` | Updates an older KeptBox from it on six systems in containers, and tries forged ones |
| `release.sh` | The server and the release APKs of the commit checked out |
| `app-key.sh` | Makes the Android app's own signing key, once; `publish.sh` refuses to release the app without it |
| `desktop-windows.sh VERSION FOLDER` | The desktop program for Windows and its installer, built in a container (ADR 0086). Only podman is needed |
| `desktop-windows_test.sh FOLDER [files\|program]` | Tries them in Wine: the sync engine against a real server, then installing, updating and removing. Not in the gate: `publish.sh` runs it |
| `desktop-macos.sh VERSION FOLDER` | The desktop program for macOS, for Apple and Intel processors, in `KeptBox.dmg` (ADR 0087). Only on a Mac with Xcode's command line tools and Go; GitHub's Macs do it too (`.github/workflows/macos.yml`) |
| `desktop-macos_test.sh FOLDER [files\|program]` | Tries it on this Mac: the sync engine against a real server, then the disk image, starting, a second start and ending |
| `publish.sh` | A release for GitHub: the server (amd64 and arm64), the app and the desktop program for Linux, Windows and (`--mac FILE`) macOS with its number, `keptbox.json` signed with the release key, in `dist/VERSION` (ADR 0049) |
| `i18n/texts.py` | Brings the lists of texts and the app's copies up to date, and says what each language does not have |
| `i18n/site.py` | Puts translated pages into the documentation site, and says which changed in English since |
| `emu/demo-server.sh` | A fresh demo server on port 18080 with a few files. Never try things on real data |
| `emu/start.sh` | Starts the k33 emulator and installs the release APK |
| `emu/e.sh`, `emu/ui.py`, `emu/tap.py` | Tap, type, screenshot; read the screen as text; tap what a text starts with |

## Habits that go with them

- A step is done when `check.sh` passes, not before. A check that failed once and passed on a
  second run is a finding: write it down, look for the cause.
- For a fix that matters, break the code on purpose once and see the test fail, then restore it.
- New or changed texts, web or app: `python3 tools/i18n/texts.py`. A language that does not have them yet shows
  English (ADR 0051); `--todo tr` lists them.
- A changed message of the server, also its translation: `KEPT_UPDATE=1 go test -run ServersMessages ./cmd/keptbox-desktop` in `server/`, for the desktop program.
- Long runs one at a time: the checks, a release build and the emulator do not fit in memory together.
- Never cut `flutter test` short with `head` in a pipe: it leaves test processes running for hours.
- Try a change on the emulator in a release build before handing it to anyone. Debug does not
  install over release.
- Say in the notes what was tried and what was only compiled.
