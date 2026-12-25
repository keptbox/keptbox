import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/chores.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/transfers_screen.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show messenger, navigator;
import 'package:keptbox/works.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// A server that goes on by itself with what is asked: how far it is, and how it ends, are the test's.
class _Server {
  final asked = <String>[];
  Map<String, dynamic>? work;
  Map<String, dynamic> end = {};
  Completer<void>? slow; // the list of works waits for it
  bool away = false;

  late final api = Api('https://k', token: 't', client: MockClient((r) async {
    final path = r.url.path.replaceFirst('/api/v1', '');
    asked.add('${r.method} $path');
    if (away) throw http.ClientException('no way there');
    http.Response said(Object body, [int status = 200]) => http.Response.bytes(utf8.encode(jsonEncode(body)), status);
    switch ('${r.method} $path') {
      case 'POST /nodes/move' || 'POST /nodes/copy':
        final b = jsonDecode(r.body) as Map;
        if (b['background'] != true) return said({'error': {'code': 'bad', 'message': 'not in the background'}}, 400);
        final copy = path.endsWith('copy');
        work = {'id': 'w1', 'kind': copy ? 'copy' : 'move', 'state': 'running', 'items': (b[copy ? 'ids' : 'items'] as List).length, 'parent_id': b['parent_id'], 'folder': 'Films', 'started_at': DateTime.now().millisecondsSinceEpoch, 'files': 2, 'done_files': 1, 'bytes': 4000, 'done_bytes': 1000};
        return said({'work': work}, 202);
      case 'GET /me/work':
        final now = work == null ? null : {...work!};
        if (slow != null) await slow!.future;
        return said({'items': [?now]});
      case 'GET /me/work/w1':
        return said({'work': work, ...end});
      case 'DELETE /me/work/w1':
        work!['state'] = 'stopped';
        end = {'moved': [], 'refused': []};
        return http.Response('', 204);
    }
    return said({'items': [], 'moved': [], 'refused': []});
  }));
}

Node _file(String id, {String parent = 'p1'}) => Node.fromJson({'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'rev': 1, 'mtime': 0, 'parent_id': parent});

void main() {
  late _Server server;
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    ServerWorks.instance = ServerWorks();
    server = _Server();
  });
  tearDown(() => ServerWorks.instance.clear());

  Future<BuildContext> page(WidgetTester tester, {Widget? home}) async {
    late BuildContext place;
    await tester.pumpWidget(MaterialApp(
      navigatorKey: navigator,
      scaffoldMessengerKey: messenger,
      theme: themeOf(KB.dark, Brightness.dark),
      builder: (_, child) => Stack(children: [child!, const TransferBar()]),
      home: home ?? Scaffold(body: Builder(builder: (c) {
        place = c;
        return const SizedBox();
      })),
    ));
    if (home != null) place = tester.element(find.byWidget(home));
    return place;
  }

  Future<void> seconds(WidgetTester tester, int n) async {
    for (var i = 0; i < n * 4; i++) {
      await tester.pump(const Duration(milliseconds: 250));
    }
  }

  /// The message goes: the bar of the next test would stay under it.
  Future<void> quiet(WidgetTester tester) async {
    messenger.currentState!.removeCurrentSnackBar();
    await seconds(tester, 1);
  }

  testWidgets('a long move to another disk is seen in the bar, and its end is said on another page too, with Undo', (tester) async {
    final place = await page(tester);
    unawaited(carry(place, server.api, [_file('a'), _file('b')], 'films'));
    await seconds(tester, 1);
    expect(find.text('Moving to “Films”'), findsOneWidget);
    expect(find.text('25%'), findsOneWidget);
    server.work!['done_bytes'] = 3000;
    await seconds(tester, 2);
    expect(find.text('75%'), findsOneWidget);
    // The page it was begun on is left meanwhile.
    unawaited(navigator.currentState!.pushReplacement(MaterialPageRoute(builder: (_) => const Scaffold(body: Text('Elsewhere')))));
    await seconds(tester, 1);
    final before = Transfers.instance.arrived.value;
    server.work!['state'] = 'done';
    server.end = {
      // On the other disk they are new items: which of those asked for each was is said.
      'moved': [for (final id in ['a', 'b']) {'id': 'new-$id', 'was': id, 'name': '$id.jpg', 'kind': 'file', 'size': 1, 'rev': 7, 'mtime': 0, 'parent_id': 'films'}],
      'refused': [],
    };
    await seconds(tester, 2);
    expect(find.text('Moved 2 items'), findsOneWidget);
    expect(find.text('Moving to “Films”'), findsNothing);
    expect(Transfers.instance.arrived.value, before + 1);
    expect(ServerWorks.instance.going, isEmpty);
    await tester.tap(find.text('Undo'));
    await tester.pump();
    expect(server.asked.where((x) => x == 'POST /nodes/move'), hasLength(2));
    expect(server.work!['parent_id'], 'p1', reason: 'back to where they were');
    server.work!['state'] = 'done';
    server.end = {'moved': [], 'refused': []};
    await quiet(tester);
  });

  testWidgets('stopped from the bar: how many went is said', (tester) async {
    final place = await page(tester);
    unawaited(carry(place, server.api, [_file('a')], 'films'));
    await seconds(tester, 1);
    await tester.tap(find.descendant(of: find.byType(TransferBar), matching: find.byType(IconButton)));
    // Without the app of a signed-in person nothing is asked; with it the server is told.
    unawaited(ServerWorks.instance.stop(server.api, ServerWorks.instance.going.single));
    await seconds(tester, 1);
    expect(server.asked, contains('DELETE /me/work/w1'));
    expect(find.text('Stopped: 0 of 1 moved. The rest is where it was.'), findsOneWidget);
    await seconds(tester, 8);
    expect(find.textContaining('Stopped: '), findsNothing, reason: 'asked for: it goes by itself');
    await quiet(tester);
  });

  testWidgets('a server started again in the middle, and one not reached for a while', (tester) async {
    final place = await page(tester);
    unawaited(carry(place, server.api, [_file('a')], 'films', copy: true));
    await seconds(tester, 1);
    server.away = true;
    await seconds(tester, 5);
    expect(find.text('Copying to “Films”'), findsOneWidget, reason: 'not reached is not over');
    server
      ..away = false
      ..work = null;
    await seconds(tester, 2);
    expect(find.textContaining('Not finished: the server was started again.'), findsOneWidget);
    expect(ServerWorks.instance.going, isEmpty);
    await quiet(tester);
  });

  testWidgets('one begun while the list is on its way is not taken for lost', (tester) async {
    await page(tester);
    server.slow = Completer();
    unawaited(ServerWorks.instance.look(server.api)); // asked before it begins, answered after
    await tester.pump();
    ({ManyResult many, WorkEnd end})? r;
    unawaited(ServerWorks.instance.run(server.api, [_file('a')], 'films').then((x) => r = x));
    await tester.pump();
    server.slow!.complete();
    server.slow = null;
    await tester.pump();
    await tester.pump();
    expect(ServerWorks.instance.going, hasLength(1));
    expect(r, isNull);
    server.work!['state'] = 'done';
    server.end = {'moved': [{'id': 'a', 'name': 'a.jpg', 'kind': 'file'}], 'refused': []};
    await seconds(tester, 2);
    expect(r!.end, WorkEnd.done);
    expect(r!.many.done, {'a'});
  });

  testWidgets('one that went on while the app was closed is seen, and its end said', (tester) async {
    await page(tester);
    final over = <ServerWork>[];
    ServerWorks.instance.over = over.add;
    server.work = {'id': 'w1', 'kind': 'copy', 'state': 'running', 'items': 3, 'parent_id': 'films', 'folder': 'Films', 'started_at': 1, 'files': 0, 'bytes': 0};
    await ServerWorks.instance.look(server.api);
    await tester.pump();
    expect(find.text('Copying to “Films”'), findsOneWidget);
    server.work!.addAll({'state': 'done', 'went': 3});
    await seconds(tester, 2);
    expect(over.single.went, 3);
    expect(find.text('Copying to “Films”'), findsNothing);
  });

  testWidgets('one begun here that ended while the app was closed: its end is said once, when it is opened again', (tester) async {
    final place = await page(tester);
    unawaited(carry(place, server.api, [_file('a')], 'films'));
    await seconds(tester, 1);
    // Closed, and opened again: only what is written down is left.
    final prefs = await SharedPreferences.getInstance(), written = prefs.getStringList('works-begun')!;
    expect(written, ['w1']);
    ServerWorks.instance.clear();
    await seconds(tester, 1);
    expect(prefs.getStringList('works-begun'), isNull, reason: 'signed out: nothing is left');
    await prefs.setStringList('works-begun', written);
    final over = <ServerWork>[];
    ServerWorks.instance.over = over.add;
    server.work!.addAll({'state': 'done', 'went': 1});
    await ServerWorks.instance.look(server.api);
    expect(over.single.went, 1);
    await ServerWorks.instance.look(server.api);
    expect(over, hasLength(1));
    // What another phone began and was over before is not this one's to say.
    server.work!['id'] = 'w9';
    await ServerWorks.instance.look(server.api);
    expect(over, hasLength(1));
  });

  testWidgets('among the jobs: how much, how long still, and Stop', (tester) async {
    server.work = {'id': 'w1', 'kind': 'move', 'state': 'running', 'items': 3, 'parent_id': 'films', 'folder': 'Films', 'started_at': DateTime.now().millisecondsSinceEpoch - 60000, 'files': 4, 'done_files': 1, 'bytes': 4000000, 'done_bytes': 1000000};
    await ServerWorks.instance.look(server.api);
    await page(tester, home: const TransfersScreen());
    await tester.pump(const Duration(milliseconds: 300));
    expect(find.text('1 active task'), findsOneWidget);
    expect(find.text('Moving to “Films”'), findsOneWidget);
    expect(find.textContaining(' / 3.8 MB · About '), findsOneWidget);
    expect(find.byTooltip('Stop'), findsOneWidget);
    ServerWorks.instance.clear();
    await tester.pump();
    expect(find.text('Nothing here'), findsOneWidget);
  });

  testWidgets('a copy that is over at once: said, and Undo puts the copy in the trash; what was not copied is said', (tester) async {
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add('${r.method} ${r.url.path} ${r.body}');
      return http.Response(r.url.path.endsWith('/copy')
          ? '{"copied":[{"id":"c1","name":"a.jpg","kind":"file","rev":4}],"refused":[{"id":"b","code":"not_found","message":"no such file"}]}'
          : '{"trashed":["c1"],"refused":[]}', 200);
    }));
    final place = await page(tester);
    unawaited(carry(place, api, [_file('a'), _file('b')], 'films', copy: true));
    await seconds(tester, 1);
    expect(find.text('Copied 1 item\n1 not copied: no such file'), findsOneWidget);
    await tester.tap(find.text('Undo'));
    await seconds(tester, 1);
    expect(asked.last, 'POST /api/v1/nodes/trash {"items":[{"id":"c1","rev":4}]}');
    await quiet(tester);
  });

  testWidgets('what was said of the last one makes room for the next one, begun here or not', (tester) async {
    final place = await page(tester);
    say(place, '1 not moved: an item with this name already exists', kind: Notice.error, long: true);
    await seconds(tester, 1);
    unawaited(carry(place, server.api, [_file('a')], 'films'));
    await seconds(tester, 1);
    expect(find.textContaining('1 not moved'), findsNothing);
    expect(find.text('Moving to “Films”'), findsOneWidget);
    server.work = null;
    await seconds(tester, 2);
    await quiet(tester);

    // One that begins by itself does not take a message away before it is read.
    say(place, '1 not moved: an item with this name already exists', kind: Notice.error, long: true);
    await seconds(tester, 2);
    final item = Transfer('film.mp4', 100);
    addTearDown(() => Transfers.instance.items.clear());
    Transfers.instance.items.add(item);
    Transfers.instance.notifyListeners(); // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
    await seconds(tester, 2);
    expect(find.textContaining('1 not moved'), findsOneWidget);
    await seconds(tester, 8);
    final next = Transfer('film2.mp4', 100);
    Transfers.instance.items.add(next);
    Transfers.instance.notifyListeners(); // ignore: invalid_use_of_protected_member, invalid_use_of_visible_for_testing_member
    await seconds(tester, 2);
    expect(find.textContaining('1 not moved'), findsNothing);
    expect(find.text('0% +1'), findsOneWidget);
  });

  test('a server from before copies one by one, seen among the jobs', () async {
    final asked = <String>[];
    final kinds = <ChoreKind>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path == '/api/v1/nodes/copy') return http.Response('Method Not Allowed\n', 405);
      asked.add('${r.method} ${r.url.path}');
      kinds.addAll(Chores.instance.going.map((x) => x.kind));
      return http.Response('{"id":"x","name":"x","kind":"file"}', 201);
    }));
    final r = await ServerWorks.instance.run(api, [_file('a'), _file('b')], 'films', copy: true);
    expect(r.many.done, {'a', 'b'});
    expect(kinds, everyElement(ChoreKind.copy));
    expect(kinds, hasLength(2));
    expect(asked, ['POST /api/v1/nodes/a/copy', 'POST /api/v1/nodes/b/copy']);
    expect(Chores.instance.going, isEmpty);
  });
}
