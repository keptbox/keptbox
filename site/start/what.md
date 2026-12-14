# What KeptBox is

KeptBox keeps your files and photos on a machine of your own: an old PC, a small server or a Raspberry Pi. You open
them in a browser or in the Android app, from home or from anywhere you allow.

<Shot name="files" alt="A folder of documents in the web app" />

## What you get

- **Files**: folders, uploads of any size that go on after an interruption, search by name and inside documents, and
  previews of pictures, video, music, PDF and Office files in the browser. [More](/use/files)
- **Photos**: all of them by date, on a map, in albums, and by the people in them. [More](/use/photos)
- **Phone backup**: the camera and any folder you choose, in the background. [More](/use/phone-backup)
- **Sharing**: links with a password and an end date, folders and albums shared with other accounts. [More](/use/sharing)
- **A way back**: a trash, old versions, and Rewind, which shows your files as they were on an earlier day.
  [More](/use/undo)

## How it works

The server is one program, `kept`. The web app and the database are inside it, so there is nothing else to run. Your
files are ordinary files in `files/<username>/` in its data folder. Files you copy in there by other means show up
within seconds.

## What you need

- A machine that stays on, with Linux on a 64-bit PC or ARM processor. A Raspberry Pi 4 or 1 GB of memory is enough.
- A disk with room for your files, and a second one for a copy of them.
- About ten minutes.

## Can I trust it with my files?

It is used every day on a real home server and real phones, and more than 1,600 automated tests pass before every change. Your files stay plain files on your disk, so
nothing is ever locked in. Keep a [backup](/run/backups), as with any disk: KeptBox makes one every night if you give it a place.
How it protects your files, and how to check that yourself: [Privacy and security](/about/security). Anything not right? [Tell us](/about/help).

Next: [install it with Docker](/start/docker), or [without](/start/linux).
