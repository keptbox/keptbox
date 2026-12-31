# ADR 0138: What a phone believes of the server

Status: accepted · 2026-12-31. For 0.10.10.

## Context

The phone writes down what it sent, so that nothing goes twice. That list is true of the server as it was then. It is not true any more

- after a backup of the server was put back: what came after that backup is not there, and the phone goes on saying "backed up";
- after a server was set up anew at the same address: nothing is there.

The files kept on the phone have the same question the other way round. One that left a kept folder on the server leaves the phone too, and after a backup was put back, "left" and "lost" look the same. The computer program
answers this since ADR 0108; the phone had no answer.

## Decision

**The mark goes along.** With each run of the backup the phone sends the last mark the server gave (ADR 0108) and hears whether the server is still past it. It takes a new mark at the end of a run, and every two minutes in a
long one. Whatever goes wrong with the question leaves the mark as it was and is never in the way of the backup.

**Another root folder means another server** (or another account): all that was written down of the old one is forgotten. The choices stay: which albums and folders, where to, and when.

**A server that went back is asked what it lost.** `POST /files/gone` with `never: true` says which of the missing files the person's journal has no word of. Those were lost with the backup and go again. One that somebody deleted has its
entry in the journal and stays deleted. A server from before this field answers with all that is missing: one too many is better than one too few. Albums that are missing are made again, with their photos.

**Folder files** have no ids on the phone. All of a folder is compared again by name, length and date, and what is not there goes.

**Kept files that the server lost stay on the phone by themselves,** each as one kept for itself. A file of which the server has an older text is kept beside the server's, with the day in its name.

**A kept file that the server has no more is known to be so** (`alone`), whatever the reason. Then

- "On this phone" does not say that it stays on the server, asks before it is deleted, and offers to upload it. After that it is kept as what it is on the server from then on;
- signing out says how many there are, and so does "Before you remove the app". With the server out of reach, signing out says so of all that is kept: with a server that is gone for good these are the last copies.

**The same account at another address of its server is the same account.** What the phone keeps and knows stays, by the id of the account's root folder. The address is no part of who the
person is.

**A file saved to Downloads** has no id of the server. The app says of it only what it knows: deleting it changes nothing on the server.

## Not done

- A file deleted on purpose in a backed-up *folder* before the backup was put back comes again: there is no id to ask for. The same with photos and a server from before `never`.
- Photos older than the day the person chose to begin with are not sent again.
- A backup put back between two marks of one run (two minutes at most), or before the next run after one that was stopped by hand, goes unnoticed when the journal has the same entry under that number.
- Signing in as somebody else, after the sign-in ended by itself, clears what is kept as before: it is another person's, and is not shown to the one who signs in now.
- A kept folder goes back as one folder with its files: the phone does not know which folders were inside it.

## Tests

`mobile/test/server_back_test.dart` runs the backup and the kept files against a server with a journal that can be put back. The words are in `phone_files_test.dart`, `lock_test.dart` and `removal_test.dart`, the address in
`camera_test.dart`; the server's answer in `server/internal/drive/verify_test.go` and `server/internal/api/verify_test.go`. Each part of the change was broken once, and a test fell.
