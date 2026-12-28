# ADR 0033: The desktop client is written in Go

Status: accepted · 2026-11-11. Replaces the parts of
ADR 0002 and of the README that plan one Rust engine shared by desktop and mobile. Nothing of the
client is written yet.

## Context

ADR 0002 planned a Rust core, written once, for desktop and mobile, with the vault's cryptography
compiled to WebAssembly for the web. That premise is gone: the Android app is Dart with its own
client, and the vault is written in Dart and TypeScript. A Rust core would now serve the desktop
alone, as a third language beside Go and Dart, for one maintainer.

## Decision

The sync engine and the desktop program are Go.

- **The engine is tested in one process with the real server.** The server is Go, so a test can
  start it, several clients and an unreliable network between them, and run thousands of random
  histories a minute against the code that ships, not a model of it. For software whose faults
  lose files, this is the strongest reason.
- **It reuses the server's own rules**: file names (ADR 0003), hashing, resumable uploads, the
  change journal's types. One implementation of each, not two that drift apart.
- **It is a proven choice for this exact job.** Syncthing and rclone are Go and run on Windows,
  macOS and Linux.
- **One language fewer.** Go and Dart, and TypeScript for the web.

Shape: one background program per person that syncs and holds the state, with a tray icon, and its
settings as a small local page or window. It is built for Windows, macOS and Linux from one tree.

## What this costs

- **Screens.** Go has no first-rate desktop toolkit. The client needs few: a tray menu, settings,
  the list of conflicts. If that proves too little, the window can be made with a web view around
  the same local page; the engine does not change.
- **Files on demand** (shown without being downloaded) need each system's own interface: Windows'
  Cloud Files API, a File Provider extension in Swift on macOS, FUSE on Linux. From Go the Windows
  one needs a small native helper. macOS needs the Swift extension whatever the engine is written
  in. These helpers talk to the engine over a local socket. This is later work,
  and the first client does not have it.
- **The vault on the desktop** needs the vault's formats in Go as a third implementation, checked
  against the same test vectors as the Dart and TypeScript ones.

## Not chosen

- **Rust with Tauri**, as planned: better screens and the best bindings for Windows' Cloud Files
  API, but a third language, no shared code with the server, and tests against the real server
  only across a process boundary.
- **Flutter desktop**, reusing the app: its background work, tray and file watching on three
  systems are the weak parts, and they are the whole job here.

*The client keeps away from names, links, empty mount points and servers that went back in time, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*

Later (2026-12-26): what the program believes of a server. The session goes to the server signed in to and to its own https address, never
on to another one. The place of an upload is only taken when it is one, on this server. A name the server gives a file is a name, not a
path. A folder made there has to be the one asked for, and a list with two entries of one name is not used. The kept folders belong to the
person whose top folder was noted down at sign-in (`root` in the settings): when a session ended and somebody else signs in, or on
another server, they are forgotten here, as in signing out, and nothing is deleted on either side.

