# ADR 0117: One question to the phone at a time, and none that is lost

- Status: accepted
- Date: 2026-12-29
- Builds on: [ADR 0017](0017-vault.md), [ADR 0099](0099-the-phones-part-needs-no-server.md)

## Context

The vault's fingerprint, the lock on the whole app and the locked folder all ask through Android's `BiometricPrompt` (`androidx.biometric` 1.1.0). A person
reported that the question sometimes vanished without a word, and that the button then did nothing until the app was closed and opened again.

- The library notes that a question is on the screen and takes the note back when the question is answered. While the note stands, it drops every further question
  without calling anybody. The note lives as long as the activity. A question that goes away without an answer leaves the button dead.
- The lock on the app and the locked folder switch their button off while they wait for the answer. Without one it stayed off.
- Why the finger was not read (too many tries, for one) was thrown away, so the question vanished and nothing said what to do.

## Decision

- `VaultLock.kt` asks one question at a time, and each is answered once. A new question ends the one before, which is told that it was overtaken, and clears what
  the library still remembers (`QuestionReset`).
- `QuestionReset` is in the package `androidx.biometric`, as the library offers no public way to do this. It uses methods of the library that are not public: an
  update of the library may break the build there, and must be tried on a phone.
- The app notices a question that went away: the app is in front again, and two seconds later there is no answer. Then it says so and the button works. An answer
  that comes later still counts, unless another question was asked meanwhile.
- The reason comes along as a word (`wait`, `locked out`, `unread`), and the app says it in its own language. A person who closed the question themselves is told
  nothing.

## Consequences

- Nothing opens more easily than before: the key still comes only out of the phone's keystore, after its own check.
- Where a phone shows its question without taking the app out of focus, the app may say after two seconds that the finger was not read while the question still
  stands. The answer counts all the same.
