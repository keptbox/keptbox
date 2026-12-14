# ADR 0023: The mobile app

Status: accepted · 2026-11-06

## Context

The order of work reached mobile. The README promised Flutter, with Android and iOS from one
code base. Android comes first.

## Decision

- **Flutter, in `mobile/`.** Android now; iOS needs a Mac to build, and comes later.
- **The same API as the web app.** Signing in returns the session cookie, and the app sends it
  as a Bearer token, which the server already accepts. Requests from apps carry no Origin, so
  the checks against cross-site requests do not apply to them, and need not.
- **Secrets:** the server address and token go in the phone's keystore
  (`flutter_secure_storage`). The password is never stored. Signing out ends the session
  on the server, and it shows under Devices like any other.
- **Plain `http://` is allowed** (`usesCleartextTraffic`), because a home server on the LAN is
  often reached that way. The sign-in screen assumes https when no scheme is typed.
- **Translations** are the web app's catalogues, copied by `tools/i18n/texts.py` (ADR 0051), with the English text
  as the key, so a gap shows English. Language follows the phone.
- **Uploads use tus,** in 8 MiB requests, going on from the byte the server has after a broken
  connection. A download goes through a part file, so a broken one leaves nothing that looks whole.
- **What it does now:** sign in (with two-factor codes), browse, image preview, open any other
  file in another app, upload, new folder, rename, trash, share a link, search.

- **Camera backup:** new photos and videos from the chosen albums go to a folder called Camera,
  by hand or about hourly through Android's WorkManager (Android decides the exact time). Wi-Fi
  only by default. The folder decides what is already sent, the phone's own list is a shortcut:
  an item with the same name and size is there, also as "name (2)", so a reinstall sends nothing
  twice. A different photo with a taken name is sent under a new name. The one miss: two
  different files with the same name and exactly the same size; only the first goes.
  WorkManager ends a run after about ten minutes, so an unfinished upload is remembered per item
  and version and goes on in the next run. The location permission is asked for, because Android
  otherwise removes the place from photos as they are read. An album created after someone
  chose albums by hand is not included until they tick it.
- **Android's share menu** sends files to My files, after sign-in if nobody is signed in yet, and
  only after the person says yes: any app on the phone can open this share.
- **Language and direction follow the phone**, also in Flutter's own texts, and the dark theme
  follows the phone's setting.
- **The vault** opens with the vault password or the recovery key, lists, adds, opens, renames
  and moves to the trash, in the format of ADR 0017 (see the section on the app there). Creating
  a vault and changing its password stay in the web app.

## Security review of the app (2026-11-06)

- **receive_sharing_intent was removed: it had a path traversal.** Version 1.9.0 copies a shared file
  to `File(cacheDir, name)`, with the name as the sending app gives it, in native code, before any
  Dart runs. Any app could send `../shared_prefs/...` and overwrite this app's private files (the
  "Dirty Stream" attack). It also accepted `file://` paths into the app's own folder.
  `MainActivity.kt` replaces it. A copy gets a random name, so the sender's name never reaches the
  file system; it is shown, and sent as the upload's metadata, where the server's name rules apply.
- **Only `content://` from another app is accepted** (`ShareRules.kt`). Not `file://`, and not this
  app's own providers: open_filex's reaches the whole file system, and though nobody else can open
  it, this app can.
- **Signing out leaves nothing of the account:** what camera backup knows, its background task, the
  cache. Another account signing in also starts clean, since a token can end without a sign-out.
- **Vault:** what a killed app left is removed at the next start, what a viewer showed goes on coming
  back, leaving during a transfer locks when it ends, the idle limit also goes by the clock because
  timers stop while Android has the app frozen, and `FLAG_SECURE` keeps file names out of
  screenshots and the recent apps list. Password fields ask the keyboard not to learn.
- **Plain http stays possible**, as people run this at home, but the sign-in warns when the address
  is outside the own network (private ranges, `.local`, `.lan`, names without a dot, Tailscale's range).
- **Backups:** `allowBackup` is off, and `data_extraction_rules.xml` covers moving to a new phone.

Accepted for now: a malicious server could put very high Argon2 settings in the vault header, within
the web's limits, and make the app run out of memory; that crashes it and reveals nothing. A file
sent to the vault whose name could not be stored stays nameless on the server.

## Not yet

Offline files, shared folders' deleted items, video in the app, system Files integration, iOS,
creating a vault, a signing key (`mobile/README.md`).

**Passkeys are not coming without server work.** Android asks for `assetlinks.json` on the domain
and sends an `android:apk-key-hash` origin, and the server has neither (`api/passkeys.go`). It
could not work for a server reached by IP address in any case.

## Tested

`flutter analyze`; widget and API tests with a fake server (chunks, broken connections, a server
keeping part of a request, giving up, a download cut short, the code field); a test of the
same API client against a real server (`test/live_test.dart`), which also runs camera backup with
a connection that really breaks, and the vault against the web's code. Debug and release APKs
build, with and without a signing key.

**Nothing has run on a phone or an emulator** (the emulator dies at start-up here): not the
screens, the photo library, WorkManager, the permission dialogs, the share menu or the icon.

## After the first test on a real phone (2026-11-06)

The app was plain and untrustworthy next to the web app, so its screens were written
again. The app has its own look on purpose, also for iOS later: colours and type in `lib/ui/theme.dart`,
Inter, and the web app's Lucide icons, instead of Material's defaults.

- **Structure:** floating navigation with Home, Files, Photos and Account. Home answers "are my photos
  safe" first, then recent files and where the space goes.
- **Opening a file** never downloads it first: pictures, films (`video_player`), music in the
  background (`just_audio_background`), PDFs (`pdfrx`), text and what is inside archives stream from
  the server. Other kinds offer another app.
- **Backup says what it does:** `BackupMonitor` shows progress, the file in hand, speed and what was
  sent, also for a run in the background task, through what that run writes down. It starts when the
  app opens, and shows in a notification. The first time only the Camera album is chosen.
- **Home and remote addresses** are switched by hand. Automatic switching was left out: an address
  like 192.168.1.5 exists on every network, and the token must not go to whatever answers there. The
  check that something answers sends no token. If home does not answer, the remote address is used.
- **A crash can be read afterwards** under Account: `Diagnostics.kt` and `FlutterError.onError` keep the
  last one on the phone, to copy.

The share crash: `File.createTempFile("in", ...)` throws, because a prefix needs three letters, and on a
thread of its own that ended the app on every share. It was first put down to a bug in Android 13
without a device to check on; running the old APK on an emulator showed the real cause.

### The look (2026-11-06)

The first new design was too close to another app's home screen, and read as generated: Inter, a
hero card, thin rounded panels, icons on tinted squares, a blue glow. KeptBox now looks like what
it is, a well-kept archive: warm paper and graphite, Instrument Sans, hairlines instead of panels, and
the owner's own pictures as the only colour. A serif for headings was tried and dropped: it looked old.
Home opens with how much room is left, because nobody else watches this disk. Backup is one short line,
and only when it is doing something or needs something: a backup that works needs no room on the page.
Then the newest pictures, then what is on the server, which is also the way into it. Headings
that lead somewhere say so with an arrow. `tool/look_test.dart` draws the screens to pictures, to look
at them without a phone.

The vault can now be made and its password changed in the app, in the same format as the web app:
`tool/vault_web.mjs check-made` opens a vault the app made with the web's own code.

### Backing up other folders (2026-11-06)

People want more than photos kept, such as the folder where Signal writes its backups. A folder is
chosen in Android's own picker, which gives lasting access to that folder alone, with no broad
storage permission. `packages/keptbox_folders` is a plugin rather than a channel of `MainActivity`,
because that channel does not exist in background work.

Files go to `Backups/<folder name>/` with what is below them. Only new or changed files go, judged by
size and modified time. A changed file replaces the one on the server, and the old content stays in
its version history. **Nothing is ever deleted on the server** because it was deleted on the phone:
this is a backup, and a phone wiped by accident must not wipe the copy. Large files are not copied
first, because a Signal backup can be many gigabytes: the plugin reads them in parts from the open
descriptor. Reopening `/proc/self/fd/N` by its path looked simpler and is refused on a real device.
A run with failures never says everything is backed up.

Android does not offer some places in its picker, such as the root of Downloads or `Android/data`.

### Opening the vault with a fingerprint (2026-11-06)

The vault key is encrypted with an AES key in Android's keystore that needs authentication for each
use (`VaultLock.kt`). The cipher goes to `BiometricPrompt` as a `CryptoObject` and only works once the
person has passed, so the check is not a question the app asks itself. From Android 11 the phone's PIN
also passes; before that only a fingerprint, because of how such keys work there. Adding a fingerprint
to the phone invalidates the key, and the vault password opens the vault. Choosing this means the
vault then rests on the phone's lock.

`flutter_secure_storage`'s biometric options were tried first and are **not safe here**: sharing its
default store with the session token, the vault opened with no question asked; with a store of its
own and `requireBiometricsPerOperation`, it asked once and then no more. Neither showed in unit tests.
Only trying it on a device with a screen lock did. To test: set a PIN with `adb shell locksettings
set-pin`, and check that every opening stops at the system prompt, also after a restart.

An opened vault stays open for a minute in the background, so that looking something up elsewhere
does not mean opening it again. Longer than that and it locks on return.

### Signing in with a passkey (2026-11-06)

An app can only use a passkey on a server that publishes the app's signature in `assetlinks.json`,
and every self-hosted server would have to. A browser needs nothing. So *Sign in with a passkey* opens
the server's own `/app-login` page, where anything the browser can do works: a passkey, a saved
password, two-factor. The way back is PKCE: the app keeps a secret and sends its hash, the page
asks the person and gets a one-time code for that hash, and the code returns through `keptbox://`.
Any app can claim that scheme, so the code alone is worth nothing. It lasts two minutes, works once,
and a wrong secret uses it up. A link can also come from a malicious app that started the sign-in
itself, which is why the page says plainly what a yes does, and only to say it after tapping sign-in.

Run on the emulator with Chrome and a password on the page, from the button to the app's home screen.
A real passkey needs https with a name, and has not been tried.

*The lock covers everything the app shows, since 2026-12-13, and what other apps send waits for it, since 2026-12-14: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
