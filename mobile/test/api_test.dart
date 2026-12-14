import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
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
