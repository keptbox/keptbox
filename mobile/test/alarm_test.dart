import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_local_notifications/flutter_local_notifications.dart' show AndroidNotificationDetails;
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/alarm.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/screens/home.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Many files changed or gone at once (ADR 0070): Home says it, and has the way back.

void main() {
  late List<String> asked;
  Map<String, dynamic>? alarm;
  var status = 200, failed = 0;
  Completer<void>? hold;

  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path;
        if (!path.contains('/me/alarm')) return http.Response(path.endsWith('/me/storage') ? jsonEncode({'categories': [], 'trash_bytes': 0, 'free_bytes': 1, 'total_bytes': 2, 'largest_files': [], 'largest_folders': []}) : '{"items":[]}', 200);
        if (status != 200) return http.Response('{"error":{"code":"x","message":"The server says no"}}', status);
        if (r.method == 'GET') await hold?.future;
        if (r.method == 'GET') return http.Response(jsonEncode({'alarm': alarm}), 200);
        asked.add('${path.split('/').last} ${r.body}');
        final body = jsonDecode(r.body) as Map;
        if (path.endsWith('/seen')) {
          alarm = null;
          return http.Response('', 204);
        }
        if (body['apply'] == true) {
          await hold?.future;
          alarm = null;
        }
        final node = {'id': 'n', 'name': 'n', 'kind': 'file', 'size': 1, 'mime': 'x', 'rev': 1, 'mtime': 1};
        return http.Response(jsonEncode({'items': [for (var i = 0; i < 40; i++) {'node': node, 'action': 'restore'}, for (var i = 0; i < 20; i++) {'node': node, 'action': 'version'}], 'unknown': [node], 'failed': failed}), 200);
      }));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    AlarmWatch.instance = AlarmWatch();
    asked = [];
    (status, failed, hold) = (200, 0, null);
    alarm = {'from': 1766400000000, 'to': 1766400900000, 'changed': 20, 'deleted': 41, 'via': [{'kind': 'desktop', 'name': 'laptop', 'files': 60}, {'kind': 'member', 'name': 'bob', 'files': 1}]};
  });

  Future<void> home(WidgetTester tester) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: HomeScreen(app: app, openTab: (_) {})));
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pump(const Duration(milliseconds: 300));
  }

  final card = find.byKey(const ValueKey('alarm'));

  testWidgets('Home says what happened and through what, and brings it back after asking', (tester) async {
    await home(tester);
    expect(find.text('61 files changed or gone in a short time'), findsOneWidget);
    expect(find.textContaining('through: the computer laptop, bob. Changed: 20, deleted: 41.'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('alarm-undo')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Deleted items brought back: 40'), findsOneWidget);
    expect(find.textContaining('Files brought back to their old contents: 20'), findsOneWidget);
    expect(find.textContaining('1 files were changed outside KeptBox'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(asked, ['undo {"to":1766400900000,"apply":false}'], reason: 'asked first');
    expect(card, findsOneWidget);

    await tester.tap(find.byKey(const ValueKey('alarm-undo')));
    await tester.pumpAndSettle();
    hold = Completer();
    await tester.tap(find.text('Bring back'));
    await tester.pump(const Duration(milliseconds: 400));
    expect(tester.widget<TextButton>(find.byKey(const ValueKey('alarm-undo'))).onPressed, isNull, reason: 'not twice at once');
    hold!.complete();
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pump(const Duration(milliseconds: 300));
    expect(asked.last, 'undo {"to":1766400900000,"apply":true}');
    expect(card, findsNothing);
    await tester.pump(const Duration(seconds: 10));
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });

  testWidgets('that was me: put away; a server that says no leaves it there', (tester) async {
    await home(tester);
    status = 500;
    await tester.tap(find.byKey(const ValueKey('alarm-seen')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(card, findsOneWidget);
    status = 200;
    await tester.pump(const Duration(milliseconds: 300));
    await tester.tap(find.byKey(const ValueKey('alarm-seen')));
    await tester.pump(const Duration(milliseconds: 300));
    expect(asked, ['seen {"to":1766400900000}']);
    expect(card, findsNothing);
    await tester.pump(const Duration(seconds: 10));
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });

  test('an iPhone shows what is to be looked at, and not how far something is', () {
    expect(Notify.iosShows(const AndroidNotificationDetails('warnings', 'w')), isTrue);
    expect(Notify.iosShows(const AndroidNotificationDetails('b', 'b', ongoing: true, showProgress: true)), isFalse);
    expect(Notify.iosShows(const AndroidNotificationDetails('b', 'b', timeoutAfter: 8000)), isFalse, reason: 'it would stay there');
  });

  test('from the background it is said once, and the next one again', () async {
    final said = <String>[];
    Notify.alarmed = said.add;
    addTearDown(() => Notify.alarmed = null);
    final api = server();
    await AlarmWatch().look(api);
    expect(said, isEmpty, reason: 'on the screen, Home says it');
    await AlarmWatch().look(api, tell: true);
    await AlarmWatch().look(api, tell: true); // the next check, another world: nothing in hand
    alarm = {...?alarm, 'to': 1766400990000, 'deleted': 50}; // the same one, going on
    await AlarmWatch().look(api, tell: true);
    expect(said, ['61 files changed or gone in a short time']);
    // A week on, its first files are no longer spoken of: what is left is no news (the owner, 2026-12-24: "it comes twice").
    alarm = {...?alarm, 'from': 1766400600000, 'deleted': 30};
    await AlarmWatch().look(api, tell: true);
    expect(said, hasLength(1));
    alarm = {...?alarm, 'from': 1766500000000, 'to': 1766500100000};
    await AlarmWatch().look(api, tell: true);
    expect(said, hasLength(2));
    status = 500;
    await AlarmWatch().look(api, tell: true);
    expect(said, hasLength(2));
  });

  test('one account never sees the warning of another', () async {
    final said = <String>[], watch = AlarmWatch.instance;
    Notify.alarmed = said.add;
    addTearDown(() => Notify.alarmed = null);
    final mine = server();
    await watch.look(mine, tell: true);
    expect(watch.now, isNotNull);
    // Someone else signs in, at a server that does not know of warnings.
    status = 500;
    await watch.look(server());
    expect(watch.now, isNull);
    // An answer that comes after signing out is nobody's.
    status = 200;
    hold = Completer();
    final late = watch.look(mine);
    await Future<void>.delayed(Duration.zero);
    await watch.forget();
    hold!.complete();
    await late;
    expect(watch.now, isNull);
    // What was said to one is said to the other too.
    await watch.look(server(), tell: true);
    expect(said, hasLength(2));
  });

  testWidgets('nothing to warn of, or a server from before: nothing on Home', (tester) async {
    alarm = null;
    await home(tester);
    expect(card, findsNothing);
    status = 404;
    await home(tester);
    expect(card, findsNothing);
    BackupMonitor.instance.unwatch();
    await tester.pumpWidget(const SizedBox());
  });
}
