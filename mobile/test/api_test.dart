import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/ui/widgets.dart' show formatDuration;

http.Response json(Object body, [int status = 200, Map<String, String> headers = const {}]) =>
    http.Response(jsonEncode(body), status, headers: {'content-type': 'application/json', ...headers});

/// A fake tus server keeping what it got, which can break on request.
class FakeTus {
  final data = BytesBuilder();
  int patches = 0;
  bool Function(int patch)? breakOn;
  int? keepOnly;

  MockClient get client => MockClient((r) async {
        if (r.method == 'POST') return http.Response('', 201, headers: {'location': '/api/v1/uploads/u1'});
        if (r.method == 'HEAD') return http.Response('', 200, headers: {'upload-offset': '${data.length}'});
        expect(int.parse(r.headers['Upload-Offset']!), data.length, reason: 'sent from the wrong offset');
        patches++;
        if (breakOn?.call(patches) ?? false) throw http.ClientException('connection reset');
        final bytes = r.bodyBytes;
        data.add(keepOnly != null && patches == 1 ? bytes.sublist(0, keepOnly) : bytes);
        return http.Response('', 204, headers: {'upload-offset': '${data.length}', if (data.length == size) 'kept-node-id': 'n1'});
      });
  int size = 0;
}

void main() {
  test('addresses are tidied', () {
    expect(Api.normalize(' kept.example.com/ '), 'https://kept.example.com');
    expect(Api.normalize('http://192.168.1.5:8080//'), 'http://192.168.1.5:8080');
  });

  test('signing in keeps the session as a token, and sends it after', () async {
    final seen = <String?>[];
    final api = Api('https://k.example', client: MockClient((r) async {
      seen.add(r.headers['Authorization']);
      if (r.url.path.endsWith('/auth/login')) {
        expect(jsonDecode(r.body)['password'], 'pw');
        return json({'user': {'username': 'alice'}, 'root_id': 'root'}, 200, {'set-cookie': 'kept_session=abc123; Path=/; HttpOnly'});
      }
      return json({'items': []});
    }));
    final me = await api.login('alice', 'pw');
    expect(me.rootId, 'root');
    await api.children('root');
    expect(seen, [null, 'Bearer abc123']);
  });

  test('a server error becomes its message and code', () async {
    final api = Api('https://k.example', client: MockClient((r) async => json({'error': {'code': 'totp_required', 'message': 'enter the code'}}, 401)));
    expect(() => api.login('a', 'b'), throwsA(isA<ApiError>().having((e) => e.code, 'code', 'totp_required')));
  });

  test('no connection says so', () async {
    final api = Api('https://k.example', client: MockClient((r) async => throw http.ClientException('down')));
    expect(() => api.children('x'), throwsA(isA<ApiError>().having((e) => e.status, 'status', 0)));
  });

  // A hotel's Wi-Fi, or a proxy that wants a sign-in of its own, answers in the server's place (2026-12-29).
  group('what something else says in the place of the server', () {
    final away = throwsA(isA<ApiError>().having((e) => (e.status, e.code), 'is no answer', (0, 'network')));
    const page = '<html>Log in to the Wi-Fi</html>', html = {'content-type': 'text/html; charset=utf-8'};
    final node = Node('n', 'a.txt', false, 10, 'text/plain', 1, 0);
    Api answering(http.Response Function(http.Request) how) => Api('https://k', token: 't', client: MockClient((r) async => how(r)));

    test('its page with a 200 is no answer, whatever was asked', () async {
      final api = answering((_) => http.Response(page, 200, headers: html));
      await expectLater(api.children('root'), away);
      await expectLater(api.allLinks(), away);
      await expectLater(api.trash(node), away);
      await expectLater(api.timelineMonths('images', ['2026-12']), away);
      await expectLater(api.text(node), away);
      await expectLater(api.readStart(node, 5), away);
      await expectLater(api.readRange(node, 2, 3), away);
    });

    test('being sent on to it is not a yes: nothing was done', () async {
      final api = answering((_) => http.Response('', 302, headers: {'location': 'https://login.example'}));
      await expectLater(api.trash(node), away);
      await expectLater(api.setFavorite('n', true), away);
    });

    test('a file sent waits for the server, as with one that is away', () async {
      final dir = await Directory.systemTemp.createTemp('kb'), file = File('${dir.path}/a.bin')..writeAsBytesSync([1, 2, 3]);
      addTearDown(() => dir.delete(recursive: true));
      for (final how in [http.Response(page, 200, headers: html), http.Response('', 302, headers: {'location': 'https://login.example'})]) {
        await expectLater(answering((_) => how).upload(file, 'p'), throwsA(predicate((Object e) => unreachable(e))));
      }
    });

    test('a file on its way keeps what has come, and is not made of the page', () async {
      final dir = await Directory.systemTemp.createTemp('kb'), to = File('${dir.path}/a.txt');
      addTearDown(() => dir.delete(recursive: true));
      File('${to.path}.part').writeAsStringSync('01234');
      File('${to.path}.part.tag').writeAsStringSync('"a"');
      await expectLater(answering((_) => http.Response(page, 200, headers: html)).download(node, to, resume: true), away);
      expect(File('${to.path}.part').readAsStringSync(), '01234');
      expect(to.existsSync(), isFalse);
      final whole = await answering((r) {
        expect(r.headers['range'], 'bytes=5-');
        return http.Response('56789', 206, headers: {'content-range': 'bytes 5-9/10', 'content-type': 'application/octet-stream'});
      }).download(node, to, resume: true);
      expect(whole.readAsStringSync(), '0123456789');
    });
  });

  test('a line that goes in the middle of the secure greeting is a line that went, not an address without https', () async {
    final gone = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(gone.close);
    gone.listen((s) => s.destroy());
    Future<String> code(String? token) => Api('https://127.0.0.1:${gone.port}', token: token).children('root').then((_) => '', onError: (Object e) => (e as ApiError).code);
    expect(await code('t'), 'network', reason: 'it is tried again, and a transfer waits');
    expect(await code(null), 'tls', reason: 'signing in, the address may be the reason');
  });

  group('uploads', () {
    late File file;
    late List<int> bytes;
    late Directory dir;
    setUp(() async {
      dir = await Directory.systemTemp.createTemp('kb');
      bytes = List.generate(Api.chunk * 2 + 1234, (i) => i % 251);
      file = File('${dir.path}/big.bin')..writeAsBytesSync(bytes);
    });
    tearDown(() => dir.delete(recursive: true));

    Api apiFor(FakeTus tus) {
      tus.size = bytes.length;
      return Api('https://k.example', token: 't', client: tus.client)..wait = (_) async {};
    }

    test('goes in chunks and arrives whole', () async {
      final tus = FakeTus();
      final progress = <int>[];
      expect(await apiFor(tus).upload(file, 'p', progress: (s, _) => progress.add(s)), 'n1');
      expect(tus.data.toBytes(), bytes);
      expect(tus.patches, 3);
      expect(progress.last, bytes.length);
    });

    test('a broken connection goes on from what the server has', () async {
      final tus = FakeTus()..breakOn = (n) => n == 2;
      expect(await apiFor(tus).upload(file, 'p'), 'n1');
      expect(tus.data.toBytes(), bytes);
    });

    test('a server that kept only part gets the rest', () async {
      final tus = FakeTus()..keepOnly = 1000;
      expect(await apiFor(tus).upload(file, 'p'), 'n1');
      expect(tus.data.toBytes(), bytes);
    });

    test('gives up in the end, and says so', () async {
      final tus = FakeTus()..breakOn = (_) => true;
      expect(() => apiFor(tus).upload(file, 'p'), throwsA(isA<ApiError>()));
    });
  });

  test('a download cut short leaves no file', () async {
    final dir = await Directory.systemTemp.createTemp('kb');
    final to = File('${dir.path}/a.bin');
    final api = Api('https://k.example', client: MockClient((r) async => http.Response('short', 200)));
    final n = Node('1', 'a.bin', false, 100, null, 1, 0);
    await expectLater(api.download(n, to), throwsA(isA<ApiError>()));
    expect(await to.exists(), false);
    expect(await File('${to.path}.part').exists(), false);
    await dir.delete(recursive: true);
  });

  test('names keep their letters when a reply names no charset', () async {
    final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response.bytes(utf8.encode('{"items":[{"id":"a","name":"sözleşme ğüşıöç.pdf","kind":"file"}]}'), 200, headers: {'content-type': 'application/json'})));
    expect((await api.children('root')).single.name, 'sözleşme ğüşıöç.pdf');
  });

  test('video times read as a clock', () {
    expect([for (final ms in [0, 7000, 271000, 3729000]) formatDuration(Duration(milliseconds: ms))], ['0:00', '0:07', '4:31', '1:02:09']);
  });

  test('a node knows how long a video runs, when the server says', () {
    expect(Node.fromJson({'id': 'a', 'name': 'v.mp4', 'kind': 'file', 'duration_ms': 4200}).durationMs, 4200);
    expect(Node.fromJson({'id': 'a', 'name': 'v.mp4', 'kind': 'file'}).durationMs, null);
  });

  test('confirming the app sends the password as the app, with its token, never as a page', () async {
    late http.Request seen;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      seen = r;
      return http.Response('', 204);
    }));
    await api.confirmApp('correct horse');
    expect(seen.url.path, '/api/v1/auth/app-confirm');
    expect(jsonDecode(seen.body), {'password': 'correct horse'});
    await api.confirmApp('correct horse', code: '123456');
    expect(jsonDecode(seen.body), {'password': 'correct horse', 'code': '123456'}, reason: 'with two-factor on (review A2)');
    expect(seen.headers['Authorization'], 'Bearer t');
    expect(seen.headers['User-Agent'], startsWith('KeptBox '));
    // What a browser adds would make the server take it for one (review F1).
    expect(seen.headers.keys.map((k) => k.toLowerCase()), isNot(anyOf(contains('origin'), contains('sec-fetch-site'))));
  });
}
