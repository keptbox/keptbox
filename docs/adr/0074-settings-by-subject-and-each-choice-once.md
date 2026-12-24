# ADR 0074: Settings by subject, each choice in one place, and lists that hold still

Status: accepted · 2026-12-23. Adds to ADR 0061 and ADR 0071.

## Context

The owner looked for the settings of the text in photos and did not find them, did not know whether the server was looking for faces, and
called the settings a jumble. The administration was one long page in the browser; the phone only led to it. The same choices
stood in a viewer's top menu and in the sheet of its bar. And at every visit My files asked for the folders' sizes again and, sorted by
size, put itself in order again before the eyes.

## Decision

- **Administration has a tab for each subject** on the web: Overview, People, Storage and backup, Photos and search, Server. The tab is in
  the address (`/admin#photos`); `#updates` still leads to that card. **What the server is doing** is on the first: the faces and the text
  in photos, each off, getting ready, working (how many of how many) or done, and a tap leads to where it is turned on and off.
- **The phone has the same for whoever runs the server**: Administration opens a page in the app with the two and how far they are, the
  choice of the face model and the switch for text, what each takes said before it starts. People, disks, updates and the database stay in the
  browser, each opened at its tab. A server too old for one of them says so there instead of leaving it out.
- **The phone's own settings are in named groups**: Settings, Your files, Help.
- **Each choice is in one place.** At the top of a viewer is what is done with the picture on the screen (slideshow, crop, print, how a film goes
  on); on the bar below and in its sheet what is done with the file. A sheet opened from a bar leaves out what is on that bar (`onBar`), and the
  next most used move up. The same for a selection in My files and in Photos.
- **A folder's size holds still.** The server says the size a folder had before the last change, marked `size_old`, while it works out
  the new one; the phone keeps the last list with its sizes. A new size is written in its row, but no row changes its place until the
  list is opened again, pulled down, or sorted otherwise. While a big folder comes in parts, the rows of last time stay.

## Consequences

- An app from before does not know `size_old`: it may show a folder's size of before the last change until its next visit.
- Sorted by size, a list may be a little out of order until it is opened again. That is the point.
- `/admin` alone opens the overview; whoever kept a link to one of its cards comes to the overview.

## Also mended here

- An edit of a photo takes away the notice of the edit before: its Undo would have taken back both.
- A request cut off just as the server commits no longer parts the disk from the database: the commit is not bound to the request.
- A computer's new file whose name was taken on the server meanwhile takes the name the server gave it, here too; it was sent again and again as "(2)", "(3)".
