import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart' show BackupResult, PhotoState;
import 'package:keptbox/connection.dart';
import 'package:keptbox/home_layout.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/screens/home_settings.dart';
import 'package:keptbox/screens/account.dart' show AccountScreen, ServerAddresses;
import 'package:keptbox/screens/files.dart' show FileTile, HiddenFiles;
import 'package:keptbox/audio.dart';
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/music.dart' show SongGroupScreen;
import 'package:keptbox/screens/player.dart' show NowPlaying;
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/session.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/file_sheet.dart' show showFileSheet;
import 'package:keptbox/screens/photos.dart' show PhotosScreen;
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:keptbox/ui/widgets.dart' show messenger, thumbnailOf;
import 'package:shared_preferences/shared_preferences.dart';

Map<String, dynamic> file(String id, String name, String mime, int mtime) => {'id': id, 'name': name, 'kind': 'file', 'size': 2048, 'mime': mime, 'rev': 1, 'mtime': mtime, 'parent_id': 'root'};

class _Plays extends Music {
  _Plays(Api from, Node song) {
    api = from;
    queue = [song];
  }
  @override
  Stream<Duration> get positions => Stream.value(Duration.zero);
  @override
  Duration? get length => const Duration(minutes: 3);
  @override
  int get index => 0;
  @override
  bool get playing => false;
  @override
  bool get hasNext => false;
  @override
  bool get shuffled => false;
  @override
  List<int> get order => [0];
}

void main() {
  // The app's own font: the test's has wide letters, and what fits in the app would not fit.
  setUpAll(() async {
    final loader = FontLoader('Instrument Sans');
    for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
      loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
    }
    await loader.load();
  });

  late List<http.Request> seen;
  var down = false;
  Duration storageTakes = Duration.zero;
  Map<String, Object> storageMore = {};
  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        seen.add(r);
        if (down) throw const SocketException('no route');
        final path = r.url.path;
        if (path.endsWith('/me/storage')) {
          await Future.delayed(storageTakes);
          return http.Response(jsonEncode({
            'categories': [
              for (final c in ['images', 'videos', 'audio', 'documents', 'archives']) {'category': c, 'bytes': 1 << 30, 'files': 4321},
            ],
            'trash_bytes': 1 << 29,
            'free_bytes': 100 << 30,
            'total_bytes': 200 << 30,
            'largest_files': [],
            'largest_folders': [],
            ...storageMore,
          }), 200);
        }
        if (path.endsWith('/albums')) return http.Response(jsonEncode({'items': [{'id': 'a1', 'name': 'Summer K1744', 'owner': {'id': 'u', 'username': 'robin', 'display_name': ''}, 'mine': true, 'can_add': true, 'count': 3, 'cover_id': null, 'members': 0, 'created_at': 1, 'updated_at': 2}]}), 200);
        if (path.endsWith('/me/favorites')) return http.Response(jsonEncode({'items': [file('f1', 'a.jpg', 'image/jpeg', 1), file('f2', 'b.jpg', 'image/jpeg', 2)]}), 200);
        if (path.endsWith('/files')) {
          final type = r.url.queryParameters['type'];
          if (type == 'images') return http.Response(jsonEncode({'items': [for (var i = 0; i < 12; i++) file('i$i', 'p$i.jpg', 'image/jpeg', i)]}), 200);
          if (type == 'videos') return http.Response(jsonEncode({'items': [file('v1', 'film.mp4', 'video/mp4', 500)]}), 200);
          if (type == 'documents') return http.Response(jsonEncode({'items': [file('d1', 'note.pdf', 'application/pdf', 700), file('d2', 'old.pdf', 'application/pdf', 100)]}), 200);
          if (type == 'audio') return http.Response(jsonEncode({'items': [file('a1', 'song.mp3', 'audio/mpeg', 600), file('a2', 'older.mp3', 'audio/mpeg', 50)]}), 200);
          if (type == null) return http.Response(jsonEncode({'items': [for (var i = 0; i < 40; i++) file('i$i', 'p$i.jpg', 'image/jpeg', i), file('d1', 'note.pdf', 'application/pdf', 700), file('a1', 'song.mp3', 'audio/mpeg', 600), file('v1', 'film.mp4', 'video/mp4', 500)]}), 200);
          return http.Response('{"items":[]}', 200);
        }
        return http.Response('{"items":[]}', 200);
      }));

  // No pictures from the disk: a slow run got as far as asking for the phone's folder, which a test has not.
  final pictures = thumbnailOf;
  tearDown(() => thumbnailOf = pictures);
  setUp(() async {
    thumbnailOf = (_, _, _) => MemoryImage(base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=='));
    seen = [];
    down = false;
    storageTakes = Duration.zero;
    storageMore = {};
    SharedPreferences.setMockInitialValues({'camera-enabled': true});
    await HomeLayout.instance.load(); // what Home shows, as it is at first
    BackupMonitor.instance
      ..holdForLook = true
      ..live = null;
  });
  tearDown(() {
    BackupMonitor.instance
      ..holdForLook = false
      ..unwatch();
  });

  Future<App> show(WidgetTester tester, {void Function(int)? tab}) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: app, openTab: tab ?? (_) {})));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    return app;
  }

  // Home keeps its watch on the backup for as long as the app lives: a test has to end it.
  void home(String name, Future<void> Function(WidgetTester) body) => testWidgets(name, (tester) async {
        await body(tester);
        BackupMonitor.instance.unwatch();
      });

  home('the Home search bar opens the KeptBox search', (tester) async {
    await show(tester);
    final search = find.widgetWithText(OutlinedButton, 'Search in KeptBox');
    expect(search, findsOneWidget);
    await tester.tap(search);
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsOneWidget);
  });

  home('the icon at the top is a small lens while the backup only looks, the cloud and its arrow while it sends', (tester) async {
    await show(tester);
    final m = BackupMonitor.instance;
    final icon = find.descendant(of: find.bySemanticsLabel('Backup').first, matching: find.byType(Icon));
    Future<IconData?> with_(LiveBackup l) async {
      m.live = l;
      m.notifyListeners();
      await tester.pump();
      return tester.widget<Icon>(icon.first).icon;
    }

    final at = DateTime.now().millisecondsSinceEpoch;
    expect(await with_(LiveBackup(looking: true, at: at, where: 'Camera', checked: 30, expected: 60)), LucideIcons.search);
    expect(find.textContaining('Looking'), findsNothing);
    expect(await with_(LiveBackup(at: at, total: 4, done: 1)), LucideIcons.cloudUpload);
    m.live = null;
  });

  home('the search bar stands where it was dragged, with the gap of the grid', (tester) async {
    final layout = HomeLayout.instance;
    addTearDown(layout.reset);
    int at(String part) => layout.parts.indexWhere((p) => p.$1 == part);
    await layout.movePart(at('search'), 0);
    await layout.movePart(0, at('mine'));
    await show(tester);
    final search = find.widgetWithText(OutlinedButton, 'Search in KeptBox');
    double under(Finder upper, Finder lower) => tester.getRect(lower).top - tester.getRect(upper).bottom;
    Finder tile(String label) => find.bySemanticsLabel(RegExp('^$label')).first;
    final between = under(tile('Favorites'), tile('Music'));
    expect(between, 8);
    expect(under(tile('Vault'), search), between, reason: 'as far as the tiles are from each other');
    await layout.movePart(at('search'), at('mine'));
    await tester.pump();
    expect(under(search, find.text('Mine')), greaterThan(0), reason: 'dragged above it');
    await layout.turnPart('search', false);
    await tester.pump();
    expect(search, findsNothing);
  });

  // The owner, 2026-12-23: above Mine it stuck to the photos over it, with a big gap under it.
  home('the search bar between two parts has as much room above as below', (tester) async {
    final layout = HomeLayout.instance;
    addTearDown(layout.reset);
    await show(tester);
    final search = find.widgetWithText(OutlinedButton, 'Search in KeptBox');
    for (final (above, over) in [('photos', find.byKey(const ValueKey('home-mosaic'))), ('latest', find.byType(FileTile).last)]) {
      layout.parts = [(above, true), ('search', true), ('mine', true)];
      await layout.movePart(0, 0);
      await tester.pump();
      final up = tester.getRect(search).top - tester.getRect(over).bottom, down = tester.getRect(find.text('Mine')).top - tester.getRect(search).bottom;
      expect(up, inInclusiveRange(down - 12, down + 2), reason: '$above: $up above, $down below');
      expect(up, greaterThanOrEqualTo(14), reason: above);
    }
  });

  home('the search bar goes inside Mine or On your server, as chosen, and stands by itself while that part is away', (tester) async {
    final layout = HomeLayout.instance;
    addTearDown(layout.reset);
    layout.parts = [('search', true), ('mine', true), ('server', true)];
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const HomeSettingsScreen()));
    await tester.tap(find.text('Search bar'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Inside Mine'));
    await tester.pumpAndSettle();
    expect((layout.searchIn, layout.shows('search')), ('mine', true));
    expect(find.text('Inside Mine'), findsOneWidget, reason: 'the row says where it is');
    await layout.load();
    expect(layout.searchIn, 'mine', reason: 'kept');
    layout.parts = [('search', true), ('mine', true), ('server', true)];
    await show(tester);
    final search = find.widgetWithText(OutlinedButton, 'Search in KeptBox');
    double top(Finder f) => tester.getRect(f).top;
    expect(search, findsOneWidget);
    expect((top(find.text('Mine')) < top(search), top(search) < top(find.bySemanticsLabel(RegExp('^Favorites')).first)), (true, true));
    await layout.putSearch('server');
    await tester.pump();
    expect(search, findsOneWidget);
    expect(top(search), greaterThan(top(find.text('On your server'))));
    await layout.movePart(layout.parts.indexWhere((p) => p.$1 == 'search'), 0);
    await layout.turnPart('server', false);
    await tester.pump();
    expect(top(search), lessThan(top(find.text('Mine'))), reason: 'by itself, where it was dragged');
  });

  home('the page stays short on a 393 by 852 view', (tester) async {
    await show(tester);
    final extent = tester.state<ScrollableState>(find.byType(Scrollable).first).position.maxScrollExtent;
    // ignore: avoid_print
    print('HOME EXTENT $extent');
    expect(extent, lessThan(600)); // 427 before the Mine block, measured with the test's wide letters
  });

  // A share (quota) is no disk: what it does not hold is not "something else on the disk", even when the
  // disk has less room left than the share (plan 53).
  home('with a share the bar draws no other things, and a fuller disk is said', (tester) async {
    Finder others() => find.byWidgetPredicate((w) => w is ColoredBox && w.color == KB.dark.faint);
    await show(tester);
    expect(others(), findsOneWidget, reason: 'a disk shared with other things');
    expect(find.text('The server’s disk has less room left than your share.'), findsNothing);
    storageMore = {'quota': true, 'limited_by_disk': true};
    await tester.pumpWidget(const SizedBox());
    await show(tester);
    expect(others(), findsNothing);
    expect(find.text('100 GB'), findsOneWidget);
    expect(find.text('The server’s disk has less room left than your share.'), findsOneWidget);
  });

  // K1719: the photos did not show until the storage report, the slowest answer, had come too.
  home('the photos show without waiting for the storage report', (tester) async {
    storageTakes = const Duration(seconds: 10);
    await show(tester);
    expect(find.text('Photos on KeptBox'), findsOneWidget, reason: 'shown before the report came');
    await tester.pump(const Duration(seconds: 11));
  });

  // K1744, K1746: what Home shows, its order and Mine's tiles are the person's.
  home('Home shows the parts chosen, in the order chosen, and asks only for those', (tester) async {
    await show(tester);
    expect(find.text('Added to KeptBox'), findsOneWidget);
    expect(seen.where((r) => r.url.path.endsWith('/albums')), isEmpty, reason: 'albums are not shown: not asked for');
    await HomeLayout.instance.turnPart('latest', false);
    await HomeLayout.instance.turnPart('albums', true);
    final mine = HomeLayout.instance.parts.indexWhere((p) => p.$1 == 'mine');
    await HomeLayout.instance.movePart(mine, 0); // Mine first
    for (var i = 0; i < 5; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text('Added to KeptBox'), findsNothing);
    expect(seen.where((r) => r.url.path.endsWith('/albums')), isNotEmpty);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -600));
    await tester.pump();
    expect(find.text('Summer K1744'), findsOneWidget, reason: 'the albums, now asked for and shown');
    await tester.drag(find.byType(Scrollable).first, const Offset(0, 1200));
    await tester.pump();
    expect(tester.getTopLeft(find.text('Mine')).dy, lessThan(tester.getTopLeft(find.text('Photos on KeptBox')).dy), reason: 'Mine first, as moved');
  });

  home('Mine has the tiles chosen, two to a row, in their order', (tester) async {
    await HomeLayout.instance.turnTile('vault', false);
    await HomeLayout.instance.turnTile('people', false);
    await HomeLayout.instance.turnTile('map', true);
    await show(tester);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -500));
    await tester.pump();
    expect(find.text('Vault'), findsNothing);
    for (final tile in ['Favorites', 'On this phone', 'Music', 'Trash', 'Map']) {
      expect(find.text(tile), findsWidgets, reason: tile);
    }
    expect(find.text('People'), findsNothing);
    expect((tester.getCenter(find.text('Trash')).dy - tester.getCenter(find.text('Music')).dy).abs(), lessThan(12), reason: 'Music and Trash share a row');
  });

  // The owner, 2026-12-26: a last row half empty looked unfinished.
  home('a tile alone in the last row of Mine takes the whole row', (tester) async {
    Rect box(String label) => tester.getRect(find.ancestor(of: find.text(label), matching: find.byWidgetPredicate((w) => w is Container && w.decoration is BoxDecoration)).first);
    await HomeLayout.instance.turnTile('vault', false);
    await show(tester);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -500));
    await tester.pump();
    final left = box('Favorites'), right = box('On this phone'), last = box('People');
    expect((last.left, last.right), (left.left, right.right));
    expect(last.height, left.height, reason: 'wider, not higher');
    expect(box('Trash').width, left.width, reason: 'the rows of two stay as they are');

    await HomeLayout.instance.turnTile('vault', true);
    await tester.pump();
    expect((box('People').width, box('Vault').width), (left.width, right.width), reason: 'two again');
  });

  // 2026-12-06, the owner: "Home: what shows" ended under the bar at the bottom. The shell measures its bar
  // (with the phone's own buttons below it) and every page of a tab keeps clear of it.
  home('in the app, the end of a page in a tab scrolls clear of the bar at the bottom, the phone\'s buttons too', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(bottom: 48); // three-button navigation
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
    final dockTop = tester.getTopLeft(find.byKey(const ValueKey('dock'))).dy;
    expect(852 - dockTop, greaterThan(48 + 60), reason: 'the navigation above the phone\'s buttons');
    expect(MediaQuery.paddingOf(tester.element(find.byType(HomeScreen))).bottom, closeTo(852 - dockTop, .5), reason: 'told to the pages of a tab');
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -3000));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('home-customize')));
    await tester.pumpAndSettle();
    await tester.drag(find.byType(CustomScrollView), const Offset(0, -3000));
    await tester.pumpAndSettle();
    expect(tester.getBottomLeft(find.byKey(const ValueKey('tile-map'))).dy, lessThan(dockTop), reason: 'its last row above the bar');
    await tester.pumpWidget(const SizedBox());
  });

  // Issue #4: from the page of the song that plays, its album opens in the tab one was in, once.
  home('the album of the song that plays opens in the tab on the screen, and back leads where one was', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final was = Music.instance, api = server();
    Music.instance = _Plays(api, Node.fromJson({...file('a1', 'song.mp3', 'audio/mpeg', 600), 'song': {'title': 'Harbour', 'artist': 'Deniz Kaya', 'album': 'Shore', 'folder': 'Music'}}));
    addTearDown(() => Music.instance = was);
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    Future<void> rest() async {
      for (var i = 0; i < 10; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    await rest();
    for (var i = 0; i < 2; i++) {
      await tester.tap(find.descendant(of: find.byType(MiniPlayer), matching: find.text('Harbour')));
      await rest();
      await tester.tap(find.text('From Shore'));
      await rest();
      expect(find.byType(NowPlaying), findsNothing);
      expect(find.byType(SongGroupScreen), findsOneWidget);
      expect(find.byType(MiniPlayer), findsOneWidget, reason: 'the bar of the tabs is still there');
    }
    await tester.binding.handlePopRoute();
    await rest();
    expect(find.byType(SongGroupScreen, skipOffstage: false), findsNothing, reason: 'it was opened once, not twice');
    expect(find.byType(HomeScreen), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
  });

  // On an iPhone what was scrolled past showed behind the clock (2026-12-23).
  home('scrolled, a tab ends under the clock; its own button, pressed again, goes back to the top', (tester) async {
    tester.view.physicalSize = const Size(393, 600);
    tester.view.devicePixelRatio = 1;
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(top: 59);
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    Future<void> wait() async {
      for (var i = 0; i < 12; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    await wait();
    final dock = find.byKey(const ValueKey('dock'));
    for (final (label, page) in [('Home', HomeScreen), ('Settings', AccountScreen)]) {
      await tester.tap(find.descendant(of: dock, matching: find.text(label)));
      await wait();
      final list = find.descendant(of: find.byType(page), matching: find.byType(Scrollable)).first;
      final at = tester.state<ScrollableState>(list).position;
      expect(tester.getTopLeft(list).dy, 59, reason: '$label ends under the clock');
      expect(at.pixels, 0);
      await tester.drag(list, const Offset(0, -350));
      await wait();
      expect(at.pixels, greaterThan(100));
      await tester.tap(find.descendant(of: dock, matching: find.text(label)));
      await wait();
      expect(at.pixels, 0, reason: '$label is at its top again');
    }
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 9));
  });

  // Left with back, Android ends the activity while the app lives on; the next one took the first back for itself, and
  // closed the app from any tab (found 2026-12-24).
  home('come back after leaving, it says again that back is its own', (tester) async {
    final told = <Object?>[];
    final messenger = tester.binding.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'SystemNavigator.setFrameworkHandlesBack') told.add(call.arguments);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(SystemChannels.platform, null));
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    await tester.pump(const Duration(seconds: 1));
    for (final s in [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused, AppLifecycleState.detached]) {
      tester.binding.handleAppLifecycleStateChanged(s);
    }
    await tester.pump();
    told.clear();
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await tester.pump(const Duration(seconds: 1));
    expect(told, [true]);
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 9));
  });

  // Music has its place on Home; a sixth part spoiled the bar (the owner, 2026-12-24).
  home('the bar at the bottom has its four places and the plus, whatever was chosen before', (tester) async {
    SharedPreferences.setMockInitialValues({'music-below': true}); // chosen while it could be
    await HomeLayout.instance.load();
    tester.view.physicalSize = const Size(360, 780);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    Future<void> wait() async {
      for (var i = 0; i < 12; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    await wait();
    final dock = find.byKey(const ValueKey('dock'));
    Finder at(String label) => find.descendant(of: dock, matching: find.text(label));
    expect(at('Music'), findsNothing);
    await tester.tap(at('Settings'));
    await wait();
    await tester.scrollUntilVisible(find.byKey(const ValueKey('account-appearance')), 200, scrollable: find.descendant(of: find.byType(AccountScreen), matching: find.byType(Scrollable)).first);
    await wait();
    await tester.tap(find.byKey(const ValueKey('account-appearance')));
    await wait();
    expect(find.textContaining('bottom bar'), findsNothing);
    expect(at('Music'), findsNothing);
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 9));
  });

  // The owner, 2026-12-23: from a picture met in a folder or a search to its place among all of them.
  home('Show in Photos in a picture\'s sheet goes to it on the Photos tab; one that is not there is said', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(scaffoldMessengerKey: messenger, theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
    Future<void> wait() async {
      for (var i = 0; i < 15; i++) {
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    Future<void> ask(Node n) async {
      final nav = Navigator.of(tester.element(find.byType(HomeScreen, skipOffstage: false)), rootNavigator: true);
      unawaited(nav.push(MaterialPageRoute(builder: (_) => const Scaffold(body: Text('a folder')))));
      await wait();
      unawaited(showFileSheet(nav.context, api, n, app: app, trash: () async {}));
      await wait();
      await tester.ensureVisible(find.byKey(const ValueKey('sheet-in-photos')));
      await tester.tap(find.byKey(const ValueKey('sheet-in-photos')));
      await wait();
      expect(find.text('a folder'), findsNothing);
      expect(find.byType(PhotosScreen), findsOneWidget);
    }

    await wait();
    // Only for photos and videos (the owner, 2026-12-28): a song goes into an album too, but never onto Photos.
    final nav = Navigator.of(tester.element(find.byType(HomeScreen)), rootNavigator: true);
    for (final (name, mime, offered) in [('song.mp3', 'audio/mpeg', false), ('list.pdf', 'application/pdf', false), ('film.mp4', 'video/mp4', true)]) {
      unawaited(showFileSheet(nav.context, api, Node.fromJson(file('s', name, mime, 3)), app: app, trash: () async {}));
      await wait();
      expect(find.byKey(const ValueKey('sheet-in-photos')), offered ? findsOneWidget : findsNothing, reason: name);
      expect(find.text('Add to album'), name.endsWith('.pdf') ? findsNothing : findsOneWidget, reason: name);
      nav.pop();
      await wait();
    }

    final marked = find.byWidgetPredicate((w) => w is DecoratedBox && w.decoration is BoxDecoration && (w.decoration as BoxDecoration).border != null && (w.decoration as BoxDecoration).border!.top.width == 3);
    await ask(Node.fromJson(file('i3', 'p3.jpg', 'image/jpeg', 3)));
    expect(marked, findsOneWidget);
    await tester.pump(const Duration(seconds: 3));
    await ask(Node.fromJson(file('elsewhere', 'x.jpg', 'image/jpeg', 3))); // the page is there already this time
    expect(marked, findsNothing);
    expect(find.textContaining('It is not on the Photos page'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 9));
  });

  home('the way to choose is at the end of Home, and a switch there shows at once', (tester) async {
    tester.view.padding = tester.view.viewPadding = const FakeViewPadding(bottom: navSpace); // the bar at the bottom, as the shell tells a tab's page
    await show(tester);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -2000));
    await tester.pump();
    await tester.tap(find.byKey(const ValueKey('home-customize')));
    await tester.pumpAndSettle();
    expect(find.byType(HomeSettingsScreen), findsOneWidget);
    // Its last row can be scrolled clear of the bottom bar, which lies over the page.
    await tester.drag(find.byType(CustomScrollView), const Offset(0, -3000));
    await tester.pumpAndSettle();
    expect(tester.view.physicalSize.height / tester.view.devicePixelRatio - tester.getBottomLeft(find.byKey(const ValueKey('tile-map'))).dy, greaterThan(navSpace));
    await tester.drag(find.byType(CustomScrollView), const Offset(0, 3000));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const ValueKey('part-latest')));
    await tester.pumpAndSettle();
    expect(HomeLayout.instance.shows('latest'), false);
    expect((await SharedPreferences.getInstance()).getString(HomeLayout.partsKey), contains('"id":"latest","on":false'), reason: 'kept');
    await tester.tap(find.byKey(const ValueKey('home-reset')));
    await tester.pumpAndSettle();
    expect(HomeLayout.instance.shows('latest'), true, reason: 'back to default');
  });

  home('asks for what it shows and no more', (tester) async {
    await show(tester);
    final files = seen.where((r) => r.url.path.endsWith('/files'));
    expect(files.every((r) => r.url.queryParameters['limit'] != null), isTrue);
    expect(files.firstWhere((r) => r.url.queryParameters['type'] == 'images').url.queryParameters['limit'], '12');
  });

  // The owner, 2026-12-09: Added to KeptBox, the kinds and Photos leave out the hidden files as the folders do,
  // unless chosen; what is cleaned up counts them all.
  home('its lists leave out the hidden files unless they are shown', (tester) async {
    HiddenFiles.instance = HiddenFiles();
    Api.hiddenShown = false;
    addTearDown(() {
      HiddenFiles.instance = HiddenFiles();
      Api.hiddenShown = false;
    });
    await show(tester);
    final files = seen.where((r) => r.url.path.endsWith('/files')).toList();
    expect(files, isNotEmpty);
    expect(files.every((r) => r.url.queryParameters['no_hidden'] == '1'), isTrue, reason: 'hidden left out at first');
    final api = server();
    seen.clear();
    await api.browse(type: 'images', noDisks: true);
    expect(seen.single.url.queryParameters['no_hidden'], isNull, reason: 'cleaning up counts them');
    await HiddenFiles.instance.set(true);
    seen.clear();
    await api.browse(type: 'images');
    await api.browseTaken('images');
    await api.browseInParts(type: 'documents').first;
    expect(seen.length, 3);
    expect(seen.every((r) => r.url.queryParameters['no_hidden'] == null), isTrue, reason: 'shown, as chosen in a folder');
    // Kept, and read again at the start before any list.
    HiddenFiles.instance = HiddenFiles();
    Api.hiddenShown = false;
    await HiddenFiles.instance.load();
    expect(Api.hiddenShown, isTrue);
  });

  home('counts all the photos from the report, not from the few it loaded', (tester) async {
    await show(tester);
    expect(find.text('+4318'), findsOneWidget);
  });

  home('Mine has its six tiles; Vault and Trash left the server list', (tester) async {
    await show(tester);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -300)); // Home's end has a button now: not past it
    await tester.pump();
    // In this order, and below what was added last, as the owner asked.
    expect(tester.getTopLeft(find.text('Added to KeptBox')).dy, lessThan(tester.getTopLeft(find.text('Mine')).dy));
    expect(tester.getTopLeft(find.text('Music')).dx, lessThan(tester.getTopLeft(find.text('Trash')).dx));
    expect(find.descendant(of: find.ancestor(of: find.text('Trash'), matching: find.byType(Column)).first, matching: find.byType(LinearProgressIndicator)), findsNothing, reason: 'no bar on the Trash tile');
    for (final tile in ['Favorites', 'On this phone', 'Music', 'Trash', 'People', 'Vault']) {
      expect(find.text(tile), findsOneWidget, reason: tile);
    }
    expect(find.text('Recent'), findsNothing);
    expect(find.textContaining('until they go for good'), findsNothing);
    expect(find.text('2 files'), findsOneWidget);
    expect(find.text('512 MB'), findsOneWidget);
  });

  home('the newest three that are not pictures, whatever else came in since, each with a way to its folder', (tester) async {
    await show(tester);
    await tester.drag(find.byType(Scrollable).first, const Offset(0, -300));
    await tester.pump();
    final order = ['note.pdf', 'song.mp3', 'film.mp4'].map((n) => tester.getTopLeft(find.text(n)).dy).toList();
    expect(order[0] < order[1] && order[1] < order[2], isTrue);
    expect(find.text('old.pdf'), findsNothing);
    expect(find.byTooltip('Show in folder'), findsNWidgets(3));
  });

  home('has no avatar: the account is in the bottom bar', (tester) async {
    await show(tester);
    expect(find.bySemanticsLabel('Account'), findsNothing);
  });

  group('with the server away', () {
    Future<void> away(WidgetTester tester) async {
      down = true;
      final app = await show(tester);
      app.connection.markUnreachable();
      await tester.pump();
    }

    home('the banner says why, no error pops up, and nothing moves: Mine stays below what came before it', (tester) async {
      // The owner, 2026-11-11: the hand finds things where they were. It used to jump to the top.
      final app = await show(tester);
      final before = [for (final h in ['Added to KeptBox', 'Mine']) tester.getTopLeft(find.text(h)).dy];
      expect(before[0], lessThan(before[1]));
      app.connection.markUnreachable();
      await tester.pump();
      expect(find.textContaining('Offline. Files on this phone still open.'), findsOneWidget); // calm, not an error to fix (K1401)
      expect(tester.getTopLeft(find.text('Added to KeptBox')).dy, lessThan(tester.getTopLeft(find.text('Mine')).dy));
      expect(find.byType(SnackBar), findsNothing);
      expect(find.text('On your server'), findsNothing);
    });

    home('the trash and the vault say they need a connection, and do not try', (tester) async {
      await away(tester);
      expect(find.text('Needs a connection'), findsNWidgets(2));
      seen.clear();
      await tester.tap(find.text('Trash'));
      await tester.pump();
      expect(find.text('This needs a connection to your server.'), findsOneWidget);
      expect(find.byType(TrashScreen), findsNothing);
    });

    home('losing the line and having it again says nothing over the page: only Home has its one line', (tester) async {
      final api = server();
      final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), scaffoldMessengerKey: messenger, home: Shell(app: app)));
      await tester.pump(const Duration(milliseconds: 100));
      down = true;
      app.connection.markUnreachable();
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byType(SnackBar), findsNothing);
      expect(find.textContaining('Offline. Files on this phone'), findsOneWidget);
      down = false;
      final before = Transfers.instance.arrived.value;
      app.connection.unreachable = false;
      app.connection.notifyListeners();
      await tester.pump(const Duration(milliseconds: 500));
      expect(find.byType(SnackBar), findsNothing);
      expect(Transfers.instance.arrived.value, greaterThan(before), reason: 'every page loads again by itself');
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    home('a backup asked for meanwhile waits for the server, and is tried when it answers again', (tester) async {
      const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
      tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(net, (_) async => ['mobile']);
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(net, null));
      const changes = EventChannel('dev.fluttercommunity.plus/connectivity_status');
      tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, MockStreamHandler.inline(onListen: (_, _) {}));
      addTearDown(() => tester.binding.defaultBinaryMessenger.setMockStreamHandler(changes, null));
      final api = server(), m = BackupMonitor.instance;
      final app = App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
      await tester.pump(const Duration(milliseconds: 100));
      down = true;
      app.connection.markUnreachable();
      await tester.pump();
      expect(m.reaches, app.connection.answers, reason: 'the backup asks for the server before it looks at anything');
      final dir = Directory.systemTemp.createTempSync('away'), lock = lockFile;
      var asked = 0;
      addTearDown(() {
        lockFile = lock;
        m.reaches = () async => true;
        dir.deleteSync(recursive: true);
      });
      lockFile = () async => File('${dir.path}/backup.lock');
      m.reaches = () async => ++asked < 0; // away
      await tester.runAsync(() => m.run(app.api, 'root', allFolders: true));
      expect(asked, 1);
      down = false;
      await tester.runAsync(() async {
        app.connection.unreachable = false;
        app.connection.notifyListeners();
        for (var i = 0; i < 40 && asked < 2; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 25));
        }
        await m.end();
      });
      expect(asked, 2);
      await tester.pumpWidget(const SizedBox());
      await tester.pump(const Duration(seconds: 5));
    });

    home('comes back with the rest of the page when the server answers', (tester) async {
      await away(tester);
      expect(find.text('On your server'), findsNothing);
      down = false;
      final app = tester.widget<HomeScreen>(find.byType(HomeScreen)).app;
      seen.clear();
      app.connection.unreachable = false;
      app.connection.notifyListeners();
      await tester.pump();
      expect(seen, isNotEmpty, reason: 'asked at once, not in two seconds');
      await tester.drag(find.byType(Scrollable).first, const Offset(0, -300));
      await tester.pump();
      expect(find.textContaining('Offline. Files on this phone'), findsNothing);
      expect(find.text('On your server'), findsOneWidget);
      await tester.pump(const Duration(seconds: 3));
    });
  });

  // Away from home the home address cannot answer: that is said calmly, and the remote one is what counts
  // (the owner, 2026-12-12: "nothing answers", while the remote address let the app in).
  group('the server addresses', () {
    Future<Connection> open(WidgetTester tester, {required bool remoteAnswers}) async {
      SharedPreferences.setMockInitialValues({});
      final client = MockClient((r) async {
        if (r.url.host == '192.168.1.20') throw const SocketException('no route');
        if (r.url.path.endsWith('/health')) return remoteAnswers ? http.Response('{"status":"ok"}', 200) : throw const SocketException('down');
        return http.Response('{}', 404);
      });
      final api = Api('https://k.example', token: 't', client: client);
      final way = Connection(api, remote: api.base, client: client, onLocalNetwork: () async => false); // away from home
      final app = App(api: api, me: Me('robin', 'root'), connection: way, signOut: () async {});
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => TextButton(onPressed: () => showModalBottomSheet(context: c, isScrollControlled: true, builder: (_) => ServerAddresses(app: app)), child: const Text('open'))))));
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      await tester.enterText(find.widgetWithText(TextField, 'Home network address'), 'http://192.168.1.20:8044');
      await tester.ensureVisible(find.text('Save'));
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      return way;
    }

    testWidgets('the home address silent away from home: saved, said calmly, the sheet closes', (tester) async {
      final way = await open(tester, remoteAnswers: true);
      expect(find.byType(ServerAddresses), findsNothing);
      expect(find.text('Saved. The home address answers only on your home network.'), findsOneWidget);
      expect(find.textContaining('Nothing answers'), findsNothing);
      expect(way.home, 'http://192.168.1.20:8044');
    });

    testWidgets('neither answering: said, and the sheet stays', (tester) async {
      await open(tester, remoteAnswers: false);
      expect(find.byType(ServerAddresses), findsOneWidget);
      expect(find.text('Neither address answers right now. They are saved anyway.'), findsOneWidget);
    });
  });

  group('opening the app', () {
    Session holding(http.Client client) => _Holding(Api('https://k', token: 't', client: client));
    final ok = MockClient((r) async => r.url.path.endsWith('/me') ? http.Response(jsonEncode({'user': {'username': 'robin', 'is_admin': true}, 'root_id': 'root', 'used_bytes': 5}), 200) : http.Response('{}', 404));
    final gone = MockClient((r) async => throw const SocketException('no route'));
    MockClient says(int status) => MockClient((r) async => http.Response(jsonEncode({'error': {'code': 'x', 'message': 'said so'}}), status));

    test('with nobody signed in: the sign-in', () async {
      final o = await openSession(_Holding(null));
      expect((o.api, o.me, o.problem), (null, null, null));
    });

    test('remembers who is signed in, and opens with that when the server is away', () async {
      SharedPreferences.setMockInitialValues({});
      final first = await openSession(holding(ok));
      expect(first.me!.username, 'robin');
      final o = await openSession(holding(gone));
      expect((o.me?.username, o.me?.rootId, o.me?.isAdmin, o.problem), ('robin', 'root', true, null));
      expect(o.connection!.unreachable, isTrue);
    });

    test('what is remembered is there before the server is asked, and nothing goes out until it is known', () async {
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('robin', 'root'));
      final asked = <String>[];
      (String?, bool, bool, bool, int)? early;
      final o = await openSession(holding(MockClient((r) async {
        asked.add(r.url.path);
        return ok.send(http.Request(r.method, r.url)).then(http.Response.fromStream);
      })), onKnown: (o) => early = (o.me?.username, o.connection!.connecting, o.connection!.unreachable, o.api!.stranger, asked.length));
      expect(early, ('robin', true, true, true, 0));
      expect((o.me?.username, o.connection!.connecting), ('robin', false));
    });

    test('a line that is dead does not keep the app for minutes', () async {
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('robin', 'root'));
      final watch = Stopwatch()..start();
      final o = await openSession(holding(MockClient((r) => Completer<http.Response>().future)));
      expect((o.me?.username, o.connection?.unreachable), ('robin', true));
      expect(watch.elapsed, lessThan(const Duration(seconds: 6)));
    });

    test('the very first time, with nothing remembered, says it cannot be reached', () async {
      SharedPreferences.setMockInitialValues({});
      final o = await openSession(holding(gone));
      expect(o.api, isNull);
      expect(o.problem, isNotNull);
    });

    test('a server whose disk is away says so, even with something remembered', () async {
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('robin', 'root'));
      final o = await openSession(holding(says(503)));
      expect((o.api, o.problem), (null, 'said so'));
    });

    test('a refused sign-in ends it, and nothing is remembered: an old session cannot open offline', () async {
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('robin', 'root'));
      final s = _Holding(Api('https://k.example.org', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'error': {'code': 'unauthenticated', 'message': 'your session has ended; sign in again'}}), 401))));
      final o = await openSession(s);
      expect((o.api, o.me, o.problem), (null, null, null));
      expect(s.cleared, isTrue);
      expect(await rememberedMe(), isNull);
    });

    test('a 401 from a home address that proved nothing does not end it: the sign-in would go to whoever is there', () async {
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('robin', 'root'));
      final s = _Holding(Api('http://192.168.1.5:8044', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'error': {'code': 'unauthenticated', 'message': 'Session ended'}}), 401))));
      final o = await openSession(s);
      expect((s.cleared, o.me?.username, o.connection?.unreachable), (false, 'robin', true));
    });

    test('a server that answers for another account ends it: nothing of this one goes there, and nothing is thrown away', () async {
      for (final known in [Me('alice', 'root'), Me('robin', 'root of before')]) {
        SharedPreferences.setMockInitialValues({'account': 'https://k.example.org|alice', 'camera-on': true});
        await rememberMe(known);
        final s = _Holding(Api('https://k.example.org', token: 't', client: ok));
        final o = await openSession(s);
        expect((o.api, o.me, o.problem, s.cleared), (null, null, null, true));
        expect(await rememberedMe(), isNull);
        final prefs = await SharedPreferences.getInstance();
        expect((prefs.getString('account'), prefs.getBool('camera-on')), ('https://k.example.org|alice', true), reason: 'there again when she signs in');
      }
      // From an address that proved nothing it is no answer: the sign-in would go to whoever is there.
      SharedPreferences.setMockInitialValues({});
      await rememberMe(Me('alice', 'root'));
      final s = _Holding(Api('http://192.168.1.5:8044', token: 't', client: ok));
      final o = await openSession(s);
      expect((s.cleared, o.me?.username, o.connection?.unreachable), (false, 'alice', true));
    });

    // Only the server itself ends a sign-in, with its own 401 (the owner, 2026-12-12): a slow network, a
    // Wi-Fi's sign-in page or something else at the address that says 401 leave it as it was.
    for (final (what, client) in [
      ('a network too slow to answer', MockClient((r) async => throw TimeoutException('slow'))),
      ('a Wi-Fi\'s page instead of the server', MockClient((r) async => http.Response('<html>Log in to the Wi-Fi</html>', 200))),
      ('a 401 from something else at the address', MockClient((r) async => http.Response('<html>401 Authorization Required</html>', 401))),
    ]) {
      test('$what keeps the sign-in and opens with what is remembered', () async {
        SharedPreferences.setMockInitialValues({});
        await rememberMe(Me('robin', 'root'));
        final s = _Holding(Api('https://k', token: 't', client: client));
        final o = await openSession(s);
        expect(s.cleared, isFalse, reason: 'the token stays');
        expect((o.me?.username, o.problem), ('robin', null));
        expect(o.connection!.unreachable, isTrue);
      });
    }

    test('something unreadable remembered counts as nothing', () async {
      SharedPreferences.setMockInitialValues({'me-remembered': 'not json'});
      expect(await rememberedMe(), isNull);
    });
  });

  // The owner, 2026-12-23: words at the top at every opening were a worry.
  testWidgets('while looking for new photos nothing is said on Home; the backup page has it in words', (tester) async {
    final m = BackupMonitor()..live = LiveBackup(looking: true, at: DateTime.now().millisecondsSinceEpoch);
    Future<void> show(bool always) async {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: always))));
      await tester.pump();
    }
    await show(false);
    expect(find.byType(Text), findsNothing);
    await show(true);
    expect(find.text('Looking for new photos'), findsOneWidget);
    expect(find.byType(CircularProgressIndicator), findsOneWidget);
  });

  // The owner, 2026-12-08: "I go on with it myself if I want to".
  testWidgets('after Stop nothing is said on Home; the backup page says how many are left', (tester) async {
    final m = BackupMonitor()
      ..enabled = true
      ..photoState = PhotoState(at: DateTime.now(), stopped: 'paused', left: 1400)
      ..last = (DateTime.now(), BackupResult()..stopped = 'paused'..left = 1400);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}))));
    expect(find.byType(Text), findsNothing);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: true))));
    expect(find.text('Stopped. 1,400 still to go.'), findsOneWidget);
  });

  // K1745: an album the phone would not list left the photos "not finished, it goes on by itself", which
  // it would not. Now that is said, and where to read which.
  testWidgets('albums the phone could not read are said, not "it goes on by itself"', (tester) async {
    final m = BackupMonitor()
      ..enabled = true
      ..photoState = PhotoState(at: DateTime.now(), stopped: 'unreadable')
      ..last = (DateTime.now(), BackupResult()..stopped = 'unreadable');
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}))));
    await tester.pump();
    expect(find.textContaining('could not be read on this phone'), findsOneWidget);
    expect(find.textContaining('goes on by itself'), findsNothing);
  });

  testWidgets('a folder that never finished is said, never "all backed up" (K1601)', (tester) async {
    final m = BackupMonitor()
      ..enabled = true
      ..photoState = PhotoState(at: DateTime.now())
      ..folders = 1
      ..foldersNever = 1;
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: true))));
    await tester.pump();
    expect(find.text('All backed up'), findsNothing);
    expect(find.text('1 folders not backed up yet'), findsOneWidget);
    // By its name when it is one, also when its last run was stopped before the end (K1702).
    m.foldersBehind = ['WhatsApp'];
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: true))));
    await tester.pump();
    expect(find.text('“WhatsApp” is not fully backed up yet'), findsOneWidget);
    m
      ..foldersNever = 0
      ..foldersBehind = const [];
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: true))));
    await tester.pump();
    expect(find.text('All backed up'), findsOneWidget);
  });

  testWidgets('while it looks, where and how far, on two lines with a bar that moves (K1701)', (tester) async {
    tester.view.physicalSize = const Size(360, 740);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    Future<void> show(LiveBackup l) async {
      final m = BackupMonitor()
        ..holdForLook = true
        ..live = l;
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupLine(monitor: m, onTap: () {}, always: true))));
      await tester.pump();
    }

    await show(LiveBackup(looking: true, inFolders: true, where: 'WhatsApp', step: 1, steps: 2, checked: 3120, expected: 7000, found: 45));
    expect(find.text('Looking for new photos'), findsNothing, reason: 'a folder is not photos');
    expect(find.text('Looking through WhatsApp'), findsOneWidget);
    expect(find.text('Folder 1 of 2 · 3,120 of about 7,000 files · 45 new'), findsOneWidget, reason: 'thousands apart, all of it in sight');
    expect(tester.getTopLeft(find.byKey(const ValueKey('looking-detail'))).dy, greaterThan(tester.getTopLeft(find.text('Looking through WhatsApp')).dy), reason: 'under it, not cut beside it');
    final detail = tester.renderObject<RenderParagraph>(find.byKey(const ValueKey('looking-detail')));
    expect(detail.didExceedMaxLines, false, reason: 'not cut at a phone\'s width');
    final bar = tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator));
    expect(bar.value, closeTo(3120 / 7000, 1e-9));

    // Never backed up: nothing to go by but the count, and the bar moves on its own.
    await show(LiveBackup(looking: true, inFolders: true, where: 'WhatsApp', step: 1, steps: 1, checked: 812));
    expect(find.text('812 files · 0 new'), findsOneWidget);
    expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, isNull);

    // Before the first folder is reached: folders, not photos (K1702).
    await show(LiveBackup(looking: true, inFolders: true));
    expect(find.text('Looking through folders'), findsOneWidget);

    await show(LiveBackup(looking: true, where: 'Camera', step: 2, steps: 5, checked: 900, expected: 3000, found: 12));
    expect(find.text('Looking through Camera (2 of 5)'), findsOneWidget);
    expect(find.text('900 of about 3,000 files · 12 new'), findsOneWidget);
  });

  // Last: it gives the phone's store a folder, which the tests before do not have.
  home('the space shows at once as it was, then as the server says', (tester) async {
    final dir = await tester.runAsync(() => Directory.systemTemp.createTemp('home-k1733'));
    await tester.runAsync(() async {
      await Offline.instance.load(dir);
      await Offline.instance.saveAnswer('home-storage', {
        'categories': [
          for (final c in ['images', 'videos', 'audio', 'documents', 'archives']) {'category': c, 'bytes': 1 << 20, 'files': c == 'images' ? 1000 : 1},
        ],
        'trash_bytes': 0,
        'free_bytes': 100 << 30,
        'total_bytes': 200 << 30,
      });
    });
    storageTakes = const Duration(seconds: 10);
    await show(tester);
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20))); // the phone's file reads, one after another
      await tester.pump();
    }
    expect(find.text('+997'), findsOneWidget, reason: 'last time\'s count, before the server answered');
    expect(seen.firstWhere((r) => r.url.path.endsWith('/me/storage')).url.queryParameters['summary'], '1');
    await tester.pump(const Duration(seconds: 11));
    await tester.pump();
    expect(find.text('+4318'), findsOneWidget, reason: 'the server\'s, once it came');
    await tester.runAsync(() => dir!.delete(recursive: true));
  });
}

class _Holding extends Session {
  _Holding(this.api);
  final Api? api;
  bool cleared = false;
  @override
  Future<Api?> restore() async => api;
  @override
  Future<void> clear() async => cleared = true;

  // K1733: the space came a second late. It is the quick summary that is asked for, and what it said last
  // time shows at once, while the server answers.
}
