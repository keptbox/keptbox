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

If you change it later, the app asks whether the photos already on your server are to move too, and shows you one of them: where it is, and
where it goes. Nothing is deleted or sent again, and what is in your albums and favorites stays in them. If you say no, you can still do it
later on the same page.

**Photo albums** also says how much of each album is backed up. **Check all again** there looks for every photo on your server and sends
what is missing, also what you deleted there.

## Other folders

**Add a folder** on the Backup page takes any folder of the phone, such as the one with WhatsApp's pictures. Each folder has its
own card, and behind it its own choices: where it goes (**My files** or the [vault](/use/vault)), when, whether on mobile data too,
and how many older copies to keep.
With a date under **From which date**, files last changed before it stay on the phone only.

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

## If it does not run

- **Is it waiting?** The Backup page and **Jobs** (in Settings) say what for, and how many files: Wi-Fi, the charger, the battery, the
  phone to cool down, or something for you to mend, such as a server whose disk is full.
- **Does the phone stop it?** Look for the battery settings of KeptBox in the phone's own settings, and allow it to run in the
  background without limits.
- *Settings → Logs* shows what it did and when.
