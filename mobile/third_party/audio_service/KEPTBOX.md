# audio_service 0.18.19, with one change

A copy of [audio_service](https://github.com/ryanheise/audio_service/tree/minor/audio_service) 0.18.19 (MIT licence,
`LICENSE`), used through `dependency_overrides` in `mobile/pubspec.yaml`. Its example, tests, read-me and Gradle wrapper are
left out.

**The change** (2026-12-27, ADR 0031): only the app's own engine has to do with the music. The plugin attaches itself to each
Flutter engine of the process, and at the first one it binds to its service, which starts the app's own engine if there is none.
A backup in the background has an engine too. So each one that began with the app closed started the whole app beside it, with no
window, and that stayed for as long as the process lived: about 32 MB, and a quarter of the processor time a photo costs. The author
left a note at that place, that a flag may be needed there; this is the flag. One file changed, `AudioServicePlugin.java`: the
lines marked "KeptBox", and `if (others) return;` where the plugin comes to an engine and leaves it.

What is left: Android itself starts the app for others who bind to that service, such as the phone's Bluetooth.
`lib/window_opens.dart` has it wait for a window then.

**Updating**: copy the new version's `lib`, `android` (without `gradle`), `darwin`, `pubspec.yaml`, `analysis_options.yaml`,
`CHANGELOG.md` and `LICENSE` over this one, then make the same change. `test/window_opens_test.dart` fails without it. Drop the
copy if the plugin ever leaves other engines alone.
