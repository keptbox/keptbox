# ADR 0123: A kept folder in another on the server

- Status: accepted
- Date: 2026-12-29

## Context

The desktop program refused two kept folders when one was in the other, on the computer and on the server alike. On the computer that is right: two folders would write
the same files. On the server it was too strict. **Back up this computer** puts its folders into one named after the computer, in *My files*. Whoever keeps all of
*My files* on the computer could therefore not use it, and was told that the folder is already part of another.

## Decision

- On the server a kept folder may be in another. The outer one leaves the inner out, with the list that already exists for folders a person leaves out (ADR 0073), so that
  nothing is on the computer twice. Earlier versions of the program honour that list too.
- With files on demand the outer folder shows the inner one and downloads nothing of it. An outer folder that is only backed up receives nothing anyway. Neither
  needs to leave anything out until it is changed to another way, and then it does.
- Leaving a folder out takes its files from the computer. That must not happen as a side effect. When the outer folder has files of the inner one here already, adding is
  refused, and the message names the folder to leave out first.
- An inner folder cannot be taken into the outer one again while it is kept by itself.
- The same folder of the server twice is refused as before, and so are two folders of which one is in the other on the computer.
- All of this is checked before anything is made on the server.

## Consequences

- The window says when a folder was left out for this reason, and of which.
- When the inner folder is no longer kept by itself, it stays left out of the outer one. The person takes it in again under **Choose folders…**. The program does not download
  it unasked.
- To find out what is in what, the program asks the server for the folders above each kept one, when a folder is added or changed, not in each pass.
