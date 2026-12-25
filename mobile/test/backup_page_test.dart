import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/photo_layout.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/photo_layout.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// The Backup page as cards (K7601, the owner's choice from four drawings): each thing that is backed up says how it
// goes and opens its own page; its settings are there, in the same order everywhere, and nowhere else.

void main() {
  const signal = 'content://com.android.externalstorage.documents/tree/primary%3ADownload%2FSignal';
const top1 = 'content://com.android.externalstorage.documents/tree/primary%3APapers';

  // The phone around the app: no access to its photos, and nothing else to say.
  setUp(() {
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

  Future<void> page(WidgetTester tester, Map<String, Object> saved, {Size size = const Size(390, 1500)}) async {
    tester.view
      ..physicalSize = size
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues(saved);
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"items":[]}', 200)));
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
}
