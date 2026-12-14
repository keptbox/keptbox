# Phone backup

The Android app sends your photos, videos and any folder you choose to your server, also while it is closed.

<Shot phone name="phone-backup" alt="The Backup page of the app" />

## Turn it on

1. In the app, open *Settings → Backup*, tap **Photos and videos** and turn on **Back up new photos**.
2. Under **Photo albums**, choose which of the phone's albums go. They can become albums on KeptBox too.
3. Allow the app to **run in the background** when it asks. Many phones stop apps to save the battery, and then
   backups only run while you have the app open.

Photos go soon after you take them, and wait for Wi-Fi. With **Also on mobile data** they go without it too, and then videos
have a switch of their own.

## Other folders

**Add a folder** on the Backup page takes any folder of the phone, such as the one with WhatsApp's pictures. Each folder has its
own card, and behind it its own choices: where it goes (**My files** or the [vault](/use/vault)), when, whether on mobile data too,
and how many older copies to keep.

## For all of them

These are on the Backup page, below the folders, and count for photos and folders together:

- **Mobile data limit a month**: how much backups may send over mobile data. A file that would go over it is not started and
  waits for Wi-Fi. Choose an amount or type your own, in MB or GB.
- **Only while charging**: everything waits for the charger.

**Back up everything now**, under your folders, does not wait for its time. **Recently sent**, at the foot of the page,
lists what went last.

## Free up space

**Free up space** lists what is on the phone and also on your server, and deletes it from the phone if you say so.
It does not go by names: the server reads its own copy and compares it with the phone's byte for byte, once for the list
and again just before deleting. If the server cannot be reached, nothing is deleted.

::: warning
After that, your server holds the only copy. Have a [backup of the server](/run/backups) first.
:::

## If it does not run

- **Is it waiting?** The Backup page says what for: Wi-Fi, the charger, or the phone to cool down.
- **Does the phone stop it?** Look for the battery settings of KeptBox in the phone's own settings, and allow it to run in the
  background without limits.
- *Settings → Logs* shows what it did and when.
