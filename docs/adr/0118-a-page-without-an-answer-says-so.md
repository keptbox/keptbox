# ADR 0118: A page without an answer says so

- Status: accepted
- Date: 2026-12-29
- Builds on: [ADR 0099](0099-the-phones-part-needs-no-server.md)

## Context

With the server away, or with something else answering in its place, pages behaved in three ways. Some loaded for ever. Some said that there was nothing: no
favorites, an empty trash, no vault yet, with a button to make one. Some showed a message for a few seconds and then an empty page. A person who reads that their
trash is empty, or that they have no vault, believes it, and may act on it.

Switches had the same fault the other way round: they showed what was wished, not what the server had kept.

## Decision

- A list that was not read is not an empty list. A page has three states: on its way, read (and maybe empty), and not read, with the reason.
- Not read: the page says why in the place of the list, with a button to try again. It asks again by itself when the line or the server is back. In the app that is
  `notLoaded` and the mixin `ThereAgain`, in the web app `Unloaded.svelte`.
- What is shown stays: when a later look fails, the list from before is kept.
- In the app, that the server is away stands on Home and nowhere else (2026-12-24). Other pages say only what they lack.
- An answer counts as the server's only if it is one: a web page in the place of data, or a body cut in the middle, is a server that was not reached.
- Only the server's own word that something is gone (403 or 404 with a code of KeptBox) counts as gone. A page is left, or a file kept offline dropped, on that
  alone.
- An answer that comes late, for a page left behind or a search typed over, changes nothing.
- A switch goes back when the server could not keep it (`tick.ts`). A form that writes a whole list cannot be used before that list was read.

## Consequences

- `e2e/without-server.spec.ts` goes through every page with a list, with the server away, with a proxy in its place and with an answer cut in the middle; `away_test.dart`
  does so in the app. A new page with a list belongs in both.
- A page asks again every ten seconds while it is seen and has nothing to show. That is one small request.
