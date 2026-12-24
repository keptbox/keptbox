# ADR 0088: Backup on iOS

Status: accepted · 2026-11-30. iOS's counterpart of ADR 0031 (backups start when they should) for
Android.

## Context

On Android a backup starts when something calls for it: a new photo, a set time, the charger, Wi-Fi, a
restart (ADR 0031). The app sets those triggers itself (`Folders.arm`), and a quiet service and exact
alarms make them prompt. iOS has none of this. An app cannot hear a new photo while it is not running,
cannot set an alarm that wakes it, and cannot keep a service going. What iOS gives instead:

- **While the app is open**, anything.
- **After the person leaves it**, about half a minute to finish what is in hand
  (`beginBackgroundTask`).
- **A processing task** (BGProcessingTask): the app asks for it, with "not before" and "needs a
  network" and "needs a charger", and iOS runs it when it decides. That is mostly at night, while the
  phone charges and is on Wi-Fi, and less often for an app that is seldom opened. A run may go on for
  minutes and may be cut short at any time.
- **A background URLSession**: uploads handed to iOS go on while the app is not running, and the app
  hears about them later.
- **iOS 26**: a continued processing task (BGContinuedProcessingTask) for work the person started, shown
  by the system with its progress.

The backup is Dart: `BackupMonitor.runHere` looks through photos and folders and sends what is new in
parts that can be resumed (ADR 0009). Android runs the same Dart in its background job (workmanager).

## Decision

1. **While KeptBox is open, the backup runs as on Android**: when the app opens and with Back up now.
2. **Leaving the app during a run** asks iOS for the half minute (`keepWorking`, held apart for the
   backup and for transfers, so that one ending does not end the other's time). A part cut there goes
   on from where it stopped at the next run, as a cut run does on Android.
3. **In the background, one processing task**, `app.keptbox.keptbox.backup` (Info.plist,
   registered in AppDelegate before launching ends, as iOS requires). The app asks for it wherever
   Android would set its triggers (`armBackup`), and again at the end of every run:
   - nothing backed up (photos off, no folders): the request is taken away;
   - photos as they come, something left, or anything due now: "not before" is now;
   - otherwise the next set time of the photos and the folders;
   - always with a network; with a charger only when all that is set waits for one (as on Android).
   The run is the same Dart as Android's background job (workmanager runs it in an engine of its own,
   which gets every plugin through `setPluginRegistrantCallback`), with its source "ios". Since nothing
   on iOS hears a new photo, each such run asks for what changed among them (ADR 0089).
4. **No background URLSession for now.** The upload is Dart's: one file in parts of a few MB, each
   answered by the server before the next. A URLSession would need the same upload written again in
   Swift, with the parts, the resume and the vault's sealing, and a way for Dart to learn afterwards
   what was sent. That is a second uploader to keep in step with the first. It is reconsidered if the
   owner's iPhone shows that processing tasks come too seldom to keep up.
5. **No continued processing task yet** (iOS 26). It fits Back up now: the run would go on after the
   app is left, with the system's progress. It is the next step after this works on a real iPhone.
6. **The person is told** on the Backup page, in place of Android's battery warning: iOS decides when
   backups run in the background, mostly at night while charging and on Wi-Fi; leaving the app gives half
   a minute; only folders chosen in Files can be backed up (other apps' folders, WhatsApp's, cannot be
   reached on iOS); Background App Refresh off (which stops the processing task) and Low Power Mode are
   said when they are so, with a button to KeptBox's page in Settings.

## Consequences

- On an iPhone, a photo taken while KeptBox is closed is backed up when the app is opened or at iOS's
  next processing run, often the next night, not within minutes as on Android. The page says so.
- Free up (deleting from the phone what the server holds) is unchanged: it deletes only what the server
  confirmed byte for byte, and the phone's photos go to Recently Deleted with iOS's own question.
- The simulator has no BGTaskScheduler: iOS's delivery of the task can be tried only on a device. The
  Dart that runs after it was tried on the simulator in a background engine (tools/ios/README.md): a
  folder's new file reached the server, and the task was asked for again for the folder's next time.

## Update, 2026-12-23: the iPhone's own photos

Until now the photos went through `photo_manager`, which gives a Live Photo as a still picture, an edited photo as it was taken, and names that are not
those of the files.

- **One file for one photo** (`PhotoLibrary.swift`). KeptBox gets what the person sees: the edited picture where there is one, under the photo's own name. A Live
  Photo's film goes into the picture's file, behind it, as other phones write a motion photo (`FilmInPhoto.swift`, ADR 0066): every program still opens the
  picture, and KeptBox plays the film. Name, length and bytes are told of that one file everywhere, so "backed up" means the same on every page.
- **Back again** (out of the locked folder) the film is taken out, and the iPhone has its Live Photo of the same two files.
- **Edited later**, a photo goes again.
- **More than KeptBox gets** is never called wholly backed up, so it is not deleted from the phone as such: the raw picture beside a JPEG, the other pictures of
  a burst. Hidden photos stay out.
- **HEIC and AVIF**: few browsers open them and the server does not. The phone sends a picture of 2048 points along with the photo, which the web and the app show.
- iOS's own lists ("Recents", "Live Photos") can be chosen for the backup; no albums on KeptBox are made of them.
- Progress is not told in notifications: iOS would show each change as a new one. A warning is.

Tried in the simulator (iOS 26.3) with real files, the film read back from the server byte for byte. Not tried: a real iPhone, a photo that is only in iCloud,
and iOS starting the task by itself. There is no way to install the app on an iPhone without a developer's account yet.
