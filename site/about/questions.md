# Questions

### Is it free?

Yes. KeptBox is free software under the AGPL-3.0. Features people need will never be paid, and no free feature will move behind a
paywall. If it is useful to you, you can [support it](https://github.com/keptbox/keptbox#support-keptbox).

### Which devices does it work on?

The server runs on Linux. For using it there is the web app for any browser, an Android app, and a [program for Windows, macOS and Linux](/use/computer).

### Does it work on an iPhone?

Yes, in the browser: open your server's address in Safari. You see your files, photos, albums and music there, and you can share and upload. New photos do not go
to the server by themselves yet: that needs an app, which is on the [roadmap](/about/roadmap). On Android it works today.

### Is it for photos, or for files?

For both, in one place. Photos have a timeline, the people in them, a map, albums, memories, search by the words in a picture, and a clean up of photos you have
twice. Files have folders, search inside documents, old versions, sharing and WebDAV. [Everything it does](/start/features)

### Can it use the photos and files I already have?

Yes. [Attach a disk](/run/disks) or copy a folder into `files/<username>/`, and what is in it shows up as it is. From another service, KeptBox
[brings your files in](/use/bring-in): from Immich with the albums, favorites and names of people.

### Is it safe to keep my files in it?

Your files stay ordinary files on your disk, and deleting, replacing and even a whole folder can be undone. More than 3,800 automated tests pass before every
change, and the code that guards files, accounts and links is attacked on purpose. [How it is checked](/about/security)

As with any storage, keep a second copy. KeptBox makes [a backup every night](/run/backups) if you give it a place.

### Can I keep using the folder with other programs?

Yes. Change files in `files/<username>/` as you like, and KeptBox follows. Files changed there keep no old versions, though, because KeptBox
sees the change only after it happened.

### Where can it run?

On a Linux server with a 64-bit processor: Ubuntu, Debian, Fedora or another, on a PC, a Raspberry Pi or a rented server. On a NAS that runs
Docker and has a 64-bit processor, the image should work too.

### Does it work without the internet?

Yes, at home everything works on your own network. The pictures of the map need the internet.

### Can several people use it?

Yes. Each gets an [account](/run/people) with files of their own, and you can [share](/use/sharing) folders and albums.

### What happens when the disk is full?

Uploads are refused before the disk is quite full, so that the database can still be written, and you can still sign in and delete things.

### Who makes it?

One senior software engineer and Claude, an AI, as a team. The engineer decides what KeptBox is and how it should feel, uses it every day
on a real home server and real phones, tries every build, and sends back what is not good enough. KeptBox is built with Claude Code as a development tool, and it is
what came out of hundreds of those rounds.

Every change has to pass all the tests, and every decision is
[written down with its reasons](https://github.com/keptbox/keptbox/tree/main/docs/adr), so you can judge the work yourself.
