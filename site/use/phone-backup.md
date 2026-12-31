# Phone backup

The Android app sends your photos, videos and any folder you choose to your server, also while it is closed.

<Shot phone name="phone-backup" alt="The Backup page of the app" />

## Turn it on

1. In the app, open *Settings → Backup*, tap **Photos and videos** and turn on **Back up new photos**.
2. Under **Photo albums**, choose which of the phone's albums go. They can become albums on KeptBox too. An empty one is left out,
   unless you turn on **Create empty albums too**.
3. Allow the app to **run in the background** when it asks. Many phones stop apps to save the battery, and then
   backups only run while you have the app open.

Photos go soon after you take them, and wait for Wi-Fi. With **Also on mobile data** they go without it too, and then videos
have a switch of their own.

The app does not go through your albums each time: it asks the phone what is new, and sends only that. If nothing is new, opening the app
starts nothing. Once a week, while the phone charges, it looks at every photo to be sure none was missed.

A photo you edit on the phone goes again. The one sent before stays on your server too.

**Which photos go**: all of them, those you take from today on, or those from a date you choose. Older ones stay on the phone only. A photo
you send yourself always goes, however old it is.

**Folders on the server**: everything goes into one main folder, such as *Photos*. In it you can have a folder for each album or none, and
folders by year, by month or by day. You also choose which comes first: *Photos/Camera/2026* or *Photos/2026/Camera*. The page shows how it
will look. An album can still have a folder of its own somewhere else.

If you change it later, the app asks whether the photos already on your server are to move too, and shows you the folders as they will be,
with how many photos in each. Nothing is deleted or sent again, and what is in your albums and favorites stays in them. If you say no, you can
still do it later on the same page.

This goes for photos that came from Immich too. Which album one belongs to is what your phone says if it has the photo, or else the album in
KeptBox that it is in. A photo in no album stays in the folder of its year, and the app says how many those are.

**Photo albums** also says how much of each album is backed up. **Check all again** there looks for every photo on your server and sends
what is missing, also what you deleted there.

## Other folders

**Add a folder** on the Backup page takes any folder of the phone, such as the one with WhatsApp's pictures. Each folder has its
own card, and behind it its own choices: where it goes (**My files** or the [vault](/use/vault)), when, whether on mobile data too,
and how many older copies to keep.

**What goes** is up to you. A new folder waits until you leave its page, so there is time to choose:

- **From which date**: files last changed before it stay on the phone only.
- **Sub-folders**: turn off those that are to stay, *Download* without *Download/Telegram* for example. A new sub-folder goes too, until you turn it off.
- **Excluded**: hidden files, file types, words in the name, and files larger or smaller than a size.

Leaving something out never deletes what is on your server already.

**Another time** gives a folder a second time, or more: weekdays at 23:00 and the weekend at 10:00.

**See what would go** looks through the folder and changes nothing. It says how many files would go and how much that is, from which sub-folders, and why
the rest stays.

**Compare from the start** is for when something seems to be missing on your server. Every file is looked for there, and what is missing is
sent again, also what you deleted there. What is there is not sent twice.

A folder that goes into the vault works the same way: what you delete in the vault does not come back by itself, and **Compare from the start** sends
it again. If you empty the vault altogether, everything goes again.

### Remove from the phone after sending

For screen recordings, voice recordings or downloads, a folder can empty itself: **Remove after sending**, after a day, a week or as long as you say. It is
off until you turn it on, and Android asks you to allow it for that folder.

Before a file goes, your server reads its own copy again, and it is compared with the phone's. Only what is the same, and was neither changed nor
sent lately, leaves the phone. After that your server has the only copy, so [back the server up](/run/backups) as well.
If a new file later has the name of one that left, it goes beside it as *Recording 1 (2)* and never in its place.

You cannot turn this on for a folder that goes into the vault or into a folder somebody shares with you.

### A new phone

Your server keeps the settings of these folders. On a new phone, or after installing the app again, the Backup page offers to
set them up as they were. Android lets no app into a folder by itself, so you open each one once; the app begins at the right place. It is also under
**Add a folder**. Folders that go into the vault are not among them: the server is told nothing about those.

An album or a folder can also go into a folder somebody on your server shares with you: tap where it goes and choose **Shared with me**.
If it is no longer shared with you, that part waits and says so.

## For all of them

These are on the Backup page, below the folders, and count for photos and folders together:

- **Mobile data limit a month**: how much backups may send over mobile data. A file that would go over it is not started and
  waits for Wi-Fi. Choose an amount or type your own, in MB or GB.
- **Only while charging**: everything waits for the charger.
- **Battery**: at 15 percent or less, or while the phone's battery saver is on, the backup rests and goes on by itself later.
  On the charger, or when you start it yourself, it runs anyway.
- **Night backup**: for the first big one. The screen goes dark and stays on, several files go at once, and in the morning it says what
  went and what did not. Put the phone on its charger.
- **Weekly summary**, under **Speed and notifications**: once a week a notification says what was backed up and what was not.

- **Button in the quick settings**, under **Speed and notifications**: *Back up now* beside Wi-Fi, when you pull the screen down. It starts without opening the app.

**Back up everything now**, under your folders, does not wait for its time. **Recently sent**, at the foot of the page,
lists what went last.

## Free up space

**Free up space** shows what is on the phone and also on your server, the largest first. Choose what may go and tap the bin: it leaves
the phone at once and for good, so that the room is free, and stays on your server.
The list goes by what the app noted when it sent each file, so it is there without a wait. Deleting does not trust that note: the server
reads its own copy and compares it with the phone's byte for byte, just before each file goes. What is not the same stays on the phone, and
if the server cannot be reached, nothing is deleted.

Photos that reached the server another way, copied from a computer say, are not in the list yet. **Look for them**, under it, finds them.

::: warning
After that, your server holds the only copy. Have a [backup of the server](/run/backups) first.
:::

## After the server was put back from a backup

The app notices when your server is older than what the phone sent, or was set up anew at the same address. What is missing there goes
again by itself, also into the albums. Photos you deleted there stay deleted. Of a whole folder the app sends everything that is not there,
also what you deleted.

Files you keep on the phone with **Keep offline** stay there, even if the server no longer has them. **On this phone** says so of each,
asks before it deletes one, and **Upload to…** puts it back on the server. If the server is gone for good, save them there before you sign
out: signing out deletes what is kept on the phone, and the app asks first.

## If it does not run

- **Is it waiting?** The Backup page and **Jobs** (in Settings) say what for, and how many files: Wi-Fi, the charger, the battery, the
  phone to cool down, or something for you to mend, such as a server whose disk is full.
- **Does the phone stop it?** Look for the battery settings of KeptBox in the phone's own settings, and allow it to run in the
  background without limits.
- *Settings → Logs* shows what it did and when.
