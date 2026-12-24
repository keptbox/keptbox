# Questions

### Is it free?

Yes. KeptBox is free software under the AGPL-3.0. Features people need will never be paid, and no free feature will move behind a
paywall. If it is useful to you, you can [support it](https://github.com/keptbox/keptbox#support-keptbox).

### Is there an app for iPhone? For my computer?

For Windows, macOS and Linux there is a [program that keeps folders the same](/use/computer). On an iPhone, use the web app in the browser; an app is on the
[roadmap](/about/roadmap).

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
