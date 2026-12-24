# ADR 0068: Photos to clean up

Status: accepted · 2026-12-22. Adds to ADR 0004 (never lose data) and to the page of duplicates.

## Context

Phones take several photos of one moment, blurred ones and screenshots nobody needs later. The page of duplicates finds only files that are the same
to the byte. Going through thousands of photos by hand is what people do not do.

## Decision

**The server looks at each prepared preview once** (`preview/look.go`) and writes down two numbers beside the photo's other facts: a 64-bit hash of its rough
light and dark, close for photos that look alike, and how sharp it is. Both are plain arithmetic: no model is downloaded and nothing leaves the server. It
looks at one photo at a time and rests twice as long as it works. A photo is looked at again only when it changes.

**Three lists, and a photo is in one of them only:**

- *Similar*: alike and taken within two minutes of each other; within two seconds they may differ more, for something in a burst moves. Alike but taken on
  another day is no series. Each group says which one is best to keep: a favorite, else the sharpest, else the biggest.
- *Blurred*: below a sharpness found by trying it on real photos, on the careful side. A photo with nothing in it that has an edge (a night sky) says nothing and is not listed.
- *Screenshots*: told by the names phones and computers give them, and by their folder.

**Nothing is ever deleted by itself.** The lists only show. The person chooses, and what is chosen goes to the trash like anything else, from where it comes back.
"Keep" is remembered for that revision of the photo, so nobody is asked twice about the same one.
A photo like them that comes later brings the group back, with those kept told apart: one of them is the best, and "All but the best" never takes them.

A long list is read in parts. The first part goes through all photos; the next ones, for two minutes, are of what was found then.

Only the person's own photos are gone through, those Photos shows; never the vault, the locked folder, or what others shared.

## Not done

- A photo blurred on purpose, with only a small part sharp, may be listed. That is why each is shown and none is chosen beforehand among the blurred.
- Videos are not compared.
- Files that are the same to the byte stay on the page of duplicates.
