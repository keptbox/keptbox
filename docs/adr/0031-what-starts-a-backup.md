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

## Update, 2026-12-27: the server is asked before anything starts, and a phone whose jobs come late is noticed

**Why.** The owner, away from home with an Android 11 phone: "Getting the backup ready" again. What was decided on 2026-12-21 holds only after a first run has
failed. The first photo after leaving home still went as urgent work, for which Android wants the notification before the work begins; and the run
then had the patience of half a minute before it called the server away. Repeated on the emulator: 36 s, on Android 11 and 16. And each further photo
outside woke the whole app for the same half minute, without a word but not without the battery. The same day: a Samsung, free of battery limits, sent new
photos later than the Xiaomi, which is not free of them. Only the latter has `BackupWatchService`; the former was left to Android's jobs.

**Decision.**

- **Android's side asks the server itself** (`ServerThere`): one request to `/health` at the addresses the app knows, without the sign-in and without Flutter, 2.5 s at
  most. Only its yes lets a run show itself before it has begun: urgent work, as before. No yes: a quiet run makes sure. From then on, for as long as the server is
  silent, **nothing is started** for a new photo, a charger or a try whose turn has come: only that one request goes out, 6 s at most. Once in six hours a run
  makes sure all the same. What cannot be told from there (a certificate, a network Android holds back from the app, somebody who takes the connection and says nothing in time) is
  left to a quiet run each time. Who answers is still for the run to find out: it wants the server's proof before it sends anything.
- **New photos that may go on Wi-Fi only start nothing on mobile data.** Wi-Fi is listened for then.
- **What stopped for want of Wi-Fi goes on when Wi-Fi is there.** A flaw found on the way, in all versions so far: a run on mobile data that reaches the server (a tunnel, an address on the
  internet) stops at photos that have to wait for Wi-Fi. They are not new after that, and nothing else said that they wait: Wi-Fi came, "nothing waits" was written, and they lay there until the
  next photo, until the app was opened, or for hours. Nothing was lost. The app now says it (`leftForWifi`), and Wi-Fi, or the regular check while on it, starts the run.
- **Wi-Fi counts once the phone uses it.** Android says that one is there a moment before that, and until it has seen that the new one carries, all goes over mobile data. A run
  that started in that moment found no Wi-Fi. If the phone does not take it into use within 20 s, Android's own job says it later.
- **On a Wi-Fi that does not lead to the server its end is listened for, whatever waits.** With photos waiting for Wi-Fi it was put off for an hour instead, and coming home in that hour was not
  heard on phones without the service. Nor is such a delay waited out once Wi-Fi is gone.
- **On the phones of some makers the app listens for new photos itself, also when it is free of battery limits**: those that stop apps on top of what Android does, and have a page of their own
  for it (Samsung, Xiaomi, Huawei, Honor, Oppo, Realme, OnePlus, Vivo). Only to wait for a late photo would leave the first one on each such phone late. Thought of and dropped: the service on every phone until
  the jobs have come on time three times. Beside the service they do, which proves nothing for the time without it.
- **On all others a phone whose jobs come late is noticed.** With each new photo of the camera it is looked how long ago it was done, and with each run how long ago it was asked for. The usual is 4 to 12 s. More
  than 20 s, or a photo that only the regular check found: the app is free of battery limits and that phone's maker holds the jobs back all the
  same. From then on the service hears the photos there too, with its quiet notification. It is written in the log. Not counted: a phone that saves its battery, and more than
  twelve hours, which is a phone that was off.
- **A gallery that does not come to rest** holds a new photo up for 10 s at most, not 30, and in the service not without end.
- **Taken, and the phone locked at once**: the service keeps the phone awake for the few seconds until the run is asked for, 7 as a rule and 13 at most. Only for what comes into the gallery with the
  screen on; pictures of a chat that come at night keep nothing awake.
- **A photo taken while a run goes on gets its own when that is over** (`BackupTriggers.meanwhile`). Android keeps no second request beside the one there is, so the photo's was dropped; and a run
  through a folder looks at no photo, one that only asks the server something neither, and the app's own had looked before. The photo lay there until the next one, or until the regular check,
  up to an hour. Asked for once for each state of the gallery (`SendRules.cameMeanwhile`), so that a run that cannot send it does not go round in a circle.
- **A photo that its camera shows late is heard too.** A camera that works on a photo for a while hides it from other apps until it is done, and one taken after it may be shown first, with the higher
  number. The service and the look after a run went by the highest number and passed over the first one, which then waited for Android's own job, late on the phones that need the service, or for the next photo.
  From Android 11 both go by the gallery's own count of its changes, as that job does (`PhotoNews.changed`). As Android brings the service back after its process was ended, it looks once as well.
- **Stop holds for new photos too.** The run knew it already, and did nothing; but each new photo had woken the app and shown "Getting the backup ready" for that. Android's side is told when Stop
  was pressed, and holds them back as long as the app would: six hours, or until the charger is on, somebody starts the backup, or the app is opened anew, which starts it as ever (`SendRules.stopped`). Not when nothing was
  going on as Stop was pressed: then there was only a try to end.
- **A run that Android stopped no longer holds up the next ones.** Android stops a job as its network goes, and WorkManager tries it again 30 s after it was asked for, then 60 s, then 120, and so on up to
  five hours. Until then it is the one there may be, and every new photo, each Wi-Fi and the regular check asked in vain. A few minutes at the edge of a Wi-Fi's reach made hours of it, also at
  home. Now what asks takes its place, and the pauses begin at 10 s. Not if the process went with the run: then only a photo, the button and a set time do, so that a run that brings the app down does not
  begin anew with each Wi-Fi the service hears of as it comes back (`SendRules.takesOver`).
- **The whole app no longer runs with nobody there.** The music's service belongs to it, and Android starts the app for whoever binds to that service. The music plugin did, in the engine of each
  backup in the background, and the phone's Bluetooth does as it comes on. With no window the app took itself for open: it signed in beside the backup, began one of its own, also when the person
  had just pressed Stop, and stayed for as long as the process did, which on a phone with the service is for days. Two changes. The plugin is a copy of ours with one flag more, for which its
  author had left a note (`mobile/third_party/audio_service`): only the app's own engine has to do with the music. And where Android starts the app for somebody else, its start stops
  short of the first page until there is a window (`windowOpens`); the music's controls are up by then, so that headphones find them as before.
- **Only the server's own "ok" is a yes.** Another device at that address that answers with a "status" of its own is none. A server that says 503, its disk away, is asked again by a quiet run.

**Measured** on the emulator, release build, the app closed, unplugged: at home 5.8 s from the photo to the server on Android 11 and 6.2 s on 16, as before (5.8 and 6.9). Away: no
notification on either, before 36 s of it; the second photo starts no run. Two photos taken away were on the server 5 s after the Wi-Fi of home came on. With the
photo's job taken away from the app (Android 16) the regular check found the photo, and the service was on from then. Taken on mobile data with the server in reach, for Wi-Fi only: there 4.9 s
after Wi-Fi was turned on, on both, where the version before had not sent it after 23 s and had nothing set to do so. A foreign Wi-Fi in between: the server is asked, one quiet run, then only the end of
that Wi-Fi is waited for; home after that in 4.9 and 5.3 s. A film of 300 MB cut off by the loss of Wi-Fi went on 12 s after it was back, and is the same byte for byte. The phone locked right after the photo:
4 to 5 s. **Not measured:** a real Samsung.

**And of the last four**, the version before beside this one, on Android 11 and 16. A photo taken while a folder of 120 to 360 MB went up, by its button and at its set time with the app closed: on the
server 1 to 2 s after the folder was through; before, not in the 25 s after it, and with nothing set to send it. A photo right after Stop: no notification, 0.03 s of processor time, and it
goes 3 s after the charger is on; before, 0.9 s, the notification, and the photo sent all the same, by the app that nobody had opened. One photo in the background, each time from a new process: 0.54 s
of processor time, before 0.70 (three and four times); held in memory after it 66 MB, before 98. Music, on Android 16: plays on with the app swiped away and while a photo is sent, and headphones pause
it and go on, also with the app closed. A film of 200 MB sent by hand with the app swiped away meanwhile arrived the same byte for byte.
**And a photo of 60 MB behind a line of 2 MB/s, the Wi-Fi cut in the middle five times** (Android 16): the tries began 30, 60, 120 and 240 s after it was asked for, the next was set for 480 s, and all that was heard
meanwhile, seven times Wi-Fi and twice the look after a run, was dropped. Now the longest wait after the Wi-Fi was back was 11 s, a photo taken then was on the server after 14 s, and the big one arrived the same byte for
byte. On Android 11, with four cuts, 27 s, most of it the big one going first.
**And a photo hidden by its camera until one taken after it had gone** (Android 11, the job for photos taken away, so that only the service hears): never in 41 s before, now on the server 5.1 s after it was shown.

## Update, 2026-12-23: only what changed (ADR 0089)

A run no longer goes through all albums for each new photo, the app's opening starts one only when something changed or was left, and the look every six
hours is gone.
