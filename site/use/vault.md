# The vault

The vault is for the few files nobody else should read, not even whoever runs the server. They are encrypted in your
browser, on your phone or on your computer before they are sent. The server sees neither their names nor what is in them.

<Shot name="vault" alt="The vault, opened" />

## Make one

1. Open **Vault**. In a browser this needs your server's `https://` address.
2. Choose a password of at least 10 characters. Use another one than for your account.
3. **Save the recovery key.** It is shown once, and it is the only way in if you forget the password. Keep it somewhere
   other than on this server.

If you lose both the password and the recovery key, the files are gone for good. Nobody can open them for you.

## Use it

- The vault opens with its password, or with a passkey or your fingerprint once you have turned that on.
- Photos and films open in the same viewer as everywhere else. In the app a film also plays in a small window or in the
  background, and the phone then says only that something from the vault is playing, not what.
- **What you delete there is gone.** It does not go to the trash, where nobody could open it.
- Moving a file in encrypts it and then deletes the original and its versions. Copies from before, such as in a backup, stay as they
  were: it is safe from now on, not before.
- In a browser you can drop a whole folder on the open vault, or choose one with **Upload folder**. Did it stop in the middle? Add the same folder
  again: what is there already does not go twice.
- A phone can [back up folders](/use/phone-backup) into the vault while it is locked. It can add files that way, but not
  read them. A computer can do the same with [the desktop program](/use/computer#into-the-vault). If the phone or the computer is lost, take it off the
  list under **Devices**. One that is not on the list, or that knows another vault than the one on your server, sends nothing until you type the vault's
  password on it.
- In the app you can choose that the vault opens **only in the app**. A server that was taken over could change the web
  page that asks for your password; the app does not come from the server.

## What the server still sees

How many files there are, how large they are, and when they changed.

## How it is protected

Every file has its own key and is encrypted with AES-256-GCM. The key to all of them opens only with your vault password (Argon2id) or your recovery key, and
both stay with you. [The whole design](https://github.com/keptbox/keptbox/blob/main/docs/adr/0017-vault.md) and
[our own review of it](https://github.com/keptbox/keptbox/blob/main/docs/reviews/2026-11-vault-review.md) are public, so anyone can check them.

As with everything you could not replace, keep a second copy of what is in the vault.
