import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/file_sheet.dart';
import 'package:keptbox/screens/files.dart';
import 'package:keptbox/screens/rewind.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// Rewind in the app (the owner, 2026-12-24): a folder as it was on a day, and back to it.

void main() {
  late List<String> asked;
  var fails = false, failed = 0;
  final now = DateTime.now(), today = DateUtils.dateOnly(now);
  Map<String, dynamic> node(String id, String name, {String kind = 'file', int? trashed, String? parent = 'docs', int size = 5}) =>
      {'id': id, 'name': name, 'kind': kind, 'size': size, 'mime': kind == 'dir' ? null : 'text/plain', 'rev': 3, 'mtime': 1766000000000, 'parent_id': parent, 'trashed_at': trashed};

  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path.replaceFirst('/api/v1', '');
        asked.add('${r.method} $path${r.url.hasQuery && path.endsWith('rewind') ? '?${r.url.query}' : ''}${r.method == 'POST' ? ' ${r.body}' : ''}');
        http.Response say(Object o, [int status = 200]) => http.Response.bytes(utf8.encode(jsonEncode(o)), status);
        if (fails) return say({'error': {'code': 'x', 'message': 'The server says no'}}, 500);
        if (path == '/me/rewind') {
          return say({'from': today.subtract(const Duration(days: 400)).millisecondsSinceEpoch, 'changes': [{'at': now.millisecondsSinceEpoch, 'count': 4}]});
        }
        if (path.endsWith('/at')) {
          final deep = path.contains('/deep/');
          return say({
            'items': deep
                ? [{'node': node('in', 'inside.txt', parent: 'deep'), 'size': 5}]
                : [
                    {'node': node('same', 'same.txt'), 'size': 5},
                    {'node': node('new', 'changed.txt', size: 900), 'version_id': 'v1', 'size': 2048},
                    {'node': node('gone', 'gone.txt', trashed: 1766000000000), 'size': 7, 'trashed': true},
                    {'node': node('deep', 'Deep', kind: 'dir'), 'size': 0},
                  ],
            'path': [node('root', 'robin', kind: 'dir', parent: null), node('docs', 'Docs', kind: 'dir', parent: 'root'), if (deep) node('deep', 'Deep', kind: 'dir')],
          });
        }
        if (path.endsWith('/rollback')) {
          final n = node('x', 'x');
          return say({'items': [for (var i = 0; i < 3; i++) {'node': n, 'action': 'trash'}, {'node': n, 'action': 'restore'}, {'node': n, 'action': 'version'}, {'node': n, 'action': 'version'}], 'unknown': [n], 'failed': (jsonDecode(r.body) as Map)['apply'] == true ? failed : 0});
        }
        if (path.endsWith('/children') || path == '/disks' || path == '/me/disks') return say({'items': [], 'total': 0});
        return say(node('new', 'changed.txt'));
      }));

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    asked = [];
    (fails, failed) = (false, 0);
  });

  Future<App> open(WidgetTester tester, Widget Function(App app) page) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 2.75;
    addTearDown(tester.view.reset);
    final api = server(), app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Builder(builder: (c) => Scaffold(body: TextButton(onPressed: () => Navigator.push(c, MaterialPageRoute<void>(builder: (_) => page(app))), child: const Text('Behind')))),
    ));
    await tester.tap(find.text('Behind'));
    await tester.pumpAndSettle();
    return app;
  }

  final docs = Node.fromJson(node('docs', 'Docs', kind: 'dir', parent: 'root'));
  Widget then(App app) => FolderThenScreen(app: app, folder: ('docs', 'Docs'), at: DateTime(2026, 12, 20, 14, 5));

  testWidgets('a folder: its own days on the calendar, and it as it was on the one chosen', (tester) async {
    await open(tester, (app) => RewindScreen(app: app, at: ('docs', 'Docs')));
    expect(asked, ['GET /me/rewind?folder=docs']);
    expect(find.text('Docs'), findsOneWidget);
    expect(find.byKey(ValueKey('changed-${today.day}')), findsOneWidget, reason: 'something changed today');
    expect(tester.widget<FilledButton>(find.byKey(const ValueKey('rewind-go'))).onPressed, isNull, reason: 'no day yet');
    await tester.tap(find.byKey(ValueKey('day-${today.day}')));
    await tester.pump();
    await tester.ensureVisible(find.byKey(const ValueKey('rewind-go')));
    await tester.tap(find.byKey(const ValueKey('rewind-go')));
    await tester.pumpAndSettle();
    expect(asked.last, 'GET /nodes/docs/at');
    expect(find.text('gone.txt'), findsOneWidget);
    expect(find.textContaining('2.0 KB · Changed since'), findsOneWidget, reason: 'its size then');
  });

  test('a day and an hour mean a moment there is something of, and never the future', () {
    final from = DateTime(2026, 12, 10, 9), at = DateTime(2026, 12, 24, 15, 30);
    DateTime moment(int day, int hour, int minute) => RewindCalendar.momentOf(DateTime(2026, 12, day), TimeOfDay(hour: hour, minute: minute), from, at);
    expect(moment(20, 14, 5), DateTime(2026, 12, 20, 14, 5, 59));
    expect(moment(10, 8, 0), from);
    expect(moment(24, 23, 59), DateTime(2026, 12, 24, 15, 29));
  });

  testWidgets('one thing comes back alone: from the trash, or an earlier version', (tester) async {
    await open(tester, then);
    await tester.tap(find.widgetWithText(TextButton, 'Restore').first); // changed.txt, before gone.txt
    await tester.pumpAndSettle();
    expect(asked.where((a) => a.contains('/versions/v1/restore')), hasLength(1));
    await tester.tap(find.widgetWithText(TextButton, 'Restore').last);
    await tester.pumpAndSettle();
    expect(asked.where((a) => a.startsWith('POST /trash/gone/restore')), hasLength(1));
    expect(asked.where((a) => a.contains('rollback')), isEmpty);
  });

  testWidgets('back goes up a folder, and only then away', (tester) async {
    await open(tester, then);
    await tester.tap(find.text('Deep'));
    await tester.pumpAndSettle();
    expect(find.text('inside.txt'), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('gone.txt'), findsOneWidget);
    await tester.binding.handlePopRoute();
    await tester.pumpAndSettle();
    expect(find.text('Behind'), findsOneWidget);
  });

  testWidgets('all of it goes back only after what it does was shown and a yes', (tester) async {
    await open(tester, then);
    await tester.tap(find.byKey(const ValueKey('rewind-all')));
    await tester.pumpAndSettle();
    final at = DateTime(2026, 12, 20, 14, 5).millisecondsSinceEpoch;
    List<String> rolled() => [for (final a in asked) if (a.contains('rollback')) a];
    expect(rolled(), ['POST /nodes/docs/rollback {"at":$at,"apply":false}']);
    expect(find.textContaining('Newer items moved to the trash: 3'), findsOneWidget);
    expect(find.textContaining('Deleted items brought back: 1'), findsOneWidget);
    expect(find.textContaining('1 files were changed outside KeptBox'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(rolled(), hasLength(1), reason: 'no is no');
    await tester.tap(find.byKey(const ValueKey('rewind-all')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Go back'));
    await tester.pumpAndSettle();
    expect(rolled().last, 'POST /nodes/docs/rollback {"at":$at,"apply":true}');
    expect(find.text('Behind'), findsOneWidget, reason: 'the files as they are now');
  });

  testWidgets('what the server says is shown, and asked again', (tester) async {
    fails = true;
    await open(tester, (app) => RewindScreen(app: app, at: ('docs', 'Docs')));
    expect(find.text('The server says no'), findsOneWidget);
    fails = false;
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.byType(RewindCalendar), findsOneWidget);
  });

  for (final shared in [false, true]) {
    testWidgets('an open folder ${shared ? 'shared with me does not have' : 'has'} it in its own menu', (tester) async {
      await open(tester, (app) => FilesScreen(api: app.api, app: app, folderId: 'docs', title: 'Docs', inShared: shared));
      await tester.tap(find.byKey(const ValueKey('folder-more')));
      await tester.pumpAndSettle();
      expect(find.text('Show hidden files'), findsOneWidget);
      expect(find.text('Go back to a date…'), shared ? findsNothing : findsOneWidget);
      if (shared) return;
      await tester.tap(find.text('Go back to a date…'));
      await tester.pumpAndSettle();
      expect(asked.last, 'GET /me/rewind?folder=docs');
    });
  }

  testWidgets('it is in a folder\'s own sheet, not in a file\'s nor in one shared with me', (tester) async {
    late BuildContext at;
    final app = await open(tester, (app) => Builder(builder: (c) {
          at = c;
          return const Scaffold();
        }));
    Future<int> offered(Node n, {bool shared = false}) async {
      showFileSheet(at, app.api, n, app: app, inShared: shared, trash: () async {});
      await tester.pumpAndSettle();
      final n0 = find.byKey(const ValueKey('sheet-rewind'), skipOffstage: false).evaluate().length;
      Navigator.pop(at);
      await tester.pumpAndSettle();
      return n0;
    }

    expect(await offered(docs), 1);
    expect(await offered(docs, shared: true), 0);
    expect(await offered(Node.fromJson(node('same', 'same.txt'))), 0);
  });
}
