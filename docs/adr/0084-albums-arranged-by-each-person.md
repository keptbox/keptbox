# ADR 0084: Albums, arranged by each person

Status: accepted · 2026-12-23. Changes how the Albums page of the app is arranged (its three parts stay), and takes Home's way of being arranged
(K1744) to it.

## Context

Albums had a title, the tabs of Photos and a row of three parts above the list. That was a lot before the first picture, and on the way down the title left
first while the rest stayed a moment longer. People always stood first, wanted or not. Of four drawings the owner liked two.

## Decision

**Two looks, chosen by the person.** *A bar at the bottom*, in the middle with the plus beside it, as day, month and year stand in an album; this is how
it starts. It goes on the way down and is back only on the way up. Or *a menu in the title*: the page's name says which part one is in and opens the others,
and the plus stands beside it. The tabs of Photos stay in both.

**A swipe does not go between the parts.** It did at first, on the way to the tabs around, and the owner found it confusing: one page in Photos had two
kinds of neighbours. It goes to the tabs around, from any part. A part chosen is there at once, without sliding.

**What is above the list is one thing.** It moves with the list, and comes back whole at the first bit of going up. Let go half way near the top of the
list, it stays where the list has it. No line is left hanging.

**Boxes before one's albums**, each switched on or off and dragged into order: People (on, as before), shared albums, this phone's albums, favorites, the map,
the locked folder. A box opens a page of its own, as People does, and Back leads to where one was. The page to arrange them is made of the parts Home's has, and opens from the end of Albums and from Style: one page with two ways to it,
not the same choice in two places. It is kept on the phone, as Home's is.

**While albums are chosen**, how many and what is done with them stand in the place of the bar, in both looks. The boxes stay where they are, paler: the albums
do not move under the finger.

**Photos of the phone go straight into an album**, from its plus. What the server has already goes in at once. The rest is backed up first and goes in as it
arrives; which photo waits for which album is written down, so an app that was closed in the middle still does it (ADR 0067). Cancelled, or with the
album gone, nothing of it comes back later.

## Checked

The looks, the boxes, their order after a restart, the top of the page on a slow and a quick way down; both looks in all ten languages on a screen 320 wide
with large letters. The bar is made smaller where its words do not fit. Waiting for an album: the app closed in the middle, the server's answer lost, the
album deleted meanwhile, cancelled.

Not there: the web keeps its own way of showing albums; the arrangement does not follow the account to another phone.
