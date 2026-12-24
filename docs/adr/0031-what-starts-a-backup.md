# 31. What starts a backup

Status: accepted, 2026-11-09

## Context

Seen on two real devices, a Xiaomi phone (Android 11) and a Samsung tablet (Android 15): a folder set for an hour starts only when the app is
opened; photos go 5 to 30 minutes after being taken, or not at all; plugging in does nothing. It looked fine on the emulator,
which runs the app as frequently used. Everything hung on one periodic job and one content-URI job, both ordinary work that
Android delays as it likes, chosen to spare the battery. There was no alarm at all.

Measured on the emulator in a release build, app closed, standby bucket rare, without what follows: a new photo had not arrived
after 190 s.

## Decision

Noticing is apart from sending (other photo apps have the same split), both in `keptbox_folders`:

- **Noticing:** a content-URI job for new photos, a job waiting for the charger, a job waiting for Wi-Fi when something waits for
  it, and a real alarm (`setExactAndAllowWhileIdle`, permission asked on the Backup page) for set times. None start Flutter.
- **Sending:** one expedited work request, with a foreground notification where Android allows starting one. `SendWorker` wraps
  the plugin's worker, because below Android 12 expedited work must provide a notification or it fails.
- **`BackupWatchService`:** a foreground service with the quietest notification, on by default while backup is on, with a switch.
  It hears new photos, the charger and Wi-Fi at once, whatever the maker does to jobs. Type `specialUse`, since `dataSync` is limited to 6
  hours a day on Android 15. If the app ever goes to Google Play this type has to be declared and explained.
- **A log** (`backup-log.txt`, at most 64 KB, no file names) written by both sides, on the Backup page to copy, because the emulator cannot
  say what a Xiaomi does.

The periodic job stays as a net under all this.

## Consequences

Measured on the emulator (Android 13), release build, app closed, photo to server: 6 s, also with the screen off and in forced deep
idle, after the process was killed, and after a restart with the app never opened. A set time in deep idle started on the second. The
charger within a second. Not measured on real phones or on Android 14 and up: that is what the log is for.

A permanent notification, which the owner accepted with the switch explained. It is the first thing to remove if the log shows jobs alone
are enough on real phones.

## Update, 2026-11-09 (Fifteenth plan, K203 to K205b, K220 to K222)

- **The charger.** `BatteryManager.isCharging()` and a job's charging condition follow Android's own "charging" state, which turns
  true only once the level has gone up or at about 90%. On the Xiaomi this was the 20-minute wait, and the reason "only while
  charging" refused even with the app open; the Samsung seemed instant because it was above 90%. Both sides now ask whether a charger is
  connected (`EXTRA_PLUGGED`). Backups now start when the cable goes in, not at 90 to 100%, which is also when the phone was hottest.
- **Heat.** Android's thermal status first (Android 10 and up, set by the maker for that phone), battery degrees as a backstop: 44 °C or
  "severe" pauses what starts by itself, said in a notification and on Home, and it goes on by itself below 40 °C; 50 °C or "critical"
  stops a run the person started too, who is told when it gets hot. The limits are deliberately high (fast charging alone reaches 40 to
  44) and every reading goes in the log, to set them from real phones.
- **The net costs nothing now.** The regular check is native (`CheckWorker`): it looks at the newest photo id, the next set time and
  whether something was left, and starts the Flutter run only then. The old Flutter periodic task is cancelled. The charger, Wi-Fi, a
  restart and a cooler phone go through the same question, so plugging in no longer shows a notification for nothing.
- **The service only where it is needed.** Measured on the emulator (Android 13, release, app closed, screen off): an app free of
  battery limits gets a new photo to the server in 8 s without the service (three runs). What jobs cannot do is hear a charger at once.
  So the service, and its permanent notification, run only when the app is not free of battery limits, or "only while charging" is on,
  or a run stopped by the person waits for the charger. "Hide the notification" is gone from the Backup page.
- **Not settled:** in forced deep idle neither way delivered within 90 s today, though the service did in 6 s when this ADR was written.
  A photo is taken with the screen on, which ends deep idle, so the measurement that counts is the one above; the log on the owner's
  phones says the rest.
- **Notifications.** Channels are named for what they are ("Backups and transfers", "Ready to back up", "Music"); the old ones under
  "KeptBox" are deleted. Progress changes at most every 15 s and silently, against a light that blinked at every update on the Xiaomi.

## Update, 2026-12-07 (Sixty-first plan): a backup that is cut off

The owner closed the app by mistake in the middle of a backup. It stopped; opened again it said it was going on, Back up now did
nothing, and only turning the albums off and on seemed to help. All of it was repeated on the emulator with their version.

**Why.** `audio_service` ends the Flutter engine when the app is swiped away, while the process lives on. The run died without letting go
of its lock, and nothing else began until that lock was 90 s old. Besides, a request had no limit: on a connection that ended
without a word the run stood still, and neither Stop nor Back up now reached it. The server had its half of this: it held an
unfinished file for the dead connection, and told every later request 423 for as long as that connection stood. Behind a proxy that
can be hours.

**Decision.**

- **The lock says whose it is** (process, its start time, the run; `run_lock.dart`). Of a process that is gone it counts for nothing;
  within the same process it is dead after 20 s without a beat. Whether a run goes on is asked of the lock, not of when it last spoke.
  A run that lost its lock writes nothing down any more.
- **The app's run is handed over.** When the engine goes, Android's side sees that a run was open and starts the background task at once
  (`BackupRun`, `SendWorker`). `ContinueWorker` looks again after 2, 4, 8 … 60 minutes, should the whole process have been killed. What
  was asked for by hand is written down until it is done. While the app's own run goes, `BackupRunService` keeps the process alive.
- **Every request of a backup has a limit** (`patience.dart`): for silence, not for how long it takes, so a slow line is not taken for a
  dead one. Stop ends what is under way. A run that does not end within 8 s of Stop is left behind. Small requests are tried up to four times.
- **Stop holds.** It clears what waited behind the run. When it was pressed is written down as well, and a background task that had begun
  before (it may wait for the server for a minute, with no run yet that Stop could reach) does not start one after it.
- **The server gives an unfinished file to a newer request** when the one before it has brought nothing for 10 s (`drive/upload.go`). The old
  one is ended first and has let go before the new one begins, so two never write at once. One that still brings something is
  never cut off: the newer request gets 423 as before. Uploads through a link and cancelling work the same way.

**Not changed:** a run stopped by the person stays stopped. Force stop in Android's settings ends everything until the app is opened; no
app can do anything about that.

## Update, 2026-12-21: away from the server

**Why.** Out of the house, with a server that is reached at home only, every run looked through all the folders first and found out
afterwards that nothing could be sent. Android's "Preparing the backup" stayed in the panel meanwhile, and at times after it.

**Decision.**

- **A run asks for the server before it looks at anything** (`BackupMonitor.reaches`, `Connection.answers`). No answer: nothing is looked
  through, no notification is left, and the backup page says that the server cannot be reached. A server that goes away in the middle
  of a run (no line, or 503) ends it the same way.
- **What was asked for is kept**, one folder or all, and tried again: at once when the open app sees the server answer, and by
  `ContinueWorker`'s times when the app is closed. It stays written down until the server has answered, as the app may be ended
  while it asks. Stop and signing out clear it, also in the middle of asking, and Android's next try with it.
- **A Wi-Fi's sign-in page is not the server.** It answers anything with a page, often as a 200, so the health answer has to be
  the server's own words, not only its status.
- **Such a try is quiet.** It starts as ordinary work, not as expedited work, for which Android asks a notification at once
  (`SendRules`); the notification comes when the server has answered and the run begins.

## Update, 2026-12-23: only what changed (ADR 0089)

A run no longer goes through all albums for each new photo, the app's opening starts one only when something changed or was left, and the look every six
hours is gone.
