# ADR 0020: Two-factor sign-in

Status: accepted · 2026-11-06

## Context

A stolen or reused password was enough to get in; Dropbox's 2012 breach began that way
(docs/security-lessons.md). So there is a second factor, optional, for those who want it.

## Decision

- **Time-based codes (RFC 6238, SHA-1, 6 digits, 30 seconds),** which every authenticator app
  reads. Turned on per account under Account → Two-factor sign-in, with the password, and only
  after a first code proved the secret reached the app.
- **It guards the password.** A password sign-in asks for a code. Passkeys do not: they are two
  factors in themselves. App passwords do not: they are random secrets for one device, can be
  turned off one by one, and file managers cannot type codes.
- **Each code works once,** and one step either side of the clock is accepted.
- **Guessing:** five codes a minute per account, from any address, on top of the limits on
  passwords. A wrong code is logged.
- **10 recovery codes,** shown once, of 50 random bits, stored hashed, each usable once.
- **Lost both:** `kept reset-2fa <username>` on the server. There is no way through the web
  app, or the second factor would mean little.
- The secret is stored readable: the server needs it to check codes. A leaked database gives
  it away, but the password hash must still be broken.

## Tested

RFC 6238's test vectors; the clock window; replay; recovery codes; guessing from one address;
wrong password with a right code; turning off without the password; app passwords. Each guard
broken once. e2e from turning it on with a real code to signing in with a recovery code. Not tried
with a real phone app; the codes follow the RFC, and the QR code holds a standard `otpauth` address.

*Turning it off, a passkey and an app password ask for a code, and 30 wrong codes a day are the most, since 2026-12-13: [ADR 0062](0062-what-the-review-before-the-release-changed.md).*
