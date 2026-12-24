import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/photo_list.dart';

// The whole photo list kept on the phone (ADR 0069): what it shows is what the server has, read only where it changed.

class _Server {
  final months = <String, List<Map<String, dynamic>>>{}; // newest first
  final asked = <List<String>>[]; // which months were read, request by request
  int looks = 0;
  bool old = false, away = false;
  Completer<void>? hold;

  void put(String month, int count, {int rev = 1}) => months[month] = [
        for (var i = 0; i < count; i++) {'id': '$month-$i', 'parent_id': 'cam', 'name': '$i.jpg', 'kind': 'file', 'size': 10, 'mime': 'image/jpeg', 'rev': rev, 'mtime': 1000 - i},
      ];

  late final client = MockClient((r) async {
    if (away) throw http.ClientException('down');
    if (old) return http.Response('{"error":{"code":"not_found","message":"no"}}', 404);
    final want = r.url.queryParametersAll['month'];
    final all = (months.keys.toList()..sort()).reversed;
    String tag(String m) => '${jsonEncode(months[m]).hashCode}';
    if (want == null) {
      looks++;
      return http.Response(jsonEncode({'months': [for (final m in all) {'month': m, 'count': months[m]!.length, 'tag': tag(m)}]}), 200);
    }
    asked.add(want);
    final answer = jsonEncode({'months': [for (final m in all) if (want.contains(m)) {'month': m, 'count': months[m]!.length, 'tag': tag(m), 'items': months[m]}]});
    await hold?.future;
    return http.Response(answer, 200);
  });
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late _Server server;
  PhotoList list() => PhotoList(Api('https://k', token: 't', client: server.client), 'images'); // as after a new start
  List<String> ids(List<Node>? all) => [for (final n in all ?? const <Node>[]) n.id];

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('kb');
    await Offline.instance.load(dir);
    server = _Server()
      ..put('2026-12', 3)
      ..put('2026-11', 2)
      ..put('2019-01', 1);
  });
  tearDown(() => dir.delete(recursive: true));

  Future<void> written() => Offline.instance.monthsKept('timeline-images');

  test('all of it, in order; the next start has it with no connection at all', () async {
    final a = list();
    expect(await a.kept(), isNull);
    expect(await a.refresh(), true);
    expect(ids(a.all), ['2026-12-0', '2026-12-1', '2026-12-2', '2026-11-0', '2026-11-1', '2019-01-0']);
    expect(await a.refresh(), false);
    await written();
    server.away = true;
    final b = list();
    expect(ids(await b.kept()), ids(a.all));
    await expectLater(b.refresh(), throwsA(isA<ApiError>()));
    expect(ids(b.all), ids(a.all), reason: 'nothing is lost by it');
  });

  test('only a month that changed is read again', () async {
    final a = list();
    await a.refresh();
    await written();
    server
      ..asked.clear()
      ..put('2026-11', 3, rev: 2)
      ..months.remove('2019-01');
    final b = list();
    expect(await b.refresh(), true);
    expect(server.asked, [['2026-11']]);
    expect(ids(b.all), ['2026-12-0', '2026-12-1', '2026-12-2', '2026-11-0', '2026-11-1', '2026-11-2']);
    expect(b.all!.last.rev, 2);
    // Only gone, and nothing to read.
    server
      ..asked.clear()
      ..months.remove('2026-12');
    expect(await b.refresh(), true);
    expect(server.asked, isEmpty);
    expect(ids(b.all), ['2026-11-0', '2026-11-1', '2026-11-2']);
  });

  test('many months go in few requests, none with more than fits; a very big month alone', () async {
    server.months.clear();
    for (var m = 1; m <= 12; m++) {
      server.put('2025-${'$m'.padLeft(2, '0')}', 700);
    }
    server.put('2024-06', 5000);
    final a = list();
    await a.refresh();
    expect(server.asked.every((q) => q.length <= 2), true);
    expect(server.asked.length, 7);
    expect(a.all!.length, 12 * 700 + 5000);
    expect(a.all!.first.id, '2025-12-0');
    await written();
    expect((await list().kept())!.length, 12 * 700 + 5000);
  });

  test('a server from before: nothing is known, and it is not asked again', () async {
    server.old = true;
    final a = list();
    expect(await a.refresh(), false);
    expect((a.old, a.all), (true, null));
  });

  test('what goes into the locked folder is in the list no more, on the phone and in hand, with no connection too', () async {
    final a = list();
    await a.refresh();
    await written();
    server.away = true;
    await Offline.instance.unlist({'2026-12-1'});
    expect(a.all, isNull, reason: 'what was in hand is not given any more');
    expect(ids(await a.kept()), isNot(contains('2026-12-1')));
    expect(ids(await list().kept()), hasLength(5));
    expect(File('${dir.path}/listings/timeline-images.json').readAsStringSync(), isNot(contains('2026-12-1')));
    // Back again: its month is read anew though the server says the tag it had.
    server
      ..away = false
      ..asked.clear();
    await a.refresh();
    expect(server.asked, [['2026-12']]);
    expect(ids(a.all), contains('2026-12-1'));
  });

  test('an answer from before it was locked is not kept', () async {
    final a = list();
    server.hold = Completer();
    final how = a.refresh();
    while (server.asked.isEmpty) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    await Offline.instance.unlist({'2026-12-1'});
    server.months['2026-12']!.removeWhere((n) => n['id'] == '2026-12-1');
    server.hold!.complete();
    server.hold = null;
    await how;
    expect(ids(a.all), isNot(contains('2026-12-1')));
    await written();
    expect(ids(await list().kept()), isNot(contains('2026-12-1')));
  });

  test('signed out, nothing of it stays, not even what was on its way', () async {
    final a = list();
    server.hold = Completer();
    final how = a.refresh();
    while (server.asked.isEmpty) {
      await Future<void>.delayed(const Duration(milliseconds: 5));
    }
    final gone = Offline.instance.clear();
    server.away = true;
    server.hold!.complete();
    await expectLater(how, throwsA(isA<ApiError>()));
    await gone;
    expect(await list().kept(), isNull);
  });

  test('a broken file is as none', () async {
    File('${dir.path}/listings/timeline-images.json')
      ..createSync(recursive: true)
      ..writeAsStringSync('[{"months":[["2026-12"');
    expect(await list().kept(), isNull);
    File('${dir.path}/listings/timeline-images.json').writeAsStringSync('[1,2]');
    expect(await list().kept(), isNull);
  });
}
