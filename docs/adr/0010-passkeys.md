# ADR 0010: Passkeys

Status: accepted · 2026-11-05

## Decision

- **Sign in with passkeys (WebAuthn)** next to passwords, using `go-webauthn/webauthn`.
  Credentials are *discoverable*: people press "Sign in with a passkey" without typing a
  username. User verification (fingerprint, face, PIN) is required.
- **User handle:** a random 32-byte ID per account, never the account ID or name.
- **Relying party:** derived from the address the browser uses. WebAuthn binds passkeys to
  a domain and browsers refuse IP addresses, so passkeys need the server opened by its
  domain name over HTTPS, or as `localhost`. Otherwise the server says so plainly
  (`passkey_host`).
- **Ceremonies:** each challenge lives five minutes in memory, tied to an HttpOnly,
  SameSite=Strict cookie of the browser that started it, and can be answered once. A
  registration can only be finished by the account that began it.
- **Cloned keys:** if a passkey's signature counter goes backwards, the sign-in is refused
  and logged.
- Disabled accounts cannot sign in with a passkey. Sign-in attempts share the per-IP limit
  with password sign-ins and are same-origin only.
- People manage their passkeys in the account menu (add, see last use, remove).

## Tested

A software authenticator written from the spec (P-256, attestation "none") registers and
signs in through the API. It also checks that a forged origin, a replayed answer, an
answer used in another browser's ceremony, an unknown key claiming someone's handle, a
counter going backwards, a disabled account, a removed passkey, an IP address, a plain-HTTP
domain and a cross-site request are each refused. Removing the clone check or the
single-use rule makes a test fail. The browser e2e test uses Chromium's virtual
authenticator: add a passkey in the UI, sign out, sign in without a password.

## Not yet

Passkey autofill in the username field (conditional mediation). Signing in with a passkey
only, with no password at all on the account.
