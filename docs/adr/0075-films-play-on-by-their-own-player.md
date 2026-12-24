# ADR 0075: Films play on by their own player, search in Photos, and pages that say they are on their way

Status: accepted · 2026-12-23. Adds to ADR 0052, ADR 0064 and ADR 0074.

## Context

With "keep playing with the screen off", leaving a film handed its sound to the music player and took it back on return. Both were
heard as a stumble, and afterwards the button in the middle said the opposite of what the film did. A film of the locked folder was black
in the small window. The text in photos could be searched only from My files. Every opening of the app said in words that the backup was
looking through folders. In the browser a page stayed empty for as long as the server took.

## Decision

- **A film that goes on while the app is away is the same player, untouched.** The notification shows it and has its controls
  (`Music.follow`). Only at its end, when the next of the list is to follow, does the music player take over: nothing is drawn then, so the
  page cannot open the next film. The player keeps the phone and its Wi-Fi awake while it plays and pauses when headphones are pulled out.
- **The middle button shows what the film does**, whoever had it do so: the notification, a call, the app coming back.
- **A locked film may be seen in the small window**, where screenshots are possible as long as that window is there; everywhere else the
  locked folder stays closed to them.
- **Search on the Photos page** gives photos: by the words in them, a date ("May 2024"), a person, an album or a name. Without a connection,
  by name and date. `GET /search` takes a `limit` for it.
- **Deleting may be from the phone alone.** Offered first, where KeptBox holds the same file, which is compared before anything goes. Clean up
  has a list of the largest on the phone, with those that are nowhere else marked.
- **Home says nothing while the backup only looks.** Its icon is a small lens then, and a tap leads to the page that says what it does. The look
  itself stays: Android runs the check in the background when it sees fit, on some phones hours later, so a photo just taken would wait.
- **A page in the browser says that it is on its way**: a line at the top, from one place for all of them (`opening.svelte.ts`), and grey
  shapes where the content will be. What a page asks again later shows nothing.
- **The sums of the storage page are kept until the person's files change**, as Home's already were.

## Consequences

- The next film heard with the screen off begins with the short pause of a new player.
- A film's older versions have pictures only for kinds the server can draw.

## Not tested

Only a real phone shows how the small window and the sound behave as the screen goes off. The tests hold that the player is given no order.
