# Review before the first release (December 2026)

A reviewer model read the whole source in ten subjects, each with a fresh start: signing in, sharing, paths
and room, WebDAV and previews, the vault, updates and backups, the web app, the Android app, loss of data, and
the desktop client. A second one then read it in six more: things done at the same time (two parts), what the
first round had changed, the rest of the Android app, files and servers of strangers, and albums, faces and lists.
Both worked on a copy without any secret, from which they could reach nothing else, and changed nothing. The
maintainers then checked every finding against the code before believing it.

This page says what was found and what became of it. Everything here was fixed before the first public release,
except where it says otherwise.

**How it was checked.** A finding that was real first got a test that fails on the old code, or the rule was
taken out once after the fix to see its test fail. Where that was not done, it is said below. The tests are
named `review77_*` and `review78_*`, or stand next to the older ones of the same part.

**What it does not cover.** Things done at the same time were looked for by reading, and tried in tests of two or a
few at once; nobody measured a server under real load. It is the work of
models checked by a model and by tests: no outside security firm has looked at KeptBox.

## Signing in and sessions

| Finding | What was done |
|---|---|
| A very long sign-in name was kept in memory for half an hour, so a stranger could fill the memory. The same through `X-Forwarded-For` | Fixed. Keys have a fixed length, and only an address counts as one |
| A code for the app, asked for before "sign out everywhere", still gave a session after it | Fixed. The code ends with the session that asked for it |
| Anyone who knows a name could keep its owner out by trying wrong passwords | Fixed. An address the account is signed in from goes on |
| A stolen session and the password were enough to turn off two-factor, or to add a passkey or an app password | Fixed. All three ask for a code as well when two-factor is on |
| An administrator's new password for someone left their app passwords working | Fixed. Passkeys stay, they are the person's own way back in |
| Two-factor codes could be tried all day: about 2 % a day with the password known | Fixed. 30 wrong codes a day, then a recovery code or a known device |
| "Type your password again" counted no wrong tries for the account | Fixed |
| An administrator's reset could be overwritten by a change that was under way | Fixed |
| Questions for a passkey had no upper number | Fixed |
| A cookie planted by a neighbouring subdomain could come before the real one | Fixed |
| Live updates went on after the session had ended | Fixed |
| The tokens of share links were in the log, when an answer was slow or failed | Fixed |
| The server's version was told to strangers | Fixed. It needs a session |
| Adding a member to a folder told whether a name exists, without limit | Fixed. One's own folder first, and limited like the search |
| The compose files open the port to the network next to the advice to trust a proxy | Fixed in the files and in the install page |
| Before the first account is made, whoever reaches the server sets it up, the database too | Accepted (ADR 0042). Set it up before you open it to others |
| A web page could reach a server that listens on this computer only, by a trick with names (DNS rebinding) | Accepted. It finds the sign-in page and nothing more, except before the first account is made |
| Sign-in tells, with effort, that an email and a name are one account | Accepted |

## Sharing

| Finding | What was done |
|---|---|
| A shared folder in the trash, or inside a folder in the trash, stayed open to its members | Fixed |
| A member could bring a file back from the trash to a place outside the shared folder | Fixed |
| Live updates told of a folder no longer shared | Fixed |
| Any folder named "KeptBox Vault" was hidden, and stayed behind when its folder went to another disk | Fixed. Only the one at the top of My files is the vault's |
| The vault's folder could be shared through the API | Fixed. Only the sealed files one by one, by the vault's own links |
| Uploads through a link that allows them no more held their room | Fixed |
| A link made for one account told others that it had ended | Fixed |
| With a shared folder inside another, a member could rename or move the inner one | Fixed |
| `HEAD` on a link gave the content's hash | Fixed |
| An upload that replaces by name replaces whichever file has the name when it ends | Accepted. The earlier content is kept as a version |
| Empty files through an upload link do not count towards its size | Accepted. They are ordinary files, and can be seen and removed |
| Whoever has an account can find the other accounts by name | Accepted, and said in ADR 0015 |

## Paths, room and disks

| Finding | What was done |
|---|---|
| What had come of unfinished uploads counted towards nothing: a quota could be passed, and the disk filled | Fixed. An upload holds all its room from the start |
| Copies, zips, WebDAV and imports looked for room without keeping it, so several at once passed the limit | Fixed. All of them hold it |
| A file from another service that tells no size was written whole before anyone looked | Fixed. It stops at the room there is |
| On an attached disk a symbolic link could lead into KeptBox's own data | Fixed. No link is followed on an attached disk at all |
| Comparing two files followed links as well | Fixed |
| `.keptbox`, KeptBox's own folder on a disk, could be made by anyone | Fixed. The name is refused |
| Unpacking and compressing on a disk looked at the wrong disk | Fixed |
| The trash of a disk that became read-only cannot be emptied | Accepted. It waits until the disk can be written again |
| No limit to the number of unfinished uploads | Accepted. They hold their room, and go after their time |

## WebDAV and previews

| Finding | What was done |
|---|---|
| A program that sets a property on a file (`PROPPATCH`) emptied the file | Fixed |
| A move that only changes capital letters, or goes onto itself, could remove the file | Fixed, found while fixing the one above |
| Files with KeptBox's own names for temporary files somewhere in theirs were left out without a word | Fixed. Only the whole name counts |
| The browser could keep an old version of a file | Fixed |
| The list of what is in an archive, and a large picture with transparency, could take too much memory | Fixed |
| A film of which no picture can be made was tried anew for everyone who asked | Fixed. Once in six hours |

## The vault

| Finding | What was done |
|---|---|
| When a phone backs up into the locked vault, the web app deleted an earlier file of the same name for good, so a stolen phone could destroy backups | Fixed. It goes to the trash, as in the Android app |
| An older header of the vault was not noticed when the server gave it a higher number | Fixed. A device remembers the headers it saw, not only their number |
| A fingerprint could open a new, empty vault with the old key, and what was added then was lost | Fixed |
| "Share" in the Android app left an open copy outside what the lock removes | Fixed |
| A file kept offline kept its open copy after it was moved into the vault | Fixed |
| With a change of account in the same tab, a file on its way out of the vault landed with the next person | Fixed |
| An interrupted upload was trusted when its checks were missing | Fixed |
| The keyboard could learn what is searched for in the vault, and its names | Fixed |

## Updates, backups and the server's own service

| Finding | What was done |
|---|---|
| After "Update now" the server could not start itself again | Not so. A test now replaces the program while it runs and sees the new one start |
| `kept move` took a folder with a certain name in it for its own unfinished copy, and emptied it | Fixed |
| A backup place in the wrong hands could ask for gigabytes of memory when it is opened | Fixed. Only KeptBox's own cost is paid |
| Names in a forged backup were used before they were checked | Fixed |
| Anyone with an account could start hundreds of programs by asking for the room at a backup place | Fixed. Asked once for all |

## The web app

| Finding | What was done |
|---|---|
| The lists of folders that Photos leaves out stayed in the tab for the next person, whose changes were made from them | Fixed |
| Passwords that are not the account's, the vault's among them, were offered to the browser to keep | Fixed |
| An archive that holds one name twice could not be shown | Fixed |

For this part the new browser tests were not run against the old code.

## The Android app

| Finding | What was done |
|---|---|
| After a tap on "At home" the app no longer asked the home address to prove that it is the server | Fixed. The tap ends when the app was away for a minute, and an address that is the only one is proved too (ADR 0026) |
| The lock of the app could be gone around through notifications, shortcuts, "share to KeptBox" and the transfer bar | Fixed. It covers everything the app shows |
| An unknown device at the home address could end the session and have the password typed there | Fixed |
| Signing out left lists and the log of the account on the phone | Fixed |
| The log page did not say that addresses are in it | Fixed. They are taken out |
| Notifications show names of files while the app is locked | Accepted. Android's own settings decide what a locked phone shows |

## Loss of data

| Finding | What was done |
|---|---|
| A power cut while a file was being replaced, or went to the trash, could lose it at the next scan | Fixed. What KeptBox itself had moved is looked for and put back |
| The guard against "everything is gone" did not hold when a folder was in the trash | Fixed |
| A disk with everything on it in the trash was taken to be away | Fixed |
| A backup turned on while its disk was away went to the system's disk from then on | Fixed. It is refused, with the reason |
| A clock that was wrong for a while emptied the trash and the old versions | Fixed. What goes by age waits a day, and wrong dates are put right |
| After a power cut the database may not have the last changes | Answered by the first line of this table |
| A download taken up again after the file changed could be made of two files | Fixed |

## Things done at the same time

| Finding | What was done |
|---|---|
| Unpacking an archive that lies about its sizes could pass the quota and fill the disk | Fixed |
| A folder renamed or moved during a scan could lose its files' versions and links | Fixed. What is missing is looked for again before it is forgotten |
| Copying a folder while it is moved into its own copy went on without end | Fixed. What is copied is listed first |
| A zip made on the server, and an older version brought back, did not hold all the room they need | Fixed |
| On a shared disk the room of an unfinished upload was held for the wrong person | Fixed |
| An upload under way ended well after its session had been ended | Fixed |
| A file back from the trash of a disk could land on the main disk when its folder was gone | Fixed |
| With PostgreSQL, some changes waited for each other for ever | Fixed |
| Old unfinished uploads were removed although the question whether they are in use had failed | Fixed |
| A copy broken off by the client could leave half a folder | Fixed |
| An account being deleted was still scanned | Fixed |
| Two administrators deleted at the same moment could leave none | Fixed |
| A backup with a passphrase could take 64 MB of memory per request, as often as asked | Fixed. One at a time, limited, and a passphrase has an upper length |
| The same file named a thousand times in one zip was read a thousand times | Fixed |
| Limits on tries were looked at first and counted later, so many at once passed | Fixed. They are counted first |
| Links with passwords, codes for the app, live updates and the WebDAV lock table had no upper number for an account | Fixed |
| Pictures of faces, the search for duplicates and unpacking went past the limit on work at once | Fixed |
| An upload through a link went on after the link had ended | Fixed |
| Starting two-factor twice at once could turn off the one just set up | Fixed. The test for it passes on the old code as well: the moment is too short to hit |
| In a small container the memory of the whole computer was counted | Fixed |
| The address a session is known by stays the one it signed in from | Left so. It opens the way past a limit, and must not move with whoever holds the session |

## What the first round had changed

| Finding | What was done |
|---|---|
| A file put aside while it was replaced, and left there by a power cut, could later bring old content back | Fixed |
| Putting back such a file could take the content of another file's version | Fixed. It is copied when a version needs it too |
| A clock going back, or a computer asleep for a day, changed dates that were right | Fixed. Dates are moved only when the clock jumped forward, and time asleep is counted |
| The app's lock could stay closed, with a question that Android never showed | Fixed. It is asked again when the app is back |
| The app's lock opened when the phone could not ask, and a song of a shortcut played behind it | Fixed. It opens only on a phone that has no lock at all, and what others send waits for it |
| What was open could be seen in the list of recent apps while the app's lock is on | Fixed from Android 13 on. Before it that would take every screenshot away as well, so it is not done |
| "Sign out" on the page that says the server is away left the account's files on the phone | Fixed |
| `kept move` took a folder for its own unfinished copy by a mark that anyone could make | Fixed. The mark holds a random word that both sides must know |

## The Android app, the rest

| Finding | What was done |
|---|---|
| The page "Free up space" showed the next person what it had found for the one before | Fixed |
| "From KeptBox and this phone" deleted the phone's file by its name and size | Fixed. The phone's file is read and KeptBox asked whether it holds the same bytes. What cannot be checked stays, and that is said before anything goes |
| The same question came in folders shared by others | Fixed. It is about one's own files only |
| Another app could hand over KeptBox's own files with a user's number in the address | Fixed |
| The folders that Photos leaves out, the disks, the hearts and the music stayed in memory for the next person | Fixed |
| Any app could wake the backup with an old broadcast | Fixed |
| Signing out kept the folders that Android had opened to the app | Fixed |
| A shortcut made by another app could lead a request to another address of the server | Fixed |

Tried on an emulator with Android 13 as well: the lock and leaving while it asks, a song's shortcut behind it, the
list of recent apps, deleting a photo that is the same and one that differs, and that Android takes the folders back
after signing out. The broadcast and the addresses of other apps have unit tests or none, and were not tried there.

## Files and servers of strangers

| Finding | What was done |
|---|---|
| Faces found by two different models could be put together, and the server then stopped again and again | Fixed. It is refused, and work in the background can no longer stop the server |
| An import from a hostile server could take all memory | Fixed. Every answer has an upper size |
| The styles in a Word file applied to the whole page, and could cover the buttons or the sign-in | Fixed. It is drawn in a tree of its own, inside a frame it cannot leave |
| An import followed a server from HTTPS to plain HTTP, with the password | Fixed. It is refused |
| The programs that make previews got a path that could change meanwhile | Fixed. They get the open file |

## Albums, faces, trash and lists

| Finding | What was done |
|---|---|
| Sharing a folder also showed what had been deleted from it before, and it could be brought back by members | Fixed. Members see what was deleted since it is shared |
| Members who may not delete saw the folder's trash, with pictures | Fixed. It needs the right to delete |
| "Shared with me" went on naming a file whose link had run out, or has a password | Fixed. A link for one person has no password any more; they sign in |
| A photo added to an album at the moment someone left it stayed there | Fixed |
| "Show in My files" on a shared folder told whether it is in the trash | Fixed |
| Adding people to albums and links told whether a name exists, without limit | Fixed |

## The desktop client

It is not released yet; these were fixed all the same. All nine new tests fail on the earlier code.

| Finding | What was done |
|---|---|
| Names from the server were not checked and could lead out of the folder | Fixed |
| A server restored from a backup made the client overwrite newer files with older ones | Fixed. Both are kept |
| A folder on a disk that is not mounted was taken as "everything deleted" | Fixed. It stops and says so |
| A folder that cannot be read was taken as deleted | Fixed |
| A link in the place of a folder was followed | Fixed |
| A save that keeps size and time was never sent | Fixed |
| Interrupted downloads stayed for good | Fixed |
| A change of capital letters in a name fetched the whole folder again | Fixed |
| One request without an answer stopped everything | Fixed |
