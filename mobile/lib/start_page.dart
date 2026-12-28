import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// The page the app opens with (the owner, 2026-12-27): one looks at photos first, another works in the folders. Kept on the
/// phone. What the app was opened for, a shortcut, a notification, a file sent here, comes over it all the same.
enum StartPage {
  home(0),
  files(1),
  all(2), // Photos, on this tab of it, and the next three likewise
  photos(2),
  videos(2),
  albums(2),
  music(0); // over Home, as from its tile: it has no place of its own in the bar

  const StartPage(this.tab);

  /// Its place in the bar at the bottom.
  final int tab;

  static const key = 'start-page';
}

final startPage = ValueNotifier(StartPage.home);

/// Before the first frame: the app does not open with one page and go to another.
void loadStartPage(SharedPreferences prefs) => startPage.value = StartPage.values.asNameMap()[prefs.getString(StartPage.key)] ?? StartPage.home;

Future<void> chooseStartPage(StartPage page) async {
  startPage.value = page;
  await (await SharedPreferences.getInstance()).setString(StartPage.key, page.name);
}
