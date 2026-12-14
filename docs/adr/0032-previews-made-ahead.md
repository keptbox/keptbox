# 32. Previews made ahead

Status: accepted, 2026-11-09

## Context

Previews were made the first time someone asked for one, decoding the whole original each time, one size at a time (587 ms for
a 256 px one of 12 MP on the development laptop). The app asked for a different size per grid, so changing columns fetched and made
everything again, and tiles were empty until the picture came. One was always waiting for previews to be made.

Another photo app's defaults, from its release notes: the server derives one small thumbnail, one large preview and a thumbhash per photo, as queued jobs,
and the grid uses that one thumbnail whatever its size.

## Decision

- A background job (`prepareLoop`) makes a grid size (768) and a viewer size (2048) from one decode, right after an upload and, newest first, for
  what was there. One at a time, resting as long as it worked, so a small machine stays usable. Looking at something it has not reached makes it on the spot, as before.
- Any other size comes from a larger one already made, without the original (218 ms for 512 from 2048).
- A ThumbHash (about 20 bytes, no alpha) is kept per photo in `photo_facts` and comes with lists, so a tile has the picture's colours at once.
- One grid size for 2, 3 and 4 columns. 768 is larger than another photo app's 250 because 2 columns must stay sharp on a phone: the owner noticed another photo app's softness there.
- Videos and PDFs: the server still cannot read them. A picture from a client goes through the same job.

## Consequences

Disk: every photo gets both sizes whether or not anyone looks at it. To be measured on real photos; estimated at about 1 MB a photo. `Cleanup` removes those of what is gone.

CPU: 1.45 s per 12 MP photo on the development laptop, so about 1.5 hours for 2,000 with the resting, once.
