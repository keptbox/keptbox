import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/phone_match.dart';
import 'package:keptbox/screens/sections.dart';
import 'package:keptbox/ui/theme.dart';

class _Match extends PhoneMatch {
  final byHand = <bool>[];
  bool _ran = false;
  @override
  bool get ran => _ran;
  @override
  Future<void> run(Api api, {bool byHand = false}) async {
    this.byHand.add(byHand);
    going = true;
    done = 3;
    total = 9;
    notifyListeners();
  }

  void ends({int found = 0, int other = 0, bool failed = false}) {
    going = false;
    _ran = true;
    this.found = found;
    this.other = other;
    this.failed = failed;
    notifyListeners();
  }
}

Widget _app(Widget home) => MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: home);

Map<String, dynamic> _copy(String id, String name, String folder, {int size = 1024}) => {
      'folder': folder,
      'node': {'id': id, 'parent_id': 'p', 'name': name, 'kind': 'file', 'size': size, 'mime': 'text/plain', 'mtime': 0, 'rev': 1},
    };

Map<String, dynamic> _group(int i) => {
      'size': 1024,
      'wasted_bytes': 1024,
      'copies': [_copy('g$i-a', 'file-$i.txt', ''), _copy('g$i-b', 'file-$i-copy.txt', 'Old')],
    };

http.Response _me(String id) => http.Response(jsonEncode({'user': {'id': id, 'username': 'alice'}, 'root_id': 'root'}), 200);

void main() {
  test('background cleaning API calls status, start, stop, paging and handles 409/404', () async {
    final seen = <String>[];
    var running = false;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      seen.add('${r.method} ${r.url.path}${r.url.hasQuery ? '?${r.url.query}' : ''}');
      if (r.url.path == '/api/v1/me/duplicates') {
        return http.Response(jsonEncode({'groups': [_group(0)], 'total_groups': 250, 'wasted_bytes': 250 * 1024}), 200);
      }
      if (r.url.path == '/api/v1/me/duplicates/cleaning') {
        if (r.method == 'GET') {
          return http.Response(
              jsonEncode({
                'job': running
                    ? {'state': 'running', 'total_groups': 250, 'done_groups': 50, 'trashed': 50, 'freed_bytes': 51200, 'skipped_groups': 0, 'refused_count': 0, 'refused': [], 'started_at': 10}
                    : null,
              }),
              200);
        }
        if (r.method == 'POST') {
          if (running) {
            return http.Response(jsonEncode({'error': {'code': 'clean_running', 'message': 'cleaning up extra copies is already running; wait for it or stop it'}}), 409);
          }
          running = true;
          return http.Response(
              jsonEncode({
                'job': {'state': 'running', 'total_groups': 250, 'done_groups': 0, 'trashed': 0, 'freed_bytes': 0, 'skipped_groups': 0, 'refused_count': 0, 'refused': [], 'started_at': 10},
              }),
              202);
        }
        if (r.method == 'DELETE') {
          running = false;
          return http.Response('', 204);
        }
      }
      return http.Response('', 404);
    }));

    expect(await api.duplicateCleaningStatus(), isNull);
    final page = await api.duplicates(offset: 200, limit: 50);
    expect(page.total, 250);
    final started = await api.startDuplicateCleaning(account: 'alice-id', keep: ['g0-b']);
    expect(started?.running, isTrue);
    expect(started?.totalGroups, 250);
    // Second start while running raises 409 ApiError (not swallowed).
    await expectLater(api.startDuplicateCleaning(account: 'alice-id'), throwsA(isA<ApiError>().having((e) => e.status, 'status', 409)));
    final mid = await api.duplicateCleaningStatus();
    expect(mid?.doneGroups, 50);
    expect(mid?.freedBytes, 51200);
    await api.stopDuplicateCleaning();
    expect(await api.duplicateCleaningStatus(), isNull);
    expect(seen, contains('GET /api/v1/me/duplicates?offset=200&limit=50'));

    // Older server without /me/duplicates/cleaning returns null cleanly.
    final oldApi = Api('https://k', token: 't', client: MockClient((r) async => http.Response('', 404)));
    expect(await oldApi.duplicateCleaningStatus(), isNull);
    expect(await oldApi.startDuplicateCleaning(account: 'alice-id'), isNull);
  });

  testWidgets('Clean up compares the photos of this phone with the server when asked, and says how it goes', (tester) async {
    final match = PhoneMatch.instance = _Match();
    addTearDown(() => PhoneMatch.instance = PhoneMatch());
    final api = Api('https://k', token: 't', client: MockClient((r) async => r.url.path.endsWith('/me') ? _me('alice-id') : http.Response('', 404)));
    await tester.pumpWidget(_app(CleanupScreen(api: api)));
    await tester.pumpAndSettle();
    final row = find.text('Find photos that are in both places');
    expect(find.text('Each is then shown once, as backed up. Nothing is uploaded.'), findsOneWidget);
    await tester.tap(row);
    await tester.pump();
    expect(match.byHand, [true]);
    expect(find.text('Comparing with your server: 3 of 9'), findsOneWidget);
    await tester.tap(row);
    await tester.pump();
    expect(match.byHand, [true], reason: 'one at a time');
    match.ends(found: 7, other: 2);
    await tester.pumpAndSettle();
    expect(find.text('7 found · 2 are as large as a file on the server but not the same'), findsOneWidget);
    match.ends(failed: true);
    await tester.pumpAndSettle();
    expect(find.text('Could not compare now. Try again later.'), findsOneWidget);
  });

  testWidgets('CleanupScreen shows real count above 200, background progress, and Stop button', (tester) async {
    tester.view.physicalSize = const Size(420, 3000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    var state = 'none';
    var stopped = false;
    var attempts = 0;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/me')) return _me('alice-id');
      if (r.url.path.endsWith('/me/duplicates')) {
        return http.Response(
            jsonEncode({
              'groups': [for (var i = 0; i < 20; i++) _group(i)],
              'total_groups': 250,
              'wasted_bytes': 250 * 1024,
            }),
            200);
      }
      if (r.url.path.endsWith('/me/duplicates/cleaning')) {
        if (r.method == 'GET') {
          final job = state == 'none'
              ? null
              : {
                  'state': state,
                  'total_groups': 250,
                  'done_groups': 120,
                  'trashed': 120,
                  'freed_bytes': 120 * 1024,
                  'skipped_groups': 0,
                  'refused_count': 0,
                  'refused': [],
                  'started_at': 1000,
                  if (state != 'running') 'finished_at': 2000,
                };
          return http.Response(jsonEncode({'job': job}), 200);
        }
        if (r.method == 'POST') {
          expect(jsonDecode(r.body)['account'], 'alice-id');
          state = 'running';
          return http.Response(
              jsonEncode({
                'job': {'state': 'running', 'total_groups': 250, 'done_groups': 0, 'trashed': 0, 'freed_bytes': 0, 'skipped_groups': 0, 'refused_count': 0, 'refused': [], 'started_at': 1000},
              }),
              202);
        }
        if (r.method == 'DELETE') {
          if (++attempts == 1) return http.Response('{"error":{"code":"busy","message":"Try again"}}', 503);
          stopped = true;
          state = 'stopped';
          return http.Response('', 204);
        }
      }
      return http.Response('', 404);
    }));

    await tester.pumpWidget(_app(CleanupScreen(api: api)));
    await tester.pumpAndSettle();

    expect(find.textContaining('250 files exist more than once'), findsOneWidget);
    expect(find.text('Show more (238 left)'), findsOneWidget);

    await tester.tap(find.text('Clean up all'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move to trash'));
    await tester.pump();
    // Advance past the first 400ms poll so progress updates to 120 of 250 groups.
    await tester.pump(const Duration(milliseconds: 450));
    await tester.pump();

    expect(find.byKey(const ValueKey('duplicates-cleaning')), findsOneWidget);
    expect(find.textContaining('120 of 250 groups'), findsOneWidget);
    expect(find.textContaining('freed'), findsOneWidget);

    await tester.tap(find.text('Stop'));
    await tester.pump();
    await tester.pump(const Duration(milliseconds: 100));
    expect(attempts, 1);
    expect(find.text('Stop'), findsOneWidget);
    expect(find.text('Stopping…'), findsNothing);
    await tester.tap(find.text('Stop'));
    await tester.pumpAndSettle();
    expect(attempts, 2);
    expect(stopped, isTrue);
    expect(find.byKey(const ValueKey('duplicates-cleaning')), findsNothing);
    expect(find.byKey(const ValueKey('duplicates-result')), findsOneWidget);
    expect(find.textContaining('120 of 250 groups'), findsOneWidget);
  });

  testWidgets('CleanupScreen resumes showing an already-running server job and finishes with refusals reported', (tester) async {
    tester.view.physicalSize = const Size(420, 3000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);

    var polls = 0;
    var remaining = [_group(0)];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/me')) return _me('alice-id');
      if (r.url.path.endsWith('/me/duplicates')) {
        return http.Response(jsonEncode({'groups': remaining, 'total_groups': remaining.length, 'wasted_bytes': remaining.length * 1024}), 200);
      }
      if (r.url.path.endsWith('/me/duplicates/cleaning')) {
        polls++;
        if (polls == 1) {
          return http.Response(
              jsonEncode({
                'job': {'state': 'running', 'total_groups': 3, 'done_groups': 1, 'trashed': 1, 'freed_bytes': 1024, 'skipped_groups': 0, 'refused_count': 0, 'refused': [], 'started_at': 1000},
              }),
              200);
        }
        remaining = [];
        return http.Response(
            jsonEncode({
              'job': {
                'state': 'done',
                'total_groups': 3,
                'done_groups': 3,
                'trashed': 2,
                'freed_bytes': 2048,
                'skipped_groups': 1,
                'refused_count': 1,
                'refused': [{'id': 'g2-b', 'code': 'not_same', 'message': 'this is not the same as the one kept, byte for byte; it was not moved'}],
                'started_at': 1000,
                'finished_at': 2000,
              },
            }),
            200);
      }
      return http.Response('', 404);
    }));

    await tester.pumpWidget(_app(CleanupScreen(api: api)));
    await tester.pump();
    await tester.pump();

    expect(find.byKey(const ValueKey('duplicates-cleaning')), findsOneWidget);
    expect(find.textContaining('1 of 3 groups'), findsOneWidget);

    await tester.pump(const Duration(milliseconds: 650));
    await tester.pumpAndSettle();

    expect(find.byKey(const ValueKey('duplicates-cleaning')), findsNothing);
    expect(find.text('No two of your files are the same.'), findsOneWidget);
    expect(find.byKey(const ValueKey('duplicates-result')), findsOneWidget);
    expect(
      find.descendant(
        of: find.byKey(const ValueKey('duplicates-result')),
        matching: find.textContaining('1 kept: this is not the same as the one kept'),
      ),
      findsOneWidget,
    );
    expect(find.textContaining('2 moved to the trash'), findsOneWidget);
  });
  Future<void> open(WidgetTester tester, Future<http.Response> Function(http.Request) respond) async {
    tester.view.physicalSize = const Size(420, 3000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = Api('https://k', token: 't', client: MockClient(respond));
    await tester.pumpWidget(_app(CleanupScreen(api: api)));
    await tester.pumpAndSettle();
  }

  Future<void> cleanAll(WidgetTester tester) async {
    await tester.tap(find.text('Clean up all'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move to trash'));
    await tester.pumpAndSettle();
  }

  http.Response page(List<Map<String, dynamic>> groups, {int? total}) =>
      http.Response(jsonEncode({'groups': groups, 'total_groups': total ?? groups.length, 'wasted_bytes': 1024 * (total ?? groups.length)}), 200);

  testWidgets('account change refuses the old list and reloads before another start', (tester) async {
    var changed = false;
    final starts = <String>[];
    await open(tester, (r) async {
      if (r.url.path.endsWith('/me')) return _me(changed ? 'new' : 'original');
      if (r.url.path.endsWith('/duplicates')) return page([_group(changed ? 2 : 1)]);
      if (r.method == 'POST') {
        starts.add(jsonDecode(r.body)['account']);
        return http.Response('{"error":{"code":"account_changed","message":"account changed"}}', 409);
      }
      return http.Response('', 404);
    });
    expect(find.text('file-1.txt'), findsOneWidget);
    changed = true;
    await cleanAll(tester);
    expect(starts, ['original']);
    expect(find.text('Another account signed in. Reloading the list.'), findsOneWidget);
    expect(find.text('file-2.txt'), findsOneWidget);
    expect(find.text('file-1.txt'), findsNothing);
    await cleanAll(tester);
    expect(starts, ['original', 'new']);
  });

  testWidgets('missing cleanup endpoints never fall back to ordinary trash', (tester) async {
    final writes = <String>[];
    await open(tester, (r) async {
      if (r.url.path.endsWith('/me')) return _me('alice-id');
      if (r.url.path.endsWith('/duplicates')) return page([_group(0)]);
      if (r.method != 'GET') writes.add('${r.method} ${r.url.path}');
      return http.Response('{"error":{"code":"not_found","message":"not found"}}', 404);
    });
    await cleanAll(tester);
    expect(writes, ['POST /api/v1/me/duplicates/cleaning', 'POST /api/v1/me/duplicates/clean']);
    expect(find.text('Update the server to clean up extra copies'), findsOneWidget);
    expect(find.text('file-0.txt'), findsOneWidget);
  });

  testWidgets('Show more cleans only the selected page two copies', (tester) async {
    Object? sent;
    await open(tester, (r) async {
      if (r.url.path.endsWith('/me')) return _me('alice-id');
      if (r.url.path.endsWith('/duplicates')) {
        return page(r.url.queryParameters['offset'] == '200' ? [_group(200)] : List.generate(200, _group), total: 201);
      }
      if (r.url.path.endsWith('/clean')) {
        sent = jsonDecode(r.body);
        return http.Response('{"trashed":["g200-a"],"refused":[]}', 200);
      }
      return http.Response('', 404);
    });
    for (var shown = 12; shown < 201; shown += 12) {
      final more = find.text('Show more (${201 - shown} left)');
      await tester.scrollUntilVisible(more, 800);
      await tester.pumpAndSettle();
      await tester.tap(more);
      await tester.pumpAndSettle();
    }
    final file = find.text('file-200.txt');
    await tester.scrollUntilVisible(file, 800);
    await tester.pumpAndSettle();
    await tester.tap(file);
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Keep file-200-copy.txt in Old'));
    await tester.pump();
    await tester.tap(find.text('Trash the other one'));
    await tester.pumpAndSettle();
    expect(sent, {
      'groups': [
        {'keep': 'g200-b', 'remove': [{'id': 'g200-a', 'rev': 1}]}
      ]
    });
  });

  testWidgets('the session error alone explains a stopped run, even with moves and refusals', (tester) async {
    const reason = 'the session that started the clean-up has ended';
    var running = true;
    await open(tester, (r) async {
      if (r.url.path.endsWith('/me')) return _me('alice-id');
      if (r.url.path.endsWith('/duplicates')) return page([_group(1)]);
      if (r.url.path.endsWith('/cleaning')) {
        return http.Response(jsonEncode({'job': {
          'state': running ? 'running' : 'stopped', 'total_groups': 3, 'done_groups': 2,
          'trashed': 1, 'freed_bytes': 1024, 'refused_count': 1,
          'refused': [{'id': 'x', 'code': 'not_same', 'message': 'different'}],
          if (!running) 'finished_at': 2000, if (!running) 'error': reason,
        }}), 200);
      }
      return http.Response('', 404);
    });
    running = false;
    await tester.pump(const Duration(milliseconds: 650));
    await tester.pumpAndSettle();
    expect(find.text(reason), findsOneWidget);
    expect(find.textContaining('moved to the trash'), findsNothing);
    expect(find.textContaining('1 kept'), findsNothing);
    expect(find.textContaining('Last clean-up stopped'), findsNothing);
  });
}
