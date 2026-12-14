# Signing in safely

All of this is under *Settings → Account*.

- **Passkeys**: sign in with your fingerprint, face or phone in place of a password. They cannot be guessed, or
  typed into a fake page. This needs an `https://` address with a [domain name](/start/outside).
- **Two-factor sign-in**: after your password, KeptBox asks for a code from an app such as Aegis. Save the recovery codes
  it shows, for the day the phone is gone. Whoever runs the server should turn this on.
- **Devices**: where you are signed in. Sign out a device you no longer have, or everywhere else at once.

Network drives do not use your account password. Each device has an [app password](/use/webdav) of its own, which you can take back.

## Lost your phone and your recovery codes?

Whoever runs the server can turn two-factor sign-in off for you:

<!--@include: ../../docs/install.md#lost-2fa-->
