# ADR 0093: The computer's own folders, and its battery

Status: accepted · 2026-12-24. Builds on ADR 0033 and ADR 0090.

## Context

People keep their files on the Desktop, in Documents and in Pictures, not in a folder made for KeptBox. Keeping them meant adding three folders by hand and
finding where the system has them. On a laptop away from its charger the sync also took from the battery without being asked.

## Decision

**One page for the three folders.** *Back up this computer* is on the first page and among the folders, as long as one of them is not kept. The folders stay
where they are. Each becomes a kept folder like any other (ADR 0033), in “<computer> backup” on the server, on the disk chosen. It is the same sync, both
ways: what is deleted goes to the trash on the other side, and many files gone at once are asked about first.

**Where they are is the system's answer**: `user-dirs.dirs` on Linux, the known folders on Windows, the home folder on a Mac.

**OneDrive's are not offered.** It keeps them on a server of its own, and two programs at the same files undo each other's work.

**What is there already is asked about.** A computer set up again finds its own backup and gets its files back; another one of the same name would bring in
somebody else's. So the person says yes first.

**On a Mac, the libraries of Photos, Music and TV are left alone**, on both sides. Each looks like one file and is a database in use: half a copy of it
is broken.

**Pause on battery** is a setting, off at first and only on a computer that has one. It goes on when plugged in. *Resume* goes on at once, until the next
time it is unplugged. The system is asked every half minute, and only while the setting is on.

## Not done

iCloud's own Desktop and Documents are not recognised. A battery saver mode of the system is not looked at.
