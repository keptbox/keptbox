# Bringing files in

Under *Settings → Files → Bring in files*, KeptBox fetches your files from where they are now. Everything comes into a
folder of its own in My files, and nothing changes where it comes from. It goes on in the background, so you can close the page.

<Shot name="bring-in" alt="Bring in files: choose where they are" />

## From Nextcloud, ownCloud or a NAS

Enter its WebDAV address, as its own settings show it, with your username and password. They are used for this import only
and not kept.

## From Google

1. At [takeout.google.com](https://takeout.google.com), choose Drive and Google Photos, as `.zip` files.
2. When Google has made the zips, download them and upload them into My files.
3. Choose one of them in *Bring in files*. Photos keep the date they were taken.

## From Immich

Enter the address you open Immich at, and an API key: in Immich, under *Account settings → API keys → New API key*. The key
needs to read assets, albums and the user, and to download assets; it is used for this import only and not kept. If Immich runs
on the same server as KeptBox, use its network address (such as `http://192.168.1.20:2283`), not `localhost`.

Photos and videos come into a folder named *From Immich*, a folder for each year, with the date they were taken. Albums become
albums of the same names, and favorites stay favorites. Archived ones come too; trashed ones and the locked folder do not. Run it
again later and only what is new comes: what is already there, with the same name and size, is not brought twice.

The people you named in Immich get the same names in *People*, once KeptBox has found their faces. Those hidden in Immich do not.

## From Dropbox

This shows only if whoever runs the server has set a [Dropbox app key](/run/settings). Open Dropbox from the window, allow
KeptBox, and paste the code it shows.

## From a disk

For a lot of files, the fastest way is to copy them on the server itself into `files/<username>/` in the data folder. They show
up by themselves. If they are to stay on their own disk, [attach it](/run/disks).
