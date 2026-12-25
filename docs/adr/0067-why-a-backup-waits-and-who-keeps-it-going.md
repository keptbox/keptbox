# ADR 0067: Why a backup waits, and who keeps a transfer going

Status: accepted · 2026-12-22. Adds to ADR 0033 (clients) and to the app's backup.

## Context

A backup that did nothing said "not finished, it goes on by itself", or nothing. Whether it waited for Wi-Fi, for a charger or for a
server whose disk is full was only in the log. Deletes, moves and copies of many files had no place where one could see them. And files one sent by hand stopped
when the app was swiped away, although a notification said the app was being kept alive.

## Decision

**One place knows why** (`mobile/lib/waits.dart`): from how the last run ended, the settings and how the phone is now, it names one reason, and one short
sentence for it, the same on Home, on the Backup page, at each folder and among the jobs. A run ends with a word (`full`, `quota`,
`limit`, `away`, `signed-out`, `unreachable`), told from the server's stable error codes and not from its English text. What passes by itself
is kept apart from what a person has to mend; only the first offers "Back up now" beside it.

**Transfers are called Jobs**, with a third part beside Upload and Download: moving to the trash, restoring, moving, copying, freeing up space,
comparing the phone's photos with the server, and what the server itself does (cleaning up extra copies, deleting for good). The web app's uploads say when
they wait for the network or for the server, and go on the moment the browser says the network is back.

**What a person sends or fetches by hand is Android's own job for it** from Android 14 on (a user-initiated data transfer, `TransferJob`,
and `BackupJob` for "Back up now"). The app's foreground service is there from the first moment and hands the notification over once Android starts the job;
where Android refuses the job, and on older versions, the service stays. The job is not ended after six hours a day, as that service is since Android 15.

**The engine is held while files go.** The app's Dart code lives in an engine that the audio plugin ends when the window closes. While something goes the app
is bound to that plugin's service, so the engine, and the transfer in it, outlive the window. A backup needed no such thing: closed in the middle, it is
handed to WorkManager. Since the app may now live on without a window, closing it locks the app lock, the locked folder and the vault at once, as ending it did; a move
into the vault that is going on still ends first.

**Chosen photos go up from the photo page itself**, and each says in its own corner how far it is (`going_up.dart`). The corner listens by itself and draws only
itself, and only for a new figure: with 800 on their way the page is not drawn once for them. They wait while a backup goes, and for a server that is away.

**A night's backup** is a screen that stays on and goes dark, eight files at once, run after run: it waits all night for a network or a server that is away, gives up on
what needs a person or simply does not go, and says in the morning what went and what did not. It is no other kind of backup: closing it leaves the backup going.

## Later: an upload goes on from where it was (2026-12-22)

The owner was outside, sending a video of 3 GB, when the line went; it began at 0. Then the app was swiped away, and it was lost. Three things were wrong:

- **"No answer" was taken for "gone".** Before it goes on, the app asks the server how far an upload is. Any failure of that question, also no network, was taken
  to mean that the upload no longer existed: a new one was made, and written down over the old one. Now only the server's own 404 or 410 means that; anything else
  waits and asks again. This was so for backups too.
- **What another app shared had no place at all**, and began again after each longer break. It has one now; and shared again after the app had ended, the same file
  (name, size, date, folder) goes on.
- **What was sent by hand was known only to the running app.** It is written down now (`mobile/lib/by_hand.dart`) until it has arrived or is cancelled. Photos and videos
  of the phone go on in Android's background task, which is told as a backup tells it, or when the app is opened; that needs a backup to be on, else only the opened app does it.
  Files picked from the phone go on when the app is opened, if the phone still has them unchanged. Before one whose upload is gone from the server is sent
  again, its folder is asked for these very contents: it may have arrived just before the app ended.

**The app never turns Tailscale off.** It did, at home, when it had turned it on. "At home" was told by the home address answering, and a tunnel may lead into the
home network: anywhere then looked like home, and the line went in the middle of whatever was going.

## Later: home shows as Wi-Fi coming on (2026-12-25)

A run that could not reach the server was tried again after 2, 4, 8 minutes, then up to an hour apart. Photos taken outside with the server out of reach could so wait up to an
hour after one was home: a new Wi-Fi was listened for only where the settings asked for one, or while the watching service ran, which it does not for an app free of battery limits.
Now Wi-Fi is listened for after every run that could not reach the server, and the tries begin again from two minutes then. On a Wi-Fi already, where the server does not
answer either, leaving it is listened for first: Android would otherwise say "Wi-Fi is on" at once, again and again. The app does not have to know which Wi-Fi is home: it asks the
server, quietly, and only what answers as the person's own server is sent to.

Measured on the emulator (Android 16, release build, app in the background): 6 seconds from Wi-Fi to the photo on the server, and 5 after another Wi-Fi had been left.

## Not done

- A file another app shared does not go on by itself after the app has ended: Android lets the app read it only until then.
- The desktop client goes on after a short break only; after a longer one the file begins again.

- The reasons are those of this phone. The server's own nightly backup says its state in Administration, as before.
