import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart' show onIOS;
import 'package:keptbox/screens/actions.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Panels on a short phone (K1748, K1749): a long one reached the top of a 360 by 640 screen, with nowhere to
// grab it or to tap beside it.

Node node(String id, String name, String mime) => Node.fromJson({'id': id, 'parent_id': 'root', 'name': name, 'kind': 'file', 'size': 10, 'mime': mime, 'rev': 1, 'mtime': 1});

void main() {
  setUpAll(() async {
    final loader = FontLoader('Instrument Sans');
    for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
      loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
    }
    await loader.load();
  });

  void short(WidgetTester tester) {
    tester.view.physicalSize = const Size(360, 640);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
  }

  App me() {
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response('{"items":[]}', 200)));
    return App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
  }

  Future<void> open(WidgetTester tester, void Function(BuildContext) panel) async {
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: Builder(builder: (c) => Center(child: TextButton(onPressed: () => panel(c), child: const Text('open')))))));
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
  }

  testWidgets('photos chosen: the four done most side by side, the rest under them, and the panel short of the top (K1748)', (tester) async {
    short(tester);
    final app = me();
    await open(tester, (c) => selectionActions(c, app, [node('a', 'a.jpg', 'image/jpeg'), node('b', 'b.mp4', 'video/mp4')], 'root', () async {}));
    expect(find.text('2 selected'), findsOneWidget);
    final top = [for (final k in ['sel-album', 'sel-move', 'sel-copy', 'sel-favorite']) tester.getCenter(find.byKey(ValueKey(k)))];
    expect(top.map((o) => o.dy).toSet().length, 1, reason: 'one row');
    expect(find.byKey(const ValueKey('sel-offline')), findsNothing, reason: 'for photos, Keep offline is in the list');
    expect(tester.getTopLeft(find.text('Compress')).dy, greaterThan(top.first.dy), reason: 'the rest under them');
    expect(find.text('Keep offline'), findsOneWidget);
    expect(tester.getTopLeft(find.byKey(const ValueKey('panel-handle'))).dy, greaterThan(640 * .15 - 1), reason: 'room above to tap beside it');
    expect(tester.takeException(), isNull);
    await tester.tapAt(const Offset(180, 20));
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsNothing, reason: 'a tap above closes it');
  });

  testWidgets('files chosen: Move first, and Keep offline among the four (K1748)', (tester) async {
    short(tester);
    final app = me();
    await open(tester, (c) => selectionActions(c, app, [node('a', 'a.pdf', 'application/pdf'), node('b', 'b.txt', 'text/plain')], 'root', () async {}));
    expect(find.byKey(const ValueKey('sel-album')), findsNothing);
    expect(find.byKey(const ValueKey('sel-offline')), findsOneWidget);
  });

  testWidgets('any panel stops short of the top, and scrolls what does not fit (K1749)', (tester) async {
    short(tester);
    await open(tester, (c) => showPanel(c, (_) => SingleChildScrollView(child: Column(children: [for (var i = 0; i < 40; i++) SizedBox(height: 48, child: Text('row $i'))]))));
    expect(tester.getTopLeft(find.byKey(const ValueKey('panel-handle'))).dy, greaterThanOrEqualTo(640 * .15 - 1));
    expect(tester.takeException(), isNull);
  });

  testWidgets('iOS: says that iOS decides, and Android\'s warning is not there (ADR 0088)', (tester) async {
    onIOS = true;
    addTearDown(() => onIOS = false);
    SharedPreferences.setMockInitialValues({
      'camera-folders': [jsonEncode(WatchedFolder('ios-folder:a', 'Notes', lastRun: DateTime(2026, 11, 22)))],
    });
    FlutterSecureStorage.setMockInitialValues({});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: me())));
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(const Duration(milliseconds: 100));
    }
    expect(find.text('Android may stop backups'), findsNothing);
    final row = find.byKey(const ValueKey('ios-background'));
    await tester.scrollUntilVisible(row, 200, scrollable: find.byType(Scrollable).first);
    expect(find.text('iOS decides when backups run in the background'), findsOneWidget);
    await tester.tap(row);
    await tester.pumpAndSettle();
    expect(find.text('Backups on iPhone'), findsOneWidget);
    expect(find.textContaining('mostly at night'), findsOneWidget);
    expect(find.textContaining('WhatsApp'), findsOneWidget);
    expect(find.text('Open Settings'), findsNothing, reason: 'Background App Refresh is on, as far as is known');
    BackupMonitor.instance.unwatch(); // the page's watch on the backup ends with the test
    await tester.pumpWidget(const SizedBox());
  });

  // A folder was a panel of three tabs (K1749) because all of it at once was taller than a small phone. It is a
  // page now, in the order of the photos' (K7601): everything on it can be reached on the same small phone.
  testWidgets('a folder of the backup on a page: all of it in reach on a small phone (K1749, K7601)', (tester) async {
    short(tester);
    SharedPreferences.setMockInitialValues({
      'camera-folders': [jsonEncode(WatchedFolder('content://wa', 'WhatsApp', lastRun: DateTime(2026, 11, 22)))],
    });
    FlutterSecureStorage.setMockInitialValues({});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: me())));
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(const Duration(milliseconds: 100));
    }
    await tester.scrollUntilVisible(find.text('WhatsApp'), 200, scrollable: find.byType(Scrollable).first);
    await tester.tap(find.text('WhatsApp'));
    await tester.pumpAndSettle();
    final list = find.byType(Scrollable).last;
    // One below the other, each in its group; nothing cut off at the sides.
    for (final row in ['Excluded', 'Into the vault', 'Older copies to keep', 'Only while charging', 'Also on mobile data', 'Remove from backup']) {
      await tester.scrollUntilVisible(find.text(row), 120, scrollable: list);
      expect(tester.getTopRight(find.text(row)).dx, lessThanOrEqualTo(360));
    }
    // Back up now: a long button below the settings and above Remove, as wide as the page (K1778).
    final now = find.byKey(const ValueKey('folder-now'));
    expect(now, findsOneWidget);
    expect(tester.getTopLeft(now).dy, lessThan(tester.getTopLeft(find.text('Remove from backup')).dy));
    expect(tester.getSize(now).width, 360 - 2 * Gap.screen);
    expect(tester.getSize(now).height, greaterThanOrEqualTo(46));
    expect(tester.takeException(), isNull);
    await tester.tap(find.byIcon(LucideIcons.chevronLeft).last);
    await tester.pumpAndSettle();
    expect(now, findsNothing);
    BackupMonitor.instance.unwatch(); // the page's watch on the backup ends with the test
    await tester.pumpWidget(const SizedBox());
  });

  // K1750: the films whose sound goes on when the app leaves one.
  test('the queue: that film, or with in order the films after it, photos passed over', () {
    final items = [node('p1', 'a.jpg', 'image/jpeg'), node('v1', 'b.mp4', 'video/mp4'), node('p2', 'c.jpg', 'image/jpeg'), node('v2', 'd.mp4', 'video/mp4'), node('v3', 'e.webm', 'video/webm')];
    expect(videoQueue(items, 1, inOrder: false).map((n) => n.id), ['v1']);
    expect(videoQueue(items, 1, inOrder: true).map((n) => n.id), ['v1', 'v2', 'v3']);
    expect(videoQueue(items, 4, inOrder: true).map((n) => n.id), ['v3']);
    expect(videoQueue(items, 9, inOrder: true), isEmpty);
    expect(nextVideo(items, 1), 3);
    expect(nextVideo(items, 3), 4);
    expect(nextVideo(items, 4), isNull);
  });
}
