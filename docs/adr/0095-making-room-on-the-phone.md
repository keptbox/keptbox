# ADR 0095: Making room on the phone

Status: accepted · 2026-12-24. Takes the place of the look through the phone that *Free up space* began with (K903). The rule of ADR 0085 stays: nothing
leaves the phone unless both sides have just read it.

## Context

*Free up space* read every file of the phone and asked the server about each before it offered anything. On the owner's phone that took two minutes, the
page stood still while it was scrolled, and everything was looked through again after each delete. The second look skipped what the first had seen, so the page
ended with "Nothing to free" after four files of hundreds were deleted: it looked as if all had gone. What was not chosen was darkened, and could not be made
out. The largest files of the phone were on another page, with other rules.

## Decision

**Shown by what is written down, deleted by what is read.** The backup notes which file of the server each photo is. That is enough to show a list, at once.
Only what is chosen is read, on the phone and again on the server's disk, and that begins when it is chosen, not when the bin is pressed.

**One list, kept.** `PhoneSpace` holds what is on the phone while the app runs. A page has it when it opens; what was deleted is taken out of it, and nothing
is looked through again. *Free up space*, *Largest on this phone* and *Oldest on this phone* are the same page with another order.

**For good, where the server surely has it.** The phone's trash would keep the room for 30 days, and room is what is wanted. What the server has no copy of
goes to the phone's trash, after that is said. What it does not surely hold is not deleted here at all.

**From where is always said.** Every notice of a delete names the server, this phone, or both.

**Whether a photo is on this phone too is found out before it is asked.** Choosing photos looks for that, so that the question is there at once.

## Consequences

- A photo that reached the server another way is not in the list until it is looked for: a button under the list does that.
- What was compared while choosing counts for 30 minutes, and only while the phone says the file is as long as it was and nothing was written to it; the phone
  is asked once more right before the delete. A photo that was turned, or whose place was taken out, can be just as long as before: one the phone says was
  written to is read again, and goes only if the same is in it. The server is asked once more too, by what it wrote down: if it does not answer, or the file has gone from there, nothing goes here.
- The files of a folder, and those in Downloads, have no length Android could say without opening them. Each is read a second time right before it goes, and
  goes before the next is read: one that was edited meanwhile stays.
- The same picture twice on the phone is one file on the server. Both are listed, both are compared, and both go.
- What was compared for one page or one account counts for no other, also when the answer comes later.
- Ten gigabytes of films still have to be read once on both sides. A bar shows how far that is, and the page can be used meanwhile.
