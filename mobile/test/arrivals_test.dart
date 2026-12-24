import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/arrivals.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/main.dart' show openNotified;
import 'package:keptbox/ui/widgets.dart' show navigator;
import 'package:keptbox/notify.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Files others sent through an open link (ADR 0079): Home says it, and a notification from the background, once.

void main() {
  late List<String> asked;
  Map<String, dynamic>? arrivals;
  var status = 200;
  Completer<void>? hold;

  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path;
        if (!path.contains('/me/arrivals')) return http.Response(path.endsWith('/me/storage') ? jsonEncode({'categories': [], 'trash_bytes': 0, 'free_bytes': 1, 'total_bytes': 2, 'largest_files': [], 'largest_folders': []}) : '{"nodes":[],"items":[]}', 200);
        if (status != 200) return http.Response('{"error":{"code":"x","message":"The server says no"}}', status);
        if (r.method == 'GET') {
          await hold?.future;
          return http.Response(jsonEncode({'arrivals': arrivals}), 200);
        }
        asked.add('${path.split('/').last} ${r.body}');
        arrivals = null;
        return http.Response('', 204);
      }));

  const folder = '01890000-0000-7000-8000-000000000001', other = '01890000-0000-7000-8000-000000000002';
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    ArrivalWatch.instance = ArrivalWatch();
    asked = [];
    (status, hold) = (200, null);
    arrivals = {'files': 5, 'at': 1766400000000, 'to': 1766400900000, 'folders': [{'id': folder, 'name': 'Wedding', 'files': 4}, {'id': other, 'name': '', 'files': 1}]};
  });

  Future<void> home(WidgetTester tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    App.current = app;
    addTearDown(() => App.current = null);
    await tester.pumpWidget(MaterialApp(navigatorKey: navigator, theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: app, openTab: (_) {})));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pump(const Duration(milliseconds: 300));
  }

  Future<void> end(WidgetTester tester) async {
    await tester.pump(const Duration(seconds: 10));
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  }

  final card = find.byKey(const ValueKey('arrivals'));

  testWidgets('Home says how many came and where; Open goes there and puts it away', (tester) async {
    await home(tester);
    expect(find.text('5 files came through your link: Wedding, My files'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('arrivals-open')));
    await tester.pump(const Duration(milliseconds: 500));
    await tester.pump(const Duration(milliseconds: 500));
    final page = tester.widget<FilesScreen>(find.byType(FilesScreen));
    expect((page.folderId, page.title), (folder, 'Wedding'));
    expect(asked, ['seen {"to":1766400900000}']);
    expect(ArrivalWatch.instance.now, isNull);
    await end(tester);
  });

  testWidgets('put away without looking; a server that says no leaves it there', (tester) async {
    await home(tester);
    status = 500;
    await tester.tap(find.byKey(const ValueKey('arrivals-seen')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(card, findsOneWidget);
    status = 200;
    await tester.tap(find.byKey(const ValueKey('arrivals-seen')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(asked, ['seen {"to":1766400900000}']);
    expect(card, findsNothing);
    expect(find.byType(FilesScreen), findsNothing);
    await end(tester);
  });

  testWidgets('a tap on the notification opens the folder', (tester) async {
    await home(tester);
    ArrivalWatch.instance = ArrivalWatch(); // the app was started by the tap: nothing in hand yet
    unawaited(openNotified('arrivals'));
    for (var i = 0; i < 4; i++) {
      await tester.pump(const Duration(milliseconds: 300));
    }
    expect(tester.widget<FilesScreen>(find.byType(FilesScreen)).folderId, folder);
    expect(asked, ['seen {"to":1766400900000}']);
    await end(tester);
  });

  testWidgets('nothing came, or a server from before: nothing on Home', (tester) async {
    arrivals = null;
    await home(tester);
    expect(card, findsNothing);
    status = 404;
    await home(tester);
    expect(card, findsNothing);
    await end(tester);
  });

  test('from the background it is said once, and again when more came', () async {
    final said = <String>[];
    Notify.arrived = (title, body) => said.add('$title / $body');
    addTearDown(() => Notify.arrived = null);
    final api = server();
    await ArrivalWatch().look(api);
    expect(said, isEmpty, reason: 'on the screen, Home says it');
    await ArrivalWatch().look(api, tell: true);
    await ArrivalWatch().look(api, tell: true); // the next check, another world: nothing in hand
    expect(said, ['5 files came through your link / Wedding, My files']);
    arrivals = {...?arrivals, 'to': 1766400990000, 'files': 6};
    await ArrivalWatch().look(api, tell: true);
    expect(said, hasLength(2));
    status = 500;
    await ArrivalWatch().look(api, tell: true);
    expect(said, hasLength(2));
  });

  test('one account never sees what came for another', () async {
    final said = <String>[], watch = ArrivalWatch.instance;
    Notify.arrived = (title, _) => said.add(title);
    addTearDown(() => Notify.arrived = null);
    final mine = server();
    await watch.look(mine, tell: true);
    expect(watch.now, isNotNull);
    status = 500;
    await watch.look(server());
    expect(watch.now, isNull);
    status = 200;
    hold = Completer();
    final late = watch.look(mine);
    await Future<void>.delayed(Duration.zero);
    await watch.forget();
    hold!.complete();
    await late;
    expect(watch.now, isNull);
    await watch.look(server(), tell: true);
    expect(said, hasLength(2), reason: 'what was said to one is said to the other too');
  });
}
