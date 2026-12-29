# ADR 0119: A recovery key nobody saw is made anew

- Status: accepted
- Date: 2026-12-29
- Builds on: [ADR 0118](0118-a-page-without-an-answer-says-so.md)

## Context

The recovery key of the vault is made on the device and shown once. The server gets the vault's header with a seal that only this key
opens. From the moment the server has that header the key is in force and the one before is not, whether or not the answer reaches the
device. When no answer comes, the device asks the server what it has. That covers a line that is back within a few
seconds. It did not cover a line that stays away for longer, a tab that is closed or an app that is ended in between: then a key is in
force that nobody was ever shown, and the one the person wrote down opens nothing. Nobody notices until the password is forgotten too.

## Decision

- Before a header with a new recovery key is sent, its seal (`by_recovery`) is remembered on the device: `kb-vault-unshown-…` in the
  browser, `vault-unshown-…` in the app. The seal is what the server gets too; it says nothing about the key.
- When a recovery key is on the screen, what was remembered is forgotten.
- Whenever the open vault reads its list and the header in force carries a remembered seal, another recovery key is made in its place
  and shown, as when the person asks for one. The key itself is never kept anywhere.
- A header that is older than one seen before (review F10) is not touched by this.

## Consequences

- It works on the device where the key was made. On another one nothing is known of it; **New recovery key** is there for that.
- A person whose first try failed for want of a line may be shown a key when they open the vault the next time, without having asked
  again. The page is the one they know, and it is right that they save it: the old one stopped working.
