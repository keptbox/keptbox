# The app on iOS, on the Mac

How the iOS app is built and tried. The Mac's tools and the commands for every day are in CLAUDE.md,
"On the Mac". This page is for what takes more than one command.

## A demo server

`tools/emu/demo-server.sh` makes a fresh one on port 18080 (user robin, password "correct horse
battery"). The simulator reaches the Mac itself, so its address there is `http://127.0.0.1:18080`.
It needs `bin/kept` (`make build`).

## Tests that run on the simulator

```sh
cd mobile
flutter test integration_test/sign_in_test.dart -d <simulator id>    # starts, signs in, shows home
flutter test integration_test/folders_ios_test.dart -d <simulator id> # keptbox_folders through its channel
(cd packages/keptbox_folders/ios/core_tests && swift test)           # the Swift core, on the Mac itself
```

`flutter test` removes the app from the simulator at the end, and with it what was allowed to it.

The app's own tests (`flutter test`) run on Linux in the gate. On a Mac three of them fail (`backup_page_test`, `data_limit_test`): the background plugin for
Apple's systems is loaded there, and has nothing to talk to in a test.

## Its native tests, and the share menu (ADR 0092)

`cd mobile/ios && xcodebuild test -workspace Runner.xcworkspace -scheme Runner -destination id=<simulator id> -only-testing:RunnerTests`, after one
`flutter build ios --simulator --debug`. The share menu is tried by hand: Photos or Files, share, KeptBox. The part in the menu is `ios/Share`.

## The photo library

`xcrun simctl privacy <id> grant photos app.keptbox.keptbox` writes the permission into the simulator's
privacy database, but PhotoKit still answers "not asked" (iOS 26.3 and 18.1, 2026-11-30). Finding a real
photo is tried on an iPhone where access was given by hand: `folders_ios_test.dart` with
`--dart-define=KEPT_PHOTO=<name>|<size>`.

Access can also be given by hand in the simulator (2026-12-23): turn the photo backup on in the app and answer iOS's question. It stays as long as the app is only
installed over (`simctl install`), not removed. `xcrun simctl addmedia booted <files>` puts photos in; a HEIC or JPG and a MOV of the same name, both with
the same content identifier inside, become a Live Photo.

## The backup in the background (ADR 0088)

iOS runs one processing task, `app.keptbox.keptbox.backup`, when it decides. The simulator has no
BGTaskScheduler: it refuses every request (BGTaskSchedulerErrorDomain error 1). What can be tried there is
everything after iOS's decision, the same Dart in a background engine of its own:

```sh
cd mobile
flutter build ios --simulator --debug -t integration_test/background_ios_test.dart --dart-define=KEPT_RUN_NOW=true
xcrun simctl install booted build/ios/iphonesimulator/Runner.app
xcrun simctl launch booted app.keptbox.keptbox
ls ~/.cache/keptbox/demo-data/files/robin/KBBackground/   # the kb-bg-….txt it made is there within seconds
```

It signs in, keeps one folder of its own with a new file in it, and runs the task at once through
workmanager's one-off task (a background engine, under iOS's task name). Run it as an app as above, not
with `flutter test`.

On an iPhone, without KEPT_RUN_NOW, iOS's own delivery can be forced from the debugger once the app has
asked for the task: pause the app in Xcode and run

```
e -l objc -- (void)[[BGTaskScheduler sharedScheduler] _simulateLaunchForTaskWithIdentifier:@"app.keptbox.keptbox.backup"]
```

then continue it.
