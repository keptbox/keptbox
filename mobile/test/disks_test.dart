import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:ui' show Tristate;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart' show hopeless;
import 'package:keptbox/connection.dart';
import 'package:keptbox/disks.dart';
import 'package:keptbox/home_layout.dart';
import 'package:keptbox/screens/actions.dart' show pickFolder, pickFolderAt;
import 'package:keptbox/screens/files.dart' show FileTile, SortFirsts, SortOrder;
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/my_files.dart';
import 'package:keptbox/screens/sections.dart' show ExcludedFoldersScreen;
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show Glyph, Skeleton, formatSize;
import 'package:shared_preferences/shared_preferences.dart';

// Disks of their own in the app (ADR 0044, K1760, K1761): tabs in My files, a deck on Home, one disk in front.

Map<String, dynamic> dir(String id, String name, String parent) => {'id': id, 'name': name, 'kind': 'dir', 'size': 0, 'rev': 1, 'mtime': 1, 'parent_id': parent};
Map<String, dynamic> file(String id, String name, String parent) => {'id': id, 'name': name, 'kind': 'file', 'size': 2048, 'mime': 'video/x-matroska', 'rev': 1, 'mtime': 1, 'parent_id': parent};

void main() {
  setUpAll(() async {
    final loader = FontLoader('Instrument Sans');
    for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
      loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
    }
    await loader.load();
  });

  var withDisks = true;
  int? bigFound; // Big being listed: what it has found (K1777)
  var disksTake = Duration.zero;
  Completer<void>? bigSlow; // what Big holds comes when this is done
  late List<Uri> asked;
  var rootMore = <Map<String, dynamic>>[]; // more folders at the top of My files
  var refuses = false; // nothing can be changed, nor said of the room
  late List<http.Request> sent; // what was changed, with its body
  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        asked.add(r.url);
        if (r.method != 'GET') sent.add(r);
        final path = r.url.path;
        if (refuses && (r.method != 'GET' || path.endsWith('/me/storage'))) return http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'Something went wrong'}}), 500);
        if (path.endsWith('/me/excluded/media')) {
          final ids = r.method == 'PUT' ? ((jsonDecode(r.body) as Map)['folders'] as List).cast<String>() : <String>['big'];
          const names = {'big': 'Big', 'sub': 'Trips', 'mine': 'Mine'}, disk = {'big': 'big', 'sub': 'big'};
          return http.Response(jsonEncode({
            'items': [for (final id in ids) dir(id, names[id] ?? id, id == 'sub' ? 'big' : 'root')],
            'disks': {for (final id in ids) if (disk[id] != null) id: disk[id]},
          }), 200);
        }
        if (path.endsWith('/me/disks')) {
          await Future<void>.delayed(disksTake);
          return http.Response(jsonEncode({
            'items': withDisks
                ? [
                    {'node_id': 'big', 'name': 'Big', 'online': true, 'free': 2 << 40, 'total': 8 << 40, 'write': true, 'used': 0, 'backup': false, 'indexing': ?bigFound},
                    {'node_id': 'old', 'name': 'Archive', 'online': false, 'free': 0, 'total': 0, 'write': false, 'used': 0, 'owner': 'ayse', 'backup': false},
                  ]
                : [],
          }), 200);
        }
        if (path.endsWith('/nodes/sub/path')) return http.Response(jsonEncode({'items': [dir('root', '', ''), dir('big', 'Big', 'root'), dir('sub', 'Trips', 'big')]}), 200);
        if (path.endsWith('/nodes/in/path')) return http.Response(jsonEncode({'items': [dir('root', '', ''), dir('mine', 'Mine', 'root'), dir('in', 'Trips old', 'mine')]}), 200);
        if (path.endsWith('/search')) return http.Response(jsonEncode({'items': [dir('sub', 'Trips', 'big'), dir('in', 'Trips old', 'mine')], 'inside': []}), 200);
        if (path.endsWith('/nodes/big/children') && bigSlow != null) await bigSlow!.future;
        if (path.endsWith('/nodes/root/children')) return http.Response(jsonEncode({'items': [...rootMore, dir('big', 'Big', 'root'), dir('mine', 'Mine', 'root')], 'total': 2 + rootMore.length}), 200);
        if (path.endsWith('/nodes/big/children')) return http.Response(jsonEncode({'items': [file('f1', 'film.mkv', 'big'), dir('sub', 'Trips', 'big')], 'total': 2}), 200);
        if (path.endsWith('/nodes/sub/children')) return http.Response(jsonEncode({'items': [], 'total': 0}), 200);
        if (path.endsWith('/nodes/old/children')) return http.Response(jsonEncode({'items': [], 'total': 0}), 200);
        if (path.endsWith('/me/storage')) {
          final disk = r.url.queryParameters['disk'];
          return http.Response(jsonEncode({
            'categories': [
              {'category': 'videos', 'bytes': disk == 'big' ? 3 << 40 : 1 << 30, 'files': 9},
            ],
            'trash_bytes': disk == 'big' ? 4 << 30 : 1 << 29,
            'free_bytes': disk == 'big' ? 2 << 40 : 100 << 30,
            'total_bytes': disk == 'big' ? 8 << 40 : 200 << 30,
            'largest_files': [],
            'largest_folders': [],
          }), 200);
        }
        return http.Response('{"items":[]}', 200);
      }));

  setUp(() async {
    asked = [];
    sent = [];
    withDisks = true;
    disksTake = Duration.zero;
    bigFound = null;
    bigSlow = null;
    rootMore = [];
    refuses = false;
    Disks.instance
      ..inside = false
      ..reset();
    SharedPreferences.setMockInitialValues({});
    await HomeLayout.instance.load();
    BackupMonitor.instance
      ..holdForLook = true
      ..live = null;
  });
  tearDown(() {
    BackupMonitor.instance
      ..holdForLook = false
      ..unwatch();
    Disks.instance.reset();
  });

  App appOf(Api api) => App(api: api, me: Me('robin', 'root', 103 << 30), connection: Connection(api, remote: api.base), signOut: () async {});

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 10; i++) {
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> myFiles(WidgetTester tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    // In a tab's own navigator, as in the app: panels open on the one above it.
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Navigator(onGenerateRoute: (_) => MaterialPageRoute(builder: (_) => MyFilesTab(app: appOf(server())))),
    ));
    await settle(tester);
  }

  testWidgets('without disks, My files is as it was: no tabs', (tester) async {
    withDisks = false;
    await myFiles(tester);
    expect(find.byKey(const ValueKey('disk-tab-keptbox')), findsNothing);
    expect(find.text('Big'), findsOneWidget, reason: 'a folder like any other');
  });

  testWidgets('My files with disks: tabs, the top without the disks, a swipe to the next, the list (K1760)', (tester) async {
    await myFiles(tester);
    expect(find.byKey(const ValueKey('disk-tab-keptbox')), findsOneWidget);
    expect(find.byKey(const ValueKey('disk-tab-big')), findsOneWidget);
    expect(find.text('Mine'), findsOneWidget);
    expect(find.text('Big'), findsOneWidget, reason: 'the disk is a tab, not also a folder of the top');
    // A tab: that disk's files.
    await tester.tap(find.byKey(const ValueKey('disk-tab-big')));
    await settle(tester);
    expect(Disks.instance.current, 'big');
    expect(find.text('film.mkv'), findsOneWidget);
    expect((await SharedPreferences.getInstance()).getString('current-disk'), 'big', reason: 'kept for Home and the next start');
    // A slow swipe that stops before it lifts counts by how far it went, as on a real phone.
    await tester.timedDrag(find.text('film.mkv'), const Offset(200, 0), const Duration(seconds: 2));
    await settle(tester);
    expect(Disks.instance.current, isNull);
    await tester.tap(find.byKey(const ValueKey('disk-tab-big')));
    await settle(tester);
    // Swiped right: back to KeptBox's own.
    await tester.fling(find.text('film.mkv'), const Offset(300, 0), 1000);
    await settle(tester);
    expect(Disks.instance.current, isNull);
    expect(find.text('Mine'), findsOneWidget);
    // Swiped left twice: Big, then Archive; never past the last.
    await tester.fling(find.text('Mine'), const Offset(-300, 0), 1000);
    await settle(tester);
    await tester.fling(find.text('film.mkv'), const Offset(-300, 0), 1000);
    await settle(tester);
    expect(Disks.instance.current, 'old');
    // The arrow lists them all, with their room and what they are; a choice closes it.
    await tester.tap(find.byKey(const ValueKey('disk-list')));
    await tester.pumpAndSettle();
    expect(find.textContaining('free'), findsWidgets);
    expect(find.textContaining('Reads only'), findsOneWidget);
    expect(find.textContaining('ayse'), findsOneWidget);
    expect(find.descendant(of: find.byKey(const ValueKey('disk-row-keptbox')), matching: find.text('${formatSize(100 << 30)} free')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('disk-row-keptbox')));
    await tester.pumpAndSettle();
    expect(Disks.instance.current, isNull);
    expect(find.byKey(const ValueKey('disk-row-keptbox')), findsNothing);
    // The panel went, not the page under it.
    expect(find.byKey(const ValueKey('disk-tab-keptbox')), findsOneWidget);
    expect(find.text('Mine'), findsOneWidget);
  });

  group('disks among the folders of My files (ADR 0137)', () {
    Future<void> more(WidgetTester tester) async {
      await tester.tap(find.byKey(const ValueKey('folder-more')));
      await tester.pumpAndSettle();
    }

    Finder mark(String name) => find.descendant(of: find.ancestor(of: find.text(name), matching: find.byType(FileTile)), matching: find.byKey(const ValueKey('disk-mark')));

    testWidgets('chosen from the ⋮ of My files, kept, and taken back there', (tester) async {
      SharedPreferences.setMockInitialValues({'files-grid': false});
      await myFiles(tester);
      expect(find.byKey(const ValueKey('disk-tab-big')), findsOneWidget, reason: 'tabs until something else is chosen');
      await more(tester);
      await tester.tap(find.text('Show disks in My files'));
      await settle(tester);
      expect(find.byKey(const ValueKey('disk-tab-big')), findsNothing);
      expect(find.text('Big'), findsOneWidget);
      expect(find.text('Archive'), findsOneWidget, reason: 'another\'s disk too, though it is no folder of mine');
      expect(find.text('Mine'), findsOneWidget);
      expect(mark('Big'), findsOneWidget);
      expect(mark('Archive'), findsOneWidget);
      expect(mark('Mine'), findsNothing);
      expect(find.text('${formatSize(2 << 40)} free'), findsOneWidget);
      expect(find.text('Not connected'), findsOneWidget);
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getBool('disks-inside'), isTrue);
      Disks.instance.inside = false;
      Disks.instance.loadLook(prefs); // the next start
      expect(Disks.instance.inside, isTrue);
      await more(tester);
      await tester.tap(find.text('Show disks in My files'));
      await settle(tester);
      expect(find.byKey(const ValueKey('disk-tab-big')), findsOneWidget);
      expect(find.byKey(const ValueKey('disk-mark')), findsNothing);
    });

    testWidgets('above the other folders, until chosen otherwise where the order is', (tester) async {
      Disks.instance.inside = true;
      SortFirsts.instance = SortFirsts();
      SortOrder.instance = SortOrder();
      addTearDown(() {
        SortFirsts.instance = SortFirsts();
        SortOrder.instance = SortOrder();
      });
      SharedPreferences.setMockInitialValues({'files-grid': false, 'files-first': ['folders'], 'files-sort': 'name', 'files-sort-down': false}); // chosen before there was this
      rootMore = [dir('aa', 'Aa', 'root')];
      await myFiles(tester);
      double at(String name) => tester.getTopLeft(find.text(name)).dy;
      List<String> order() => ['Aa', 'Archive', 'Big', 'Mine']..sort((a, b) => at(a).compareTo(at(b)));
      expect(order(), ['Archive', 'Big', 'Aa', 'Mine']);
      Future<void> turn() async {
        await tester.tap(find.byTooltip('Sort by'));
        await tester.pumpAndSettle();
        await tester.tap(find.text('Disks'));
        await tester.pumpAndSettle();
        await tester.tapAt(const Offset(200, 20));
        await tester.pumpAndSettle();
      }

      await turn();
      expect(order(), ['Aa', 'Archive', 'Big', 'Mine']);
      final again = SortFirsts();
      await again.load(); // the next start
      expect((again.disks, again.folders), (false, true));
      await turn();
      expect(order(), ['Archive', 'Big', 'Aa', 'Mine']);
      Disks.instance.setInside(false);
      await settle(tester);
      await tester.tap(find.byTooltip('Sort by'));
      await tester.pumpAndSettle();
      expect(find.text('Show first'), findsOneWidget);
      expect(find.text('Disks'), findsNothing, reason: 'none there to be first');
    });

    testWidgets('opened as a folder, with the way back above it', (tester) async {
      Disks.instance.inside = true;
      await myFiles(tester);
      await tester.tap(find.text('Big').first);
      await settle(tester);
      expect(find.text('film.mkv'), findsOneWidget);
      expect(find.byKey(const ValueKey('folder-disk')), findsNothing, reason: 'the path says it');
      expect(find.text('My files'), findsOneWidget);
      await tester.tap(find.text('My files'));
      await settle(tester);
      expect(find.text('Mine'), findsOneWidget);
    });

    testWidgets('never chosen, renamed, moved or deleted: held, it opens its menu, and Select all passes it over', (tester) async {
      Disks.instance.inside = true;
      SharedPreferences.setMockInitialValues({'files-grid': false});
      rootMore = [dir('second', 'Second', 'root')];
      await myFiles(tester);
      await tester.longPress(find.text('Big'));
      await tester.pumpAndSettle();
      expect(find.text('Offline'), findsOneWidget, reason: 'the menu is open');
      for (final no in ['Rename', 'Move to…', 'Move to trash', 'Compress', 'Copy to…']) {
        expect(find.text(no), findsNothing, reason: no);
      }
      await tester.tapAt(const Offset(200, 20));
      await tester.pumpAndSettle();
      await tester.longPress(find.text('Mine'));
      await settle(tester);
      expect(find.text('1 selected'), findsOneWidget);
      await tester.tap(find.text('Big'));
      await settle(tester);
      expect(find.text('1 selected'), findsOneWidget);
      await tester.tap(find.byTooltip('Select all'));
      await settle(tester);
      expect(find.text('2 selected'), findsOneWidget);
      expect(find.byTooltip('Deselect all'), findsOneWidget, reason: 'all there is to choose');
      await tester.tap(find.byTooltip('Deselect all'));
      await settle(tester);
      // From one held to another held: those between, and the disks among them not.
      await tester.longPress(find.text('Mine'));
      await settle(tester);
      await tester.longPress(find.text('Second'));
      await settle(tester);
      expect(find.text('2 selected'), findsOneWidget);
      expect(sent, isEmpty);
    });
  });

  testWidgets('a folder of a disk says which disk it is on', (tester) async {
    await myFiles(tester);
    await tester.tap(find.byKey(const ValueKey('disk-tab-big')));
    await settle(tester);
    await tester.tap(find.text('Trips'));
    await settle(tester);
    expect(find.byKey(const ValueKey('folder-disk')), findsOneWidget);
    expect(find.text('Big'), findsWidgets);
  });

  testWidgets('Home: the deck fans out, the disk chosen goes in front and its own parts follow (K1761)', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: appOf(server()), openTab: (_) {})));
    await settle(tester);
    expect(find.byKey(const ValueKey('disk-deck')), findsOneWidget);
    expect(find.textContaining('1 of 3'), findsOneWidget);
    // The line at the top says that there are more, with its arrow: no stripes under the space (the owner, 2026-12-24).
    final stripes = find.descendant(of: find.byKey(const ValueKey('disk-deck')), matching: find.byWidgetPredicate((w) => w is Container && w.constraints?.maxHeight == 3 && w.child == null));
    expect(stripes, findsNothing);
    // A slow pull counts by how far it went; pushed back up slowly, it closes.
    await tester.timedDrag(find.byKey(const ValueKey('disk-card-keptbox')), const Offset(0, 120), const Duration(seconds: 2));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('disk-deck-open')), findsOneWidget);
    await tester.timedDrag(find.byKey(const ValueKey('disk-deck-open')), const Offset(0, -120), const Duration(seconds: 2));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('disk-deck')), findsOneWidget);
    // Pulled down on the card: all of them, each a card to choose.
    await tester.fling(find.byKey(const ValueKey('disk-card-keptbox')), const Offset(0, 200), 800);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('disk-deck-open')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('disk-card-big')));
    await settle(tester);
    expect(find.byKey(const ValueKey('disk-deck')), findsOneWidget);
    expect(Disks.instance.current, 'big');
    expect(asked.any((u) => u.queryParameters['disk'] == 'big'), isTrue, reason: 'the disk\'s own summary is asked');
    // The trash is the disk's own: its size, not KeptBox's.
    expect(find.text(formatSize(4 << 30)), findsOneWidget);
    expect(find.text(formatSize(1 << 29)), findsNothing);
    expect(find.textContaining('Big'), findsWidgets);
    // A tap opens it too; pushed up, it closes with the same one in front.
    await tester.tap(find.byKey(const ValueKey('disk-card-big')));
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('disk-deck-open')), findsOneWidget);
    await tester.fling(find.byKey(const ValueKey('disk-deck-open')), const Offset(0, -200), 800);
    await tester.pumpAndSettle();
    expect(find.byKey(const ValueKey('disk-deck')), findsOneWidget);
    expect(Disks.instance.current, 'big');
    BackupMonitor.instance.unwatch(); // Home's watch on the backup ends with the test
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('Home without disks keeps its one space card', (tester) async {
    withDisks = false;
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: appOf(server()), openTab: (_) {})));
    await settle(tester);
    expect(find.byKey(const ValueKey('disk-deck')), findsNothing);
    expect(find.textContaining('free of'), findsOneWidget);
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });

  test('a backup run waits for a disk that is away, or full for this person, as for a full disk (K1763)', () {
    expect(hopeless(ApiError(409, 'disk_away', 'this disk is not connected now')), isTrue);
    expect(hopeless(ApiError(507, 'disk_limit', 'this would go past your limit on this disk')), isTrue);
    expect(hopeless(ApiError(409, 'conflict', 'exists')), isFalse);
  });

  testWidgets('Home does not show one disk and then two: nothing is guessed before the disks are known', (tester) async {
    disksTake = const Duration(seconds: 2);
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: appOf(server()), openTab: (_) {})));
    await tester.pump(const Duration(milliseconds: 500));
    expect(find.textContaining('free of'), findsNothing, reason: 'not the one disk\'s look while the disks are asked');
    expect(find.byKey(const ValueKey('disk-deck')), findsNothing);
    await tester.pump(const Duration(seconds: 2));
    await settle(tester);
    expect(find.byKey(const ValueKey('disk-deck')), findsOneWidget);
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('each person leaves a disk out of Photos, or shows it, in Excluded folders (the owner)', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: ExcludedFoldersScreen(app: appOf(server()), type: 'media', title: 'Photos')));
    await settle(tester);
    // Their own disk, left out (as a new disk is): off, and not also a folder in the list below.
    final big = find.byKey(const ValueKey('disk-photos-big'));
    expect(tester.widget<Switch>(big).value, isFalse);
    expect(find.text('Big'), findsOneWidget);
    await tester.tap(big);
    await settle(tester);
    final put = sent.where((r) => r.url.path.endsWith('/me/excluded/media')).last;
    expect((jsonDecode(put.body) as Map)['folders'], isEmpty, reason: 'shown again: no longer left out');
    expect(tester.widget<Switch>(big).value, isTrue);
    // Another's disk they read: switched as a shared folder is.
    await tester.tap(find.byKey(const ValueKey('disk-photos-old')));
    await settle(tester);
    expect(sent.any((r) => r.url.path.endsWith('/shared/old/in-photos')), isTrue);
  });

  testWidgets('a disk\'s switch that the server could not keep goes back', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: ExcludedFoldersScreen(app: appOf(server()), type: 'media', title: 'Photos')));
    await settle(tester);
    refuses = true;
    for (final id in ['disk-photos-big', 'disk-photos-old']) {
      final one = find.byKey(ValueKey(id)), before = tester.widget<Switch>(one).value;
      await tester.tap(one);
      await settle(tester);
      expect(tester.widget<Switch>(one).value, before, reason: '$id says what is on the server');
      expect(find.text('Something went wrong'), findsOneWidget);
      await tester.pump(const Duration(seconds: 10));
    }
  });

  testWidgets('Home\'s deck waits for no disk whose room the server cannot say', (tester) async {
    refuses = true;
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: appOf(server()), openTab: (_) {})));
    await settle(tester);
    final deck = find.byKey(const ValueKey('disk-deck'));
    expect(deck, findsOneWidget);
    expect(find.descendant(of: deck, matching: find.byType(Skeleton)), findsNothing, reason: 'it turned for ever');
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('a folder inside a disk is left out from that disk\'s own card, the picker opening in the disk (the owner, 2026-11-24)', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: ExcludedFoldersScreen(app: appOf(server()), type: 'media', title: 'Photos')));
    await settle(tester);
    final card = find.byKey(const ValueKey('excluded-disk-big'));
    // Left out whole: said so, and nothing to choose inside it.
    expect(find.descendant(of: card, matching: find.textContaining('None of this disk')), findsOneWidget);
    expect(find.descendant(of: card, matching: find.text('Exclude a folder on this disk')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('disk-photos-big')));
    await settle(tester);
    await tester.tap(find.descendant(of: card, matching: find.text('Exclude a folder on this disk')));
    await settle(tester);
    expect(find.text('Trips'), findsOneWidget, reason: 'the picker opens in the disk, not in My files');
    expect(find.text('Mine'), findsNothing);
    await tester.tap(find.text('Trips'));
    await settle(tester);
    await tester.tap(find.text('Exclude this folder'));
    await settle(tester);
    expect((jsonDecode(sent.last.body) as Map)['folders'], ['sub']);
    expect(find.descendant(of: card, matching: find.byKey(const ValueKey('excluded-sub'))), findsOneWidget, reason: 'under its disk');
    expect(find.descendant(of: find.byKey(const ValueKey('excluded-disk-kept')), matching: find.byKey(const ValueKey('excluded-sub'))), findsNothing);
    // A folder of KeptBox's own goes on KeptBox's card.
    await tester.tap(find.descendant(of: find.byKey(const ValueKey('excluded-disk-kept')), matching: find.text('Exclude a folder')));
    await settle(tester);
    await tester.tap(find.text('Mine'));
    await settle(tester);
    await tester.tap(find.text('Exclude this folder'));
    await settle(tester);
    expect(find.descendant(of: find.byKey(const ValueKey('excluded-disk-kept')), matching: find.byKey(const ValueKey('excluded-mine'))), findsOneWidget);
  });

  testWidgets('a disk being listed says how many it has found, and asks again until it is done (K1777)', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    Disks.every = const Duration(milliseconds: 200);
    addTearDown(() => Disks.every = const Duration(seconds: 4));
    bigFound = 12345;
    final api = server();
    await tester.runAsync(() async {
      await Disks.instance.load(api);
      await Disks.instance.choose('big');
    });
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: appOf(api), openTab: (_) {})));
    await settle(tester);
    expect(find.text('Listing its files · 12,345 found'), findsOneWidget);
    bigFound = 20000;
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 400)));
    await settle(tester);
    expect(find.text('Listing its files · 20,000 found'), findsOneWidget, reason: 'asked again while it goes on');
    bigFound = null;
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 400)));
    await settle(tester);
    expect(find.textContaining('Listing its files'), findsNothing, reason: 'done: nothing said');
    final before = asked.where((u) => u.path.endsWith('/me/disks')).length;
    await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 500)));
    expect(asked.where((u) => u.path.endsWith('/me/disks')).length, before, reason: 'not asked again once done');
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });
  // Moving something: the disks first, with a disk's icon and their room, before the folders even when a
  // folder's name comes first; one away or only looked at cannot be chosen (the owner, 2026-12-06).
  testWidgets('the folder picker has the disks first, with a disk\'s icon, and closed when they cannot take it', (tester) async {
    tester.view.physicalSize = const Size(393, 852);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    rootMore = [dir('aard', 'Aardvark', 'root')];
    final api = server();
    await tester.runAsync(() => Disks.instance.load(api));
    String? chosen = 'none';
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Builder(builder: (context) => TextButton(onPressed: () async => chosen = await pickFolder(context, appOf(api), title: 'Move to…', action: 'Move here'), child: const Text('open'))),
    ));
    await tester.tap(find.text('open'));
    await settle(tester);
    final big = find.byKey(const ValueKey('disk-big')), old = find.byKey(const ValueKey('disk-old'));
    expect(big, findsOneWidget);
    expect(old, findsOneWidget, reason: "someone else's disk this person reaches is there too");
    expect(find.descendant(of: big, matching: find.byIcon(LucideIcons.hardDrive)), findsOneWidget);
    expect(find.descendant(of: big, matching: find.text('${formatSize(2 << 40)} free')), findsOneWidget);
    expect(find.descendant(of: old, matching: find.text('Not connected')), findsOneWidget);
    expect(find.text('Big'), findsOneWidget, reason: 'the disk once, not also among the folders');
    final aard = tester.getTopLeft(find.text('Aardvark')).dy;
    expect(tester.getTopLeft(big).dy, lessThan(aard));
    expect(tester.getTopLeft(old).dy, lessThan(aard));
    await tester.tap(old);
    await settle(tester);
    expect(find.text('Aardvark'), findsOneWidget, reason: 'a disk away is not opened');
    await tester.tap(big);
    await settle(tester);
    expect(find.text('Trips'), findsOneWidget, reason: 'into the disk');
    await tester.tap(find.text('Move here'));
    await settle(tester);
    expect(chosen, 'big');
  });

  // The owner, 2026-12-23: disks above, folders below looked as if the folders were on that disk, and one got lost.
  group('the folder picker', () {
    Object? chosen;
    Future<void> open(WidgetTester tester, {Set<String> skip = const {}, bool at = false}) async {
      tester.view.physicalSize = const Size(393, 852);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      chosen = 'none';
      final api = server();
      await tester.runAsync(() => Disks.instance.load(api));
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Builder(
          builder: (context) => TextButton(
            onPressed: () async => chosen = at ? await pickFolderAt(context, appOf(api), title: 'Move to…', action: 'Move here') : await pickFolder(context, appOf(api), title: 'Move to…', action: 'Move here', skip: skip),
            child: const Text('open'),
          ),
        ),
      ));
      await tester.tap(find.text('open'));
      await settle(tester);
    }

    bool on(WidgetTester tester, String key) => tester.getSemantics(find.byKey(ValueKey(key))).flagsCollection.isSelected == Tristate.isTrue;
    Future<void> tap(WidgetTester tester, Finder what) async {
      await tester.tap(what);
      await settle(tester);
    }

    testWidgets('My files and each disk are places side by side, and the list is of the one chosen', (tester) async {
      final semantics = tester.ensureSemantics();
      await open(tester);
      expect(on(tester, 'place-mine'), isTrue);
      expect(on(tester, 'disk-big'), isFalse);
      expect(find.descendant(of: find.byKey(const ValueKey('place-mine')), matching: find.text('${formatSize(100 << 30)} free')), findsOneWidget, reason: 'how much goes in there too (the owner, 2026-12-24)');
      expect(tester.getTopLeft(find.byKey(const ValueKey('place-mine'))).dy, tester.getTopLeft(find.byKey(const ValueKey('disk-big'))).dy);
      expect(find.text('Mine'), findsOneWidget);
      await tap(tester, find.byKey(const ValueKey('disk-big')));
      expect(on(tester, 'disk-big'), isTrue);
      expect(on(tester, 'place-mine'), isFalse);
      expect(find.text('Mine'), findsNothing);
      expect(find.text('Trips'), findsOneWidget);
      await tap(tester, find.byKey(const ValueKey('place-mine')));
      expect(find.text('Mine'), findsOneWidget);
      expect(find.text('Trips'), findsNothing);
      semantics.dispose();
    });

    testWidgets('folders look as everywhere else, and the path leads back up', (tester) async {
      await open(tester);
      await tap(tester, find.byKey(const ValueKey('disk-big')));
      expect(find.byType(Glyph), findsOneWidget);
      await tap(tester, find.text('Trips'));
      expect(find.text('No folders here'), findsOneWidget);
      await tap(tester, find.byKey(const ValueKey('trail-0')));
      expect(find.byType(Glyph), findsOneWidget, reason: 'back in Big');
      await tap(tester, find.text('Trips'));
      await tap(tester, find.text('Move here'));
      expect(chosen, 'sub');
    });

    testWidgets('the phone\'s back goes up, then to My files, then out', (tester) async {
      await open(tester);
      await tap(tester, find.byKey(const ValueKey('disk-big')));
      await tap(tester, find.text('Trips'));
      Future<void> back() async {
        await tester.binding.handlePopRoute();
        await settle(tester);
      }
      await back();
      expect(find.byType(Glyph), findsOneWidget);
      await back();
      expect(find.text('Mine'), findsOneWidget);
      await back();
      expect(find.text('Move here'), findsNothing);
      expect(chosen, isNull);
    });

    testWidgets('a folder is found by name wherever it is, with its place under it, and opened there', (tester) async {
      await open(tester);
      await tester.enterText(find.byType(TextField), 'tri');
      await tester.pump(const Duration(milliseconds: 400));
      await settle(tester);
      final search = asked.lastWhere((u) => u.path.endsWith('/search'));
      expect(search.queryParameters, containsPair('type', 'folders'));
      expect(find.text('Mine'), findsNothing, reason: 'only what was found, and where it is is said below it');
      expect(find.text('Big'), findsNWidgets(2), reason: 'the place, and where the found folder is');
      expect(find.text('My files › Mine'), findsOneWidget);
      await tap(tester, find.text('Trips'));
      expect(find.byKey(const ValueKey('trail-0')), findsOneWidget);
      await tap(tester, find.text('Move here'));
      expect(chosen, 'sub');
    });

    testWidgets('what is being moved is not found inside itself', (tester) async {
      await open(tester, skip: {'mine'});
      await tester.enterText(find.byType(TextField), 'tri');
      await tester.pump(const Duration(milliseconds: 400));
      await settle(tester);
      expect(find.text('Trips'), findsOneWidget);
      expect(find.text('Trips old'), findsNothing);
    });

    testWidgets('a path is asked for: only disks inside My files, and the disk is part of it', (tester) async {
      await open(tester, at: true);
      expect(find.byKey(const ValueKey('disk-old')), findsNothing);
      await tap(tester, find.byKey(const ValueKey('disk-big')));
      await tap(tester, find.text('Trips'));
      await tap(tester, find.text('Move here'));
      expect(chosen, ('sub', 'Big/Trips'));
    });

    testWidgets('a slow answer of a place left meanwhile does not show in the next', (tester) async {
      await open(tester);
      bigSlow = Completer();
      await tester.tap(find.byKey(const ValueKey('disk-big')));
      await tester.pump(const Duration(milliseconds: 100));
      await tap(tester, find.byKey(const ValueKey('place-mine')));
      bigSlow!.complete();
      await settle(tester);
      expect(find.text('Mine'), findsOneWidget);
      expect(find.text('Trips'), findsNothing);
    });
  });
}
