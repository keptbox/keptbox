import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:intl/date_symbol_data_local.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_log.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:keptbox/phone_folders.dart';
import 'package:keptbox/photo_layout.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/photo_layout.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:workmanager/workmanager.dart' show Workmanager;
// ignore: depend_on_referenced_packages
import 'package:workmanager_platform_interface/workmanager_platform_interface.dart';

// The Backup page as cards (K7601, the owner's choice from four drawings): each thing that is backed up says how it
// goes and opens its own page; its settings are there, in the same order everywhere, and nowhere else.

/// Android's scheduler, which a test has not.
class _Scheduler extends WorkmanagerPlatform {
  @override
  Future<void> initialize(Function callbackDispatcher, {bool isInDebugMode = false}) async {}
  @override
  Future<void> cancelByUniqueName(String uniqueName) async {}
}

void main() {
  const signal = 'content://com.android.externalstorage.documents/tree/primary%3ADownload%2FSignal';
const top1 = 'content://com.android.externalstorage.documents/tree/primary%3APapers';

  // The phone around the app: no access to its photos, and nothing else to say.
  setUp(() {
    Workmanager(); // the first one puts its own in place
    WorkmanagerPlatform.instance = _Scheduler();
    final phone = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    phone.setMockMethodCallHandler(const MethodChannel('com.fluttercandies/photo_manager'), (c) async => c.method == 'requestPermissionExtend' ? 2 : null);
    phone.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async => null);
  });

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  Future<void> page(WidgetTester tester, Map<String, Object> saved, {Size size = const Size(390, 1500), Future<http.Response> Function(http.Request)? answer}) async {
    tester.view
      ..physicalSize = size
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues(saved);
    final api = Api('https://k', token: 't', client: MockClient(answer ?? (r) async => http.Response('{"items":[]}', 200)));
    final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(key: UniqueKey(), theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
    await settle(tester);
  }

  Future<void> end(WidgetTester tester) async {
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
  }

  String through() => jsonEncode({'at': DateTime.now().millisecondsSinceEpoch, 'left': 0, 'failed': 0, 'stopped': null});
  Finder card(String uri) => find.byKey(ValueKey('card-$uri'));
  Finder inCard(String uri, Finder what) => find.descendant(of: card(uri), matching: what);
  SourceCard of(WidgetTester tester, String uri) => tester.widget<SourceCard>(card(uri));
  List<String> facts(WidgetTester tester, String uri) => [for (final f in of(tester, uri).facts) f.$2];

  testWidgets('allowed after all: the photos go at once, and the page no longer asks for the access it has', (tester) async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
    messenger.setMockMethodCallHandler(net, (c) async => ['wifi']);
    addTearDown(() => messenger.setMockMethodCallHandler(net, null));
    messenger.setMockMethodCallHandler(const MethodChannel('com.fluttercandies/photo_manager'), (c) async => switch (c.method) { 'requestPermissionExtend' => 3, 'getAssetPathList' => {'data': []}, _ => null });
    messenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async => c.method == 'canReadPhotos' ? true : null);
    final stopped = {'at': DateTime.now().millisecondsSinceEpoch, 'left': 0, 'failed': 0, 'stopped': 'permission'};
    await page(tester, {enabledKey: true, albumsKey: <String>['cam'], 'camera-photo-state': jsonEncode(stopped)});
    await settle(tester);
    expect((await loadPhotoState())?.stopped, isNot('permission'));
    expect(find.text('Allow access to photos in the phone settings.'), findsNothing);
    unawaited(BackupMonitor.instance.end());
    await settle(tester);
    await end(tester);
  });

  testWidgets('a card for each thing: when it goes, over what, and whether it is through', (tester) async {
    await page(tester, {
      enabledKey: true,
      albumsKey: ['cam'],
      'camera-photo-state': through(),
      'camera-folders': [
        jsonEncode(WatchedFolder(signal, 'Signal', timing: const BackupTiming(mode: 'days', minute: 180), lastRun: DateTime.now())),
        jsonEncode(WatchedFolder('content://b', 'Documents', wifiOnly: false, chargerOnly: true)),
        jsonEncode(WatchedFolder('content://c', 'Old', paused: true, lastRun: DateTime.now())),
        jsonEncode(WatchedFolder(top1, 'Papers', lastRun: DateTime.now())),
      ],
    });
    expect(facts(tester, 'photos'), ['At once', 'Wi-Fi only']);
    expect(inCard('photos', find.byIcon(LucideIcons.circleCheck)), findsOneWidget);
    expect(facts(tester, signal), ['Every day · 03:00', 'Wi-Fi only']);
    expect(of(tester, signal).subtitle, 'Download/Signal');
    expect(inCard(signal, find.byIcon(LucideIcons.circleCheck)), findsOneWidget);
    expect(of(tester, top1).subtitle, startsWith('Last backup'), reason: 'its place is its name: not said twice');
    // Never a tick on what did not go to the end, and it says so instead of its place.
    expect(facts(tester, 'content://b'), ['Every day', 'While charging', 'Wi-Fi and mobile data']);
    expect(of(tester, 'content://b').subtitle, 'Not backed up yet');
    expect(inCard('content://b', find.byIcon(LucideIcons.circleCheck)), findsNothing);
    expect(facts(tester, 'content://c'), isEmpty);
    expect(of(tester, 'content://c').subtitle, 'Off');
    expect(inCard('content://c', find.byIcon(LucideIcons.circleCheck)), findsNothing);
    // The cards first, then what is for all of them. No photo setting lies among these.
    double top(Finder f) => tester.getTopLeft(f).dy;
    expect(top(find.text('Add a folder')), greaterThan(top(card('content://c'))));
    expect(top(find.text('For all of them')), greaterThan(top(find.text('Add a folder'))));
    expect(top(find.byKey(const ValueKey('data-limit'))), greaterThan(top(find.text('For all of them'))));
    // "Back up everything now" right under the folders (the owner, 2026-12-13).
    expect(top(find.byKey(const ValueKey('all-now'))), inExclusiveRange(top(find.text('Add a folder')), top(find.text('For all of them'))));
    expect(find.text('Also on mobile data'), findsNothing);
    expect(find.text('Include videos'), findsNothing);
    expect(find.text('Recently sent'), findsNothing, reason: 'nothing was sent yet');
    await end(tester);
  });

  // Issues #6, #7 and #8: photos off, a folder going into the vault, and the ring turned on the photos' card, the folder's said
  // that it had stopped, and "0 B sent" stood over it all the time.
  testWidgets('a folder on its way: the ring and how far on its own card, nothing on the photos that are off', (tester) async {
    final monitor = BackupMonitor.instance;
    monitor.holdForLook = true;
    addTearDown(() {
      monitor
        ..holdForLook = false
        ..live = null;
    });
    await page(tester, {
      'camera-folders': [
        jsonEncode(WatchedFolder(signal, 'Backups', toVault: true, unfinished: true, goesOn: true)),
        jsonEncode(WatchedFolder('content://b', 'Documents', lastRun: DateTime.now(), unfinished: true, goesOn: true)),
        jsonEncode(WatchedFolder('content://c', 'Old', lastRun: DateTime.now(), unfinished: true)),
      ],
    });
    final ring = find.byType(CircularProgressIndicator);
    Future<void> goes(LiveBackup l) async {
      monitor
        ..live = l
        // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
        ..notifyListeners();
      await tester.pump();
    }

    await goes(LiveBackup(total: 1451, done: 687, sent: 687, inFolders: true, where: 'Backups', bytes: 700 << 20, bytesTotal: 1500 << 20, bytesDone: 700 << 20, files: [LiveFile('vault|x|a@1:1', '', 471 << 20, sent: 20 << 20)]));
    expect(inCard('photos', ring), findsNothing);
    expect(of(tester, 'photos').subtitle, 'Off');
    expect(inCard(signal, ring), findsOneWidget);
    expect(of(tester, signal).subtitle, 'Backing up 687 of 1,451');
    expect((of(tester, 'content://b').subtitle, of(tester, 'content://c').subtitle), ('Waiting for its turn', 'Stopped before it was through'));
    expect(tester.widget<Text>(find.byKey(const ValueKey('run-size'))).data, '720 MB / 1.5 GB');
    expect(find.text('Into the vault'), findsOneWidget, reason: 'which file it is, is said nowhere');
    // Before it is known what goes, or where: the photos are off all the same.
    await goes(LiveBackup(looking: true));
    expect(inCard('photos', ring), findsNothing);
    await goes(LiveBackup(looking: true, inFolders: true, where: 'Backups', checked: 10, expected: 100));
    expect(of(tester, signal).subtitle, 'Looking through Backups');
    monitor.live = null;
    await end(tester);
  });

  testWidgets('what waits for the vault to be opened says so, and has no tick', (tester) async {
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal', toVault: true, forOpen: true, lastRun: DateTime.now().subtract(const Duration(days: 3))))]});
    expect(of(tester, signal).subtitle, 'Last backup 3 days ago · Waiting until you open the vault');
    expect(inCard(signal, find.byIcon(LucideIcons.circleCheck)), findsNothing);
    await end(tester);
  });

  testWidgets('what was sent last is at the foot of the page, with nothing to open first', (tester) async {
    await page(tester, {
      enabledKey: true,
      albumsKey: ['cam'],
      'camera-photo-state': through(),
      'camera-recent': [for (var i = 0; i < 3; i++) jsonEncode(SentFile('IMG_$i.jpg', 1 << 20, DateTime.now().millisecondsSinceEpoch, node: 'n$i'))],
    });
    double top(Finder f) => tester.getTopLeft(f).dy;
    expect(top(find.text('Recently sent')), greaterThan(top(find.text('Speed and notifications'))));
    for (var i = 0; i < 3; i++) {
      expect(find.descendant(of: find.byKey(const ValueKey('recently-sent')), matching: find.text('IMG_$i.jpg')), findsOneWidget);
    }
    await end(tester);
  });

  testWidgets('photos that did not all go have no tick, whatever stopped them', (tester) async {
    final now = DateTime.now().millisecondsSinceEpoch;
    for (final state in [
      {'at': now, 'left': 3, 'failed': 0, 'stopped': null},
      {'at': now, 'left': 0, 'failed': 2, 'stopped': null},
      {'at': now, 'left': 0, 'failed': 0, 'stopped': 'permission'},
      null,
    ]) {
      await page(tester, {enabledKey: true, albumsKey: ['cam'], if (state != null) 'camera-photo-state': jsonEncode(state)});
      expect(inCard('photos', find.byIcon(LucideIcons.circleCheck)), findsNothing, reason: '$state');
    }
    await page(tester, {enabledKey: true, albumsKey: <String>[], 'camera-photo-state': through()});
    expect(inCard('photos', find.byIcon(LucideIcons.circleCheck)), findsNothing, reason: 'no album chosen');
    expect(of(tester, 'photos').subtitle, 'No album chosen, so nothing goes');
    await end(tester);
  });

  testWidgets('the photos\' page: mobile data is there, and turning it on brings the videos\' switch under it', (tester) async {
    await page(tester, {enabledKey: true, albumsKey: ['cam'], 'camera-photo-state': through()});
    await tester.tap(card('photos'));
    await tester.pumpAndSettle();
    double top(String s) => tester.getTopLeft(find.text(s)).dy;
    expect([top('What'), top('When'), top('Connection')], [for (final x in [top('What'), top('When'), top('Connection')]..sort()) x]);
    expect(find.byKey(const ValueKey('videos-on-data')), findsNothing);
    await tester.tap(find.byKey(const ValueKey('photos-on-data')));
    await settle(tester);
    expect(find.byKey(const ValueKey('videos-on-data')), findsOneWidget);
    expect(top('Videos on mobile data too'), greaterThan(top('Also on mobile data')));
    await tester.tap(find.byKey(const ValueKey('videos-on-data')));
    await settle(tester);
    var rules = (await tester.runAsync(loadRules))!;
    expect([rules.photosOnData, rules.videosOnData], [true, true]);
    // Off takes the videos with it: nothing goes over mobile data that no switch on the page shows.
    await tester.tap(find.byKey(const ValueKey('photos-on-data')));
    await settle(tester);
    rules = (await tester.runAsync(loadRules))!;
    expect([rules.photosOnData, rules.videosOnData], [false, false]);
    expect(find.byKey(const ValueKey('videos-on-data')), findsNothing);
    // The card behind it says what was chosen.
    await tester.tap(find.byKey(const ValueKey('photos-on-data')));
    await settle(tester);
    await tester.tap(find.byIcon(LucideIcons.chevronLeft).last);
    await tester.pumpAndSettle();
    expect(facts(tester, 'photos'), ['At once', 'Wi-Fi and mobile data']);
    await end(tester);
  });

  testWidgets('videos alone over mobile data, as could be chosen before, stay in sight', (tester) async {
    await page(tester, {enabledKey: true, albumsKey: ['cam']});
    await tester.runAsync(() => saveRules(const MediaRules(photosOnData: false, videos: true, videosOnData: true)));
    final saved = {for (final k in (await SharedPreferences.getInstance()).getKeys()) k: (await SharedPreferences.getInstance()).get(k)!};
    await page(tester, saved);
    expect(facts(tester, 'photos'), ['At once', 'Wi-Fi and mobile data']);
    await tester.tap(card('photos'));
    await tester.pumpAndSettle();
    expect(tester.widget<Switch>(find.byKey(const ValueKey('photos-on-data'))).value, isFalse);
    expect(tester.widget<Switch>(find.byKey(const ValueKey('videos-on-data'))).value, isTrue);
    await end(tester);
  });

  testWidgets('only while charging, for all of them: it sets each, and says which when not all', (tester) async {
    await page(tester, {
      enabledKey: true,
      albumsKey: ['cam'],
      'camera-photo-state': through(),
      'camera-folders': [
        jsonEncode(WatchedFolder(signal, 'Signal', chargerOnly: true, lastRun: DateTime.now())),
        jsonEncode(WatchedFolder('content://b', 'Documents', lastRun: DateTime.now())),
      ],
    });
    final all = find.byKey(const ValueKey('charging-all'));
    expect(tester.widget<Switch>(all).value, isFalse);
    expect(find.text('Now only for: Signal'), findsOneWidget);
    await tester.tap(all);
    await settle(tester);
    expect(tester.widget<Switch>(all).value, isTrue);
    expect([for (final f in (await tester.runAsync(watchedFolders))!) f.chargerOnly], [true, true]);
    expect((await SharedPreferences.getInstance()).getBool(chargingKey), isTrue);
    expect(facts(tester, 'photos'), contains('While charging'));
    // One of them its own way: the switch for all is off again, and says who still waits for a charger.
    await tester.tap(card('content://b'));
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: find.widgetWithText(Row2, 'Only while charging').last, matching: find.byType(Switch)));
    await settle(tester);
    await tester.tap(find.byIcon(LucideIcons.chevronLeft).last);
    await tester.pumpAndSettle();
    expect(tester.widget<Switch>(all).value, isFalse);
    expect(find.text('Now only for: Photos and videos, Signal'), findsOneWidget);
    await end(tester);
  });

  testWidgets('a folder has its own date to go from, as the photos have', (tester) async {
    await page(tester, {
      'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal', wifiOnly: false, lastRun: DateTime.now()))],
    });
    await tester.tap(card(signal));
    await tester.pumpAndSettle();
    final row = find.byKey(const ValueKey('folder-from')), now = DateTime.now();
    expect(find.descendant(of: row, matching: find.text('All of them')), findsOneWidget);
    await tester.tap(row);
    await settle(tester);
    expect(find.text('Older ones stay on the phone only. Nothing is deleted.'), findsOneWidget);
    await tester.tap(find.text('From today on'));
    await settle(tester);
    var f = (await tester.runAsync(watchedFolders))!.single;
    expect((f.from, f.wifiOnly), (DateTime(now.year, now.month, now.day), false));
    expect(find.descendant(of: row, matching: find.textContaining('Changed on')), findsOneWidget);
    expect((await loadRules()).from, isNull, reason: 'the photos have their own');
    await tester.tap(find.text('All of them').last);
    await settle(tester);
    f = (await tester.runAsync(watchedFolders))!.single;
    expect(f.from, isNull);
    await end(tester);
  });

  Future<WatchedFolder> stored() async => (await watchedFolders()).single;

  testWidgets('a folder can have several times, each changed and removed alone', (tester) async {
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal', timing: const BackupTiming(mode: 'days', days: {1, 2, 3, 4, 5}, minute: 23 * 60)))]}, size: const Size(390, 2200));
    await tester.tap(card(signal));
    await settle(tester);
    expect(find.byTooltip('Remove this time'), findsNothing, reason: 'one time there always is');
    await tester.tap(find.byKey(const ValueKey('folder-more-times')));
    await settle(tester);
    expect((await stored()).more.single.days, {6, 7});
    await tester.tapAt(const Offset(195, 20)); // the choice of its time is open already
    await settle(tester);
    expect(find.byKey(const ValueKey('folder-time-1')), findsOneWidget);
    await tester.tap(find.byTooltip('Remove this time').first);
    await settle(tester);
    final left = await stored();
    expect((left.timing.minute, left.more.length), (600, 0), reason: 'the first went, the second is the first now');
    await end(tester);
  });

  testWidgets('sub-folders: one level at a time, off stays on the phone, and on again has all of it', (tester) async {
    final asked = <String?>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      if (c.method != 'inside') return null;
      final id = (c.arguments as Map)['id'] as String?;
      asked.add(id);
      return id == null ? [{'id': 'w', 'name': 'Work'}, {'id': 't', 'name': 'Telegram'}, {'id': 'h', 'name': '.thumbnails'}] : id == 't' ? [{'id': 'v', 'name': 'Video'}] : <Object>[];
    });
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal'))]}, size: const Size(390, 2200));
    await tester.tap(card(signal));
    await settle(tester);
    await tester.tap(find.byKey(const ValueKey('folder-subs')));
    await settle(tester);
    expect(asked, [null], reason: 'nothing below is read before it is opened');
    expect(find.text('.thumbnails'), findsNothing, reason: 'hidden ones stay anyway');
    await tester.tap(find.text('Telegram'));
    await settle(tester);
    await tester.tap(find.descendant(of: find.byKey(const ValueKey('sub-Telegram/Video')), matching: find.byType(Switch)));
    await settle(tester);
    expect((await stored()).without, ['Telegram/Video']);
    await tester.tap(find.byTooltip('Back').last);
    await settle(tester);
    expect(find.text('1 folder in it stays'), findsOneWidget);
    final off = find.descendant(of: find.byKey(const ValueKey('sub-Telegram')), matching: find.byType(Switch));
    await tester.tap(off);
    await settle(tester);
    expect((await stored()).without, containsAll(['Telegram']));
    await tester.tap(off);
    await settle(tester);
    expect((await stored()).without, isEmpty);
    await end(tester);
  });

  testWidgets('what would go is said before anything goes, and why the rest stays', (tester) async {
    final asked = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      asked.add(c.method);
      return c.method != 'list' ? null : [
        {'id': 'a', 'path': 'a.txt', 'size': 2 << 20, 'mtime': 5},
        {'id': 'b', 'path': 'Sub/b.txt', 'size': 1 << 20, 'mtime': 5},
        {'id': 'c', 'path': 'Telegram/c.txt', 'size': 9 << 20, 'mtime': 5},
      ];
    });
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal', without: ['Telegram']))]}, size: const Size(390, 2200));
    await tester.tap(card(signal));
    await settle(tester);
    await tester.tap(find.byKey(const ValueKey('folder-look')));
    await settle(tester);
    expect(find.text('2 files · 3.0 MB'), findsOneWidget);
    expect(find.text('In a sub-folder you left out'), findsOneWidget);
    expect(find.byKey(const ValueKey('look-run')), findsOneWidget);
    expect(asked, isNot(contains('open')));
    await end(tester);
  });

  testWidgets('removing after sending: said what it means, asked of Android, and off when that says no', (tester) async {
    var allows = false;
    final asked = <String>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      asked.add(c.method);
      return c.method == 'allowDelete' ? allows : c.method == 'canDelete' ? false : null;
    });
    Future<void> choose(String what, {required bool sure}) async {
      await tester.tap(find.byKey(const ValueKey('folder-clear')));
      await settle(tester);
      await tester.tap(find.text(what));
      await settle(tester);
      await tester.tap(find.text(sure ? 'Turn on' : 'Cancel'));
      await settle(tester);
    }

    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal'))]}, size: const Size(390, 2400));
    await tester.tap(card(signal));
    await settle(tester);
    asked.clear();
    await choose('After 30 days', sure: false);
    expect(((await stored()).clearAfter, asked.contains('allowDelete')), (null, false));
    await choose('After 30 days', sure: true);
    expect(((await stored()).clearAfter, asked.contains('allowDelete')), (null, true), reason: 'Android said no');
    allows = true;
    await choose('After 30 days', sure: true);
    expect(((await stored()).clearAfter, (await stored()).cleared), (30, true));
    await end(tester);
  });

  testWidgets('nothing can be set to leave the phone from the vault or a folder of somebody else', (tester) async {
    for (final f in [WatchedFolder(signal, 'Signal', toVault: true), WatchedFolder(signal, 'Signal', dest: 'shared:x:Family')]) {
      await page(tester, {'camera-folders': [jsonEncode(f)]}, size: const Size(390, 2400));
      await tester.tap(card(signal));
      await settle(tester);
      expect(find.byKey(const ValueKey('folder-clear')), findsNothing);
      await end(tester);
    }
  });

  // The emulator, 2026-12-26: a sub-folder turned off, and the page said "Not backed up yet" of a folder that had just gone.
  test('the days of a time are named, a row of them as from and to', () async {
    await initializeDateFormatting();
    expect(daysText({6, 7}, 'en_US'), 'Sat, Sun');
    expect(daysText({5, 1, 2, 3, 4}, 'en_US'), 'Mon – Fri');
    expect(daysText({1, 3, 5, 6, 7}, 'en_US'), 'Mon, Wed, Fri – Sun');
    expect(daysText({6, 7}, 'tr'), 'Cmt, Paz');
    expect(daysText({7}, 'zh_CN'), '周日');
  });

  testWidgets('a setting is written into the folder as it is stored now, not as the page read it', (tester) async {
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal'))]});
    await tester.tap(card(signal));
    await settle(tester);
    final at = DateTime(2026, 12, 26, 12);
    await tester.runAsync(() async {
      await foldersRan([WatchedFolder(signal, 'Signal')], at); // a run in the background
      await foldersCleared(signal, 2, 10);
    });
    await tester.tap(find.byKey(const ValueKey('folder-on-data')));
    await settle(tester);
    var f = await stored();
    expect((f.wifiOnly, f.lastRun, f.cleared, f.clearedFiles), (false, at, true, 2));
    // And should two write at one moment after all, that files left the phone is not lost.
    final p = await SharedPreferences.getInstance();
    await p.setStringList('camera-folders', [jsonEncode(WatchedFolder(signal, 'Signal'))]);
    expect((await stored()).cleared, true);
    await tester.runAsync(() async {
      await removeFolder(WatchedFolder(signal, 'Signal'));
      await addFolder(PickedFolder(signal, 'Signal'));
    });
    f = await stored();
    expect((f.cleared, f.lastRun), (true, null), reason: 'nor by removing the folder and adding it again');
    await end(tester);
  });

  testWidgets('another phone\'s folders are offered once, and set up with their settings where they are opened', (tester) async {
    final asked = <Object?>[];
    var gives = 'content://com.android.externalstorage.documents/tree/primary%3AOther';
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      if (c.method != 'pick') return null;
      asked.add((c.arguments as Map?)?['at']);
      return {'uri': gives, 'name': 'Signal'};
    });
    final said = <String>[];
    Future<http.Response> answer(http.Request r) async {
      if (r.url.path.endsWith('/me/phones') && r.method == 'GET') {
        return http.Response(jsonEncode({'items': [{'id': 'other-one', 'name': 'Pixel 9', 'updated_at': 1, 'folders': [folderSettings(WatchedFolder(signal, 'Signal', dest: 'Phone/Signal', without: ['Old'], clearAfter: 30))]}]}), 200);
      }
      if (r.url.path.contains('/me/phones/')) said.add('${r.method} ${r.body}');
      return http.Response('{"items":[]}', 200);
    }

    await page(tester, {}, answer: answer);
    expect(find.text('Set up the folders of Pixel 9?'), findsOneWidget);
    await tester.tap(find.text('Set them up'));
    await settle(tester);
    await tester.tap(find.byKey(const ValueKey('other-$signal')));
    await settle(tester);
    expect(asked, [signal], reason: 'the phone begins at the place it had');
    expect(find.text('Use another folder?'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await settle(tester);
    expect(await watchedFolders(), isEmpty);
    gives = signal;
    await tester.tap(find.byKey(const ValueKey('other-$signal')));
    await settle(tester);
    final f = await stored();
    expect((f.uri, f.place, f.without.single, f.clearAfter, f.cleared, f.lastRun), (signal, 'Phone/Signal', 'Old', 30, true, null));
    await tester.tap(find.byTooltip('Back').last);
    await settle(tester);
    await end(tester);
    await settle(tester);
    expect(said.single, allOf(startsWith('PUT '), contains('Phone/Signal')), reason: 'and this phone says its own now');

    // Not asked again; under "Add a folder" it stays for as long as something of it is missing here.
    final p = await SharedPreferences.getInstance();
    await page(tester, {'phones-not-now': p.getStringList('phones-not-now')!}, answer: answer);
    expect(find.text('Set up the folders of Pixel 9?'), findsNothing);
    await tester.tap(find.text('Add a folder'));
    await settle(tester);
    expect(find.text('As on Pixel 9'), findsOneWidget);
    await end(tester);
  });

  testWidgets('compared from the start only when one says so', (tester) async {
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal'))]}, size: const Size(390, 2400));
    await tester.tap(card(signal));
    await settle(tester);
    await tester.tap(find.byKey(const ValueKey('folder-compare')));
    await settle(tester);
    await tester.tap(find.text('Cancel'));
    await settle(tester);
    expect((await stored()).fresh, false);
    await end(tester);
  });

  testWidgets('a folder\'s page: off hides its settings and keeps them, and it can be removed', (tester) async {
    await page(tester, {
      'camera-folders': [jsonEncode(WatchedFolder(signal, 'Signal', wifiOnly: false, lastRun: DateTime.now()))],
    });
    await tester.tap(card(signal));
    await tester.pumpAndSettle();
    expect(find.text('Also on mobile data'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('folder-on')));
    await settle(tester);
    expect(find.text('Also on mobile data'), findsNothing);
    expect(find.byKey(const ValueKey('folder-now')), findsNothing);
    final f = (await tester.runAsync(watchedFolders))!.single;
    expect([f.paused, f.wifiOnly], [true, false]);
    // Asked first, and Cancel leaves it.
    await tester.tap(find.text('Remove from backup'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await settle(tester);
    expect((await tester.runAsync(watchedFolders))!, hasLength(1));
    expect(find.text('Remove from backup'), findsOneWidget, reason: 'still on its page');
    await tester.tap(find.text('Remove from backup'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove').last);
    await settle(tester);
    expect((await tester.runAsync(watchedFolders))!, isEmpty);
    expect(card(signal), findsNothing);
    expect(find.text('Add a folder'), findsOneWidget, reason: 'back on the Backup page');
    await end(tester);
  });

  testWidgets('it fits a small phone with large letters', (tester) async {
    tester.platformDispatcher.textScaleFactorTestValue = 1.5;
    addTearDown(tester.platformDispatcher.clearTextScaleFactorTestValue);
    await page(tester, size: const Size(340, 1800), {
      enabledKey: true,
      albumsKey: ['cam'],
      'camera-photo-state': through(),
      'camera-folders': [jsonEncode(WatchedFolder(signal, 'A folder with quite a long name on this phone', toVault: true, wifiOnly: false, chargerOnly: true, lastRun: DateTime.now()))],
    });
    expect(tester.takeException(), isNull);
    await tester.tap(card(signal));
    await tester.pumpAndSettle();
    await end(tester);
  });

  test('a folder\'s place on the phone, from its address', () {
    const at = 'content://com.android.externalstorage.documents/tree/';
    expect(phonePlace('${at}primary%3ADownload%2FSignal'), 'Download/Signal');
    expect(phonePlace('${at}1A2B-3C4D%3ADCIM'), 'DCIM');
    expect(phonePlace('content://com.android.providers.downloads.documents/tree/raw%3A%2Fstorage%2Femulated%2F0%2FDownload%2FX'), 'Download/X');
    expect(phonePlace('content://com.android.providers.downloads.documents/tree/msf%3A1234'), isNull);
    expect(phonePlace('${at}primary%3A'), isNull);
    expect(phonePlace('${at}primary%3A%ZZ'), isNull);
    expect(phonePlace('content://wa'), isNull);
  });

  testWidgets('what the server had already is said, and only when there was any', (tester) async {
    String last(int already) => jsonEncode({'at': DateTime.now().millisecondsSinceEpoch, 'sent': 3, 'already': already, 'failed': 0, 'stopped': null});
    Finder said() => find.textContaining('were on the server already');
    await page(tester, {enabledKey: true, albumsKey: ['cam'], 'camera-last': last(4210)});
    expect(find.textContaining('4210 were on the server already'), findsOneWidget);
    await end(tester);
    await page(tester, {enabledKey: true, albumsKey: ['cam'], 'camera-last': last(0)});
    expect(said(), findsNothing);
    await end(tester);
  });

  // The owner, 2026-12-25: the choices were small pills on a line that slid sideways, and some were off the screen.
  testWidgets('when photos go: every choice on a line of its own, all of them in sight on a small phone', (tester) async {
    await page(tester, {enabledKey: true, albumsKey: ['cam'], 'camera-photo-state': through()}, size: const Size(360, 740));
    await tester.tap(card('photos'));
    await settle(tester);
    await tester.scrollUntilVisible(find.text('Soon after you take them'), 200, scrollable: find.byType(Scrollable).last);
    await tester.tap(find.text('Soon after you take them'));
    await settle(tester);
    Finder line(String title) => find.widgetWithText(Row2, title).last;
    IconData mark(String title) => tester.widget<Row2>(line(title)).icon!;
    void inSight(List<String> all) {
      var above = -1.0;
      for (final title in all) {
        final r = tester.getRect(line(title));
        expect((r.left >= 0, r.right <= 360, r.bottom <= 740), (true, true, true), reason: '$title: $r');
        expect(r.width, greaterThan(340), reason: '$title is as wide as the sheet');
        expect(r.height, greaterThanOrEqualTo(44), reason: '$title is easy to hit');
        expect(r.top, greaterThan(above), reason: '$title is under the one before it');
        above = r.top;
      }
    }

    const all = ['Soon after you take them', 'Every hour', 'Every 12 hours', 'Every day', 'Other interval', 'On chosen days'];
    inSight(all);
    expect([for (final c in all) if (mark(c) == LucideIcons.circleCheckBig) c], ['Soon after you take them']);
    await tester.tap(line('Every 12 hours'));
    await settle(tester);
    expect([for (final c in all) if (mark(c) == LucideIcons.circleCheckBig) c], ['Every 12 hours']);
    expect((await loadCameraTiming())!.minutes, 12 * 60);
    await tester.tap(line('On chosen days'));
    await settle(tester);
    inSight([...all, 'Time']);
    expect((await loadCameraTiming())!.mode, 'days');
    await end(tester);
  });

  testWidgets('from which date: all of them at first, then from today on, and all again; the other switches stay', (tester) async {
    await page(tester, {enabledKey: true, albumsKey: <String>[], 'camera-videos': false, 'camera-photo-state': through()});
    await tester.tap(card('photos'));
    await settle(tester);
    expect(find.descendant(of: find.byKey(const ValueKey('photos-from')), matching: find.text('All of them')), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('photos-from')));
    await settle(tester);
    expect(find.text('Older ones stay on the phone only. Nothing is deleted.'), findsOneWidget);
    await tester.tap(find.text('From today on'));
    await settle(tester);
    final now = DateTime.now();
    var kept = await loadRules();
    expect((kept.from, kept.videos), (DateTime(now.year, now.month, now.day), false));
    expect(find.descendant(of: find.byKey(const ValueKey('photos-from')), matching: find.textContaining('or later')), findsOneWidget);
    await tester.tap(find.text('All of them').last);
    await settle(tester);
    kept = await loadRules();
    expect((kept.from, kept.videos), (null, false));
    await end(tester);
  });

  testWidgets('folders on the server: how they lie, in a line, and a page of its own', (tester) async {
    final row = find.byKey(const ValueKey('photos-sorted'));
    for (final (layout, says) in [
      (const PhotoLayout(), 'My files › Album'),
      (const PhotoLayout(main: 'Photos', dates: DateFolders.month), 'Photos › Album › Year › Month'),
      (const PhotoLayout(main: 'Old/Photos', dates: DateFolders.year, dateFirst: true), 'Old › Photos › Year › Album'),
      (const PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.dayInYear), 'Photos › Year › Day'),
    ]) {
      await page(tester, {enabledKey: true, albumsKey: <String>[], 'camera-photo-state': through(), if (layout.main != null) 'camera-layout': jsonEncode(layout.toJson())});
      await tester.tap(card('photos'));
      await settle(tester);
      expect(find.descendant(of: row, matching: find.text(says)), findsOneWidget);
    }
    await tester.tap(row);
    await settle(tester);
    expect(find.byType(PhotoLayoutPage), findsOneWidget);
    await end(tester);
  });

  // The emulator, 2026-12-26: Android's own run went through a folder in half a second, and the page went on saying "Not backed up yet".
  testWidgets('a run too short to be seen going moves the times on the page too', (tester) async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
    messenger.setMockMethodCallHandler(net, (c) async => ['wifi']);
    addTearDown(() => messenger.setMockMethodCallHandler(net, null));
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues({
      'camera-folders': [jsonEncode(WatchedFolder('content://signal', 'Signal'))],
    });
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
    final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
    await settle(tester);
    expect(find.text('Not backed up yet'), findsOneWidget);
    await tester.runAsync(() async {
      await foldersRan(await watchedFolders(), DateTime.now());
      await BackupMonitor.instance.refresh();
    });
    await settle(tester);
    expect(find.text('Not backed up yet'), findsNothing);
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
  });

  testWidgets('turned on, nothing is chosen from the first moment: what Android starts meanwhile sends nothing', (tester) async {
    AndroidFlutterLocalNotificationsPlugin.registerWith();
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    Object? first = 'not armed';
    messenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      // Android is told from here on, and may start a run at once: before the questions on the screen are answered.
      if (first == 'not armed' && c.method == 'arm') first = (await SharedPreferences.getInstance()).getStringList(albumsKey);
      return null;
    });
    await page(tester, {});
    await tester.tap(find.byKey(const ValueKey('card-photos')));
    await settle(tester);
    await tester.tap(find.text('Back up new photos'));
    await settle(tester);
    expect(first, <String>[], reason: 'null is every folder of the phone');
    unawaited(BackupMonitor.instance.end()); // the run it started is not the next test's
    await settle(tester);
    await end(tester);
  });

  // Android 14 lets a person allow a few photos only. The backup then went on as if those were all, and nothing said that
  // what is taken from then on is not sent (the trial on Android 14, 2026-12-26).
  testWidgets('with only some photos allowed the page says so, and sends all once they are', (tester) async {
    var some = true;
    final opened = <String>[];
    final phone = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    phone.setMockMethodCallHandler(const MethodChannel('com.fluttercandies/photo_manager'), (c) async => switch (c.method) {
          'requestPermissionExtend' || 'getPermissionState' => some ? 4 : 3,
          'getAssetPathList' => {'data': <Object>[]},
          _ => null,
        });
    phone.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), (c) async {
      if (c.method.startsWith('open')) opened.add(c.method);
      return null;
    });
    addTearDown(() => phone.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), null));
    const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
    phone.setMockMethodCallHandler(net, (c) async => ['wifi']);
    addTearDown(() => phone.setMockMethodCallHandler(net, null));
    final files = Directory.systemTemp.createTempSync('log'), place = BackupLog.place;
    BackupLog.place = () async => files;
    addTearDown(() {
      BackupLog.place = place;
      files.deleteSync(recursive: true);
    });
    BackupMonitor.instance.forgetRuns();
    await page(tester, {'camera-enabled': true, 'camera-albums': <String>[]});
    final said = find.text('KeptBox sees only some of your photos');
    expect(said, findsOneWidget);
    await tester.tap(said);
    await settle(tester);
    expect(opened, ['openAppPage'], reason: "the phone's page of the app, where all can be allowed; openSettings is the iPhone's word");
    some = false;
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await settle(tester);
    expect(said, findsNothing);
    await settle(tester);
    final log = await tester.runAsync(BackupLog.read);
    expect(log, contains('run by the app: photos true, by itself'), reason: 'no press of the button: a folder that waits for the charger or its time goes on waiting');
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
    await tester.pump(const Duration(seconds: 30));
  });

  // The page draws at once what it knew last. That was the person's before, for a moment, after somebody else signed in.
  testWidgets('another account sees nothing of the folders of the one before', (tester) async {
    await page(tester, {'camera-folders': [jsonEncode(WatchedFolder('content://signal', 'Divorce papers'))]});
    expect(find.text('Divorce papers'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    SharedPreferences.setMockInitialValues({});
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"items":[]}', 200)));
    final app = App(api: api, me: Me('ada', 'other', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
    expect(find.text('Divorce papers'), findsNothing);
    await tester.pump();
    expect(find.text('Divorce papers'), findsNothing);
    await settle(tester);
    expect(find.text('Divorce papers'), findsNothing);
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
    await tester.pump(const Duration(seconds: 30));
  });

}
