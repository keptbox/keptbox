# KeptBox for Android

Flutter app. See docs/adr/0023-mobile-app.md for what it does and does not do yet.

Translations: `assets/i18n` is a copy of the web app's, `i18n/` has the texts only this app has. After a text or a translation changes, run
`python3 tools/i18n/texts.py` in the repository.

## Release build

```sh
flutter build apk --release --split-per-abi   # one smaller APK per processor type
```

Without a signing key this is signed with the debug key: fine on your own phone, not for handing
out. To sign with your own, make a key once and keep it safe, because an update must be signed
with the same key as the install, and a lost key means people have to reinstall:

```sh
tools/app-key.sh
```

It makes `~/keptbox-app.jks` and `mobile/android/key.properties` (where the key is and its password; git ignores
it), and builds use them from then on. Copy both somewhere safe, twice. The certificate says only "KeptBox":
`keytool` by hand asks for your name and town, which anyone could then read in the APK.

Going from the debug key to your own key means removing the app once, and signing in again.
The version comes from `version:` in `pubspec.yaml`; raise the number after `+` for each release.

## Checking the vault against the web app

`tool/vault_web.mjs` runs the web app's own `crypto.ts` in Node. `vectors` remakes
`test/fixtures/vault`, `check` opens what `flutter test` left with `KEPT_VAULT_OUT` set, and
`live-create` and `live-check` go around `test/live_test.dart` on a real server.
