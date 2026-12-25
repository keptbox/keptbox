# ADR 0103: Statements are kept ready, and deleting hurries while nobody asks

Status: accepted · 2026-12-25. Changes the pace in ADR 0053.

## Context

Deleting for good was answered at once (ADR 0053), but the files and the room on the disk went slowly: 10,000 files in a folder took 9 seconds. The owner compared
it with Shift+Delete on Windows. Two things took the time: SQLite read every statement anew, each time it was used, and the worker rested as long as it worked, even with
nobody there to make room for.

## Decision

**Each connection keeps its last 64 statements ready** (`db/ready.go`), as PostgreSQL's driver does by itself. The one used longest ago goes first. Only reading and changing
rows is kept, and no text over 4,000 characters. A statement that is still being read is left alone, and a second use of it at the same time is made anew.

**Rows of the same kind go together.** The worker deletes up to 512 rows with one statement, files with files, and folders with folders of the same depth, so what is deepest still goes first. How many
depends on how long the last turn took: a turn stays at about 80 ms, as before.

**It rests for others only while there are others.** The server counts the requests being answered. While one is, or was within the last 300 ms, the worker rests for as long as it worked, as
before. Otherwise it rests 10 ms. What only waits or asks how far something is (`/events`, `/changes`, `/trash/deleting`, `/me/work`) does not count.

## Measured

On the same computer, before and after:

| | Before | After |
|---|---|---|
| A folder of 10,000 files, until all of it is gone | 9.0 s | 2.9 s |
| 3,000 single files into the trash | 4.1 s | 1.2 s |
| 3,000 single files deleted for good, until the answer | 3.3 s | 0.7 s |

## What this costs

- The statements kept take some memory with each connection.
- A request that comes while the worker hurries waits for one turn at most, as before.
