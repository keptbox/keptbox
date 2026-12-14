import 'dart:async';
import 'dart:convert';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:keptbox/pictures.dart';

final _pixel = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

/// A server that answers when told to, and knows who hung up.
class _Server extends http.BaseClient {
  final asked = <String>[], left = <String>[];
  final _open = <String, Completer<http.StreamedResponse>>{};

  @override
  Future<http.StreamedResponse> send(http.BaseRequest request) {
    final name = request.url.pathSegments.last, answer = Completer<http.StreamedResponse>();
    asked.add(name);
    _open[name] = answer;
    (request as http.AbortableRequest).abortTrigger!.then((_) {
      if (answer.isCompleted) return;
      left.add(name);
      answer.completeError(http.RequestAbortedException(request.url));
    });
    return answer.future;
  }

  void answer(String name, {int status = 200, String type = 'image/png'}) => _open.remove(name)!.complete(http.StreamedResponse(Stream.value(_pixel), status, headers: {'content-type': type}));
}

void main() {
  late _Server server;
  late Map<String, Uint8List> kept;
  late PictureLine line;
  setUp(() {
    server = _Server();
    kept = {};
    line = PictureLine(atOnce: 2, find: (k) async => kept[k], keep: (k, _, b) async => kept[k] = b, client: server);
  });
  PictureFetch of(String k) => line.of(k, () => ('https://k/$k', const {}));
  ServerPicture picture(String k) => ServerPicture(line, k, () => ('https://k/$k', const {}));
  Future<void> settle() => Future<void>.delayed(const Duration(milliseconds: 5));

  test('what was asked for last goes first, and what was scrolled past is never fetched', () async {
    for (final k in ['a', 'b', 'c', 'd', 'e']) {
      of(k).look();
    }
    await settle();
    final first = server.asked.toList();
    expect(first, hasLength(2));
    final waits = ['a', 'b', 'c', 'd', 'e'].where((k) => !first.contains(k)).toList();
    of(waits[1]).leave();
    server.answer(first[0]);
    await settle();
    expect(server.asked.last, waits[2], reason: 'the last asked for');
    server.answer(first[1]);
    await settle();
    expect(server.asked.last, waits[0]);
    server.answer(waits[2]);
    server.answer(waits[0]);
    await settle();
    expect(server.asked, hasLength(4), reason: '${waits[1]} was left');
    // Back on screen: now it goes.
    of(waits[1]).look();
    await settle();
    expect(server.asked.last, waits[1]);
  });

  test('what nobody looks at any more makes room, and comes when looked at again', () async {
    final a = of('a')..look(), b = of('b')..look();
    await settle();
    a.leave();
    expect(server.left, isEmpty, reason: 'nobody waits: it may as well arrive');
    of('c').look();
    await settle();
    expect(server.left, ['a']);
    expect(server.asked, ['a', 'b', 'c']);
    a.look();
    server.answer('b');
    await settle();
    expect(server.asked, ['a', 'b', 'c', 'a']);
    server.answer('a');
    expect(await a.bytes, _pixel);
    expect(await b.bytes, _pixel);
    expect(kept.keys, containsAll(['a', 'b']));
  });

  test('ahead of need: after what is on screen, with half of the places, and the newest word counts', () async {
    line.ahead([picture('x'), picture('y')]);
    await settle();
    expect(server.asked, ['x']);
    of('a').look();
    await settle();
    expect(server.asked, ['x', 'a'], reason: 'a place was free for it');
    line.ahead([picture('z')]);
    server.answer('a');
    server.answer('x');
    await settle();
    expect(server.asked, ['x', 'a', 'z'], reason: 'y is not near any more');
  });

  test('what is on the phone asks nobody; what is no picture is not kept', () async {
    kept['a'] = _pixel;
    final a = of('a')..look();
    expect(await a.bytes, _pixel);
    expect(server.asked, isEmpty);
    final b = of('b')..look();
    await settle();
    server.answer('b', type: 'text/html');
    await expectLater(b.bytes, throwsA(isA<PictureFailed>()));
    expect(kept.keys, ['a']);
  });

  test('a picture forgotten while on its way is not kept', () async {
    of('a').look();
    await settle();
    line.forget('a');
    server.answer('a');
    await settle();
    expect(kept, isEmpty);
  });

  test('the address is asked for when it is fetched', () async {
    var at = 'home';
    final a = line.of('a', () => ('https://k/$at', const {}));
    of('b').look();
    of('c').look();
    await settle();
    a.look();
    await settle();
    at = 'away';
    server.answer('b');
    await settle();
    expect(server.asked.last, 'away');
  });

  testWidgets('a tile that leaves the screen leaves the line, and gets its picture when it comes back', (tester) async {
    addTearDown(() => imageCache.clear());
    Widget page(List<String> keys) => Directionality(textDirection: TextDirection.ltr, child: Column(children: [for (final k in keys) Image(key: ValueKey(k), image: ResizeImage(picture(k), width: 1), width: 10, height: 10)]));
    await tester.pumpWidget(page(['a', 'b', 'c']));
    await tester.pump();
    expect(server.asked, ['a', 'b']);
    expect(line.waiting, 1);
    await tester.pumpWidget(page(['a', 'b']));
    expect(line.waiting, 0);
    await tester.pumpWidget(page(['b', 'c']));
    await tester.pump();
    expect(server.left, ['a']);
    expect(server.asked, ['a', 'b', 'c']);
    await tester.runAsync(() async {
      server.answer('c');
      await Future<void>.delayed(const Duration(milliseconds: 100));
    });
    await tester.pump();
    expect(tester.widget<RawImage>(find.descendant(of: find.byKey(const ValueKey('c')), matching: find.byType(RawImage))).image, isNotNull);
    server.answer('b');
    await tester.pump();
  });
}
