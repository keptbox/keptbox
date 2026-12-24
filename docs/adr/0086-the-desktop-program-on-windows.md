# ADR 0086: The desktop program on Windows

Status: accepted · 2026-12-23. Adds to ADR 0045 (the desktop program) and ADR 0083 (its packages for Linux).

## Context

The desktop program ran on Linux only. Its sync engine leans on things Linux gives: a rename that refuses to overwrite, a watch on each folder, a
socket that tells whether the program already runs, names with any letter in them. Windows has none of these in the same form, and where they differ a file can be lost.

## Decision

**One engine.** Windows runs the same sync engine, client and window. What differs is in files of its own (`*_windows.go`) and in the package
`internal/winfs`, which speaks to Windows; the rules for conflicts, the trash and unsent files are not written twice.

**Nothing is overwritten unasked.** A file that arrives is moved to its name with a call that fails when the name is taken, and replaces one only when it is
the version the engine has just looked at. A file held open by another program is left alone and tried again on the next pass.

**One watch for a whole folder.** Windows can tell of changes in a folder and everything under it through one handle. A handle on every sub-folder, as on
Linux, would keep people from renaming a folder that has folders in it while KeptBox runs. When Windows says it has lost count, the
whole folder is looked through. The same was missing on Linux: after too many changes at once the program heard nothing more until it was started again. Now it looks through everything there too.

**Junctions and symbolic links are not followed**, as on Linux. A drive that is not there is not taken for an empty one: nothing is deleted on the server.

**Names.** The server already refuses names Windows cannot hold (`CON`, a colon, a dot at the end, two names that differ only in case), so nothing is renamed here.

**It runs once.** A file only one program can hold decides that; a second start shows the first one's window and ends. The installer uses the same way to
ask a running KeptBox to finish what it writes and quit.

**An installer for one person.** `KeptBox-Setup.exe` needs no administrator: the program goes to `%LOCALAPPDATA%\Programs\KeptBox`, an entry to the
Start menu and one to the list of installed apps. A new version is installed over the old one. Uninstalling removes what the installer brought, each file by its name; synced
folders and settings stay. The session is kept in Windows' Credential Manager for this account.

**Built on Linux in a container** (`tools/desktop-windows.sh`) and tried in Wine (`tools/desktop-windows_test.sh`): the engine and the client against a real server, then the
installer, a second start, an update over the running program and uninstalling.

**New versions** come from the same signed list, as `desktop-windows-amd64`. The program tells of one and opens the release's page; it does not replace itself.

## Not done

- **Not signed.** A certificate costs money every year. Windows shows "Windows protected your PC" at the first start of the installer; *More info*, then *Run anyway*.
- No files on demand and no marks in Explorer. Both need parts that Explorer loads (the Cloud Files API and a shell extension).
- Only for 64-bit Intel and AMD processors. Windows 10 and newer.
- While KeptBox watches a folder on a USB disk, Windows may say the disk is in use when it is to be removed: pause or quit KeptBox first.

## Checked

- In Wine: files both ways, conflicts, renames, the trash, read-only files, a file held by another program, junctions, a missing drive, what is
  remembered after a restart, starting with Windows; changes heard within seconds, also after too many at once.
- **Not seen in Wine**, which does these differently: a name changed only in its letters' case, the new name of a renamed folder (Wine tells of the parent; the program then
  looks through it all), changes in folders that were there before the watch began.
- **Not tried yet:** a real Windows, its warning, its tray, and programs such as Word that save by replacing the file.
