import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/alarm.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/arrivals.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/home_layout.dart';
import 'package:keptbox/screens/account.dart' show AccountScreen;
import 'package:keptbox/screens/albums.dart' show AlbumsView;
import 'package:keptbox/screens/files.dart' show FilesScreen;
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/music.dart' show MusicScreen;
import 'package:keptbox/screens/photos.dart' show PhotosScreen;
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/start_page.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show thumbnailOf;
import 'package:shared_preferences/shared_preferences.dart';

/// The page the app opens with, chosen in Settings → Appearance (the owner, 2026-12-27).
void main() {
  Object? alarm;
  final asked = <String>[];
  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        asked.add(r.url.path);
        if (r.url.path.endsWith('/me/alarm')) return http.Response(jsonEncode({'alarm': alarm}), 200);
        if (r.url.path.endsWith('/me/arrivals')) return http.Response('{"arrivals":null}', 200);
        if (r.url.path.endsWith('/me/storage')) {
          return http.Response(jsonEncode({'categories': [], 'trash_bytes': 0, 'free_bytes': 100 << 30, 'total_bytes': 200 << 30, 'largest_files': [], 'largest_folders': []}), 200);
        }
        return http.Response('{"items":[]}', 200);
      }));

  final pictures = thumbnailOf;
  setUp(() async {
    thumbnailOf = (_, _, _) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
    alarm = null;
    asked.clear();
    SharedPreferences.setMockInitialValues({'camera-enabled': true});
    await HomeLayout.instance.load();
    startPage.value = StartPage.home;
    AlarmWatch.instance = AlarmWatch();
    ArrivalWatch.instance = ArrivalWatch();
    BackupMonitor.instance
      ..holdForLook = true
      ..live = null;
  });
  tearDown(() {
    thumbnailOf = pictures;
    startPage.value = StartPage.home;
    BackupMonitor.instance
      ..holdForLook = false
      ..unwatch();
  });

  Future<void> rest(WidgetTester tester) async {
    for (var i = 0; i < 12; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> open(WidgetTester tester, StartPage page) async {
    startPage.value = page;
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    await rest(tester);
  }

  Future<void> close(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 9));
    BackupMonitor.instance.unwatch();
  }

  Finder inBar(String label) => find.descendant(of: find.byKey(const ValueKey('dock')), matching: find.text(label));

  // Whether back left the app.
  List<String> leaving(WidgetTester tester) {
    final said = <String>[];
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'SystemNavigator.pop') said.add('left');
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(SystemChannels.platform, null));
    return said;
  }

  // What each choice shows, and whether Home was drawn for nothing behind it.
  final pages = <StartPage, Type>{
    StartPage.home: HomeScreen,
    StartPage.files: FilesScreen,
    StartPage.all: PhotosScreen,
    StartPage.photos: PhotosScreen,
    StartPage.videos: PhotosScreen,
    StartPage.albums: AlbumsView,
    StartPage.music: MusicScreen,
  };

  test('every page that can be chosen is tried here', () => expect(pages.keys, StartPage.values));

  for (final MapEntry(key: page, value: screen) in pages.entries) {
    testWidgets('opens with ${page.name}', (tester) async {
      await open(tester, page);
      expect(find.byType(screen), findsOneWidget, reason: 'on screen');
      if (page.tab == 2) {
        // The words at its top say which of its tabs it is.
        final tabs = tester.widget<PageView>(find.descendant(of: find.byType(PhotosScreen), matching: find.byType(PageView)).first).controller!;
        expect(tabs.page, ['all', 'photos', 'videos', 'albums'].indexOf(page.name));
      }
      expect(find.byType(HomeScreen, skipOffstage: false), page.tab == 0 ? findsOneWidget : findsNothing);
      await close(tester);
    });
  }

  testWidgets('back leads from any place to the page it opened with, and from there out of the app', (tester) async {
    final left = leaving(tester);
    await open(tester, StartPage.videos);
    await tester.tap(inBar('Files'));
    await rest(tester);
    expect(find.byType(FilesScreen), findsOneWidget);
    await tester.binding.handlePopRoute();
    await rest(tester);
    expect(find.byType(PhotosScreen), findsOneWidget);
    expect(left, isEmpty);
    await tester.binding.handlePopRoute();
    await rest(tester);
    expect(left, ['left']);
    await close(tester);
  });

  testWidgets('from Music back leads to Home, and from there out', (tester) async {
    final left = leaving(tester);
    await open(tester, StartPage.music);
    await tester.binding.handlePopRoute();
    await rest(tester);
    expect(find.byType(MusicScreen), findsNothing);
    expect(find.byType(HomeScreen), findsOneWidget);
    expect(left, isEmpty);
    await tester.binding.handlePopRoute();
    await rest(tester);
    expect(left, ['left']);
    await close(tester);
  });

  testWidgets('a notice that Home tells of shows Home, also from under Music', (tester) async {
    await open(tester, StartPage.music);
    Shell.ask!('home');
    await rest(tester);
    expect(find.byType(MusicScreen), findsNothing);
    expect(find.byType(HomeScreen), findsOneWidget);
    await close(tester);
  });

  // Home alone asked whether many files changed at once (ADR 0070): whoever opens elsewhere would not have heard of it.
  testWidgets('what Home has to say is asked for wherever the app opens, and marked on its place in the bar', (tester) async {
    alarm = {'from': 1, 'to': 2, 'changed': 400, 'deleted': 3, 'via': []};
    await open(tester, StartPage.files);
    expect(asked, containsAll(['/api/v1/me/alarm', '/api/v1/me/arrivals', '/api/v1/updates/app']));
    expect(find.byKey(const ValueKey('home-waits')), findsOneWidget);
    await tester.tap(inBar('Home'));
    await rest(tester);
    expect(find.byType(AlarmCard), findsOneWidget);
    expect(find.byKey(const ValueKey('home-waits')), findsNothing, reason: 'it is said on the page itself');
    await close(tester);
  });

  testWidgets('Music lies over Home: the mark is there until one goes to Home itself', (tester) async {
    alarm = {'from': 1, 'to': 2, 'changed': 400, 'deleted': 3, 'via': []};
    await open(tester, StartPage.music);
    expect(find.byKey(const ValueKey('home-waits')), findsOneWidget);
    await tester.tap(inBar('Home'));
    await rest(tester);
    expect(find.byType(AlarmCard), findsOneWidget);
    expect(find.byKey(const ValueKey('home-waits')), findsNothing);
    await close(tester);
  });

  testWidgets('with nothing to say there is no mark', (tester) async {
    await open(tester, StartPage.all);
    expect(find.byKey(const ValueKey('home-waits')), findsNothing);
    await close(tester);
  });

  testWidgets('chosen in Appearance, it is kept, and what is on screen stays there', (tester) async {
    await open(tester, StartPage.home);
    await tester.tap(inBar('Settings'));
    await rest(tester);
    await tester.scrollUntilVisible(find.byKey(const ValueKey('account-appearance')), 200, scrollable: find.descendant(of: find.byType(AccountScreen), matching: find.byType(Scrollable)).first);
    await rest(tester);
    await tester.tap(find.byKey(const ValueKey('account-appearance')));
    await rest(tester);
    final row = find.byKey(const ValueKey('account-start-page'));
    expect(find.descendant(of: row, matching: find.text('The app opens with: Home')), findsOneWidget);
    await tester.tap(row);
    await rest(tester);
    for (final page in StartPage.values) {
      expect(find.byKey(ValueKey('start-${page.name}')), findsOneWidget, reason: page.name);
    }
    await tester.tap(find.byKey(const ValueKey('start-videos')));
    await rest(tester);
    expect(find.descendant(of: row, matching: find.text('The app opens with: Videos')), findsOneWidget);
    final prefs = await SharedPreferences.getInstance();
    expect(prefs.getString(StartPage.key), 'videos');
    startPage.value = StartPage.home;
    loadStartPage(prefs);
    expect(startPage.value, StartPage.videos, reason: 'the next time the app opens');
    await close(tester);
  });

  test('a page this app does not know, from a newer one, is Home', () async {
    SharedPreferences.setMockInitialValues({StartPage.key: 'calendar'});
    loadStartPage(await SharedPreferences.getInstance());
    expect(startPage.value, StartPage.home);
  });
}
