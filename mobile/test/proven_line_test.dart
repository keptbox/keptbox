import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/patience.dart';
import 'package:keptbox/proven_line.dart';
import 'package:shared_preferences/shared_preferences.dart';

const key = '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f';

/// Who answers at an address: the server, or somebody who has the same address on another network.
class Place {
  late HttpServer _server;
  bool real = true;
  Future<void> Function(HttpRequest)? proof;
  final sessions = <String>[], asked = <String>[];
  int port = 0;
  String get base => 'http://127.0.0.1:$port';

  Future<void> open() async {
    _server = await HttpServer.bind(InternetAddress.loopbackIPv4, port, shared: true);
    port = _server.port;
    _server.listen((r) async {
      asked.add(r.uri.path);
      final token = r.headers.value('authorization');
      if (token != null) sessions.add('${r.method} ${r.uri.path}');
      final body = await r.fold(0, (n, part) => n + part.length);
      if (r.uri.path == '/api/v1/server/proof') {
        if (proof case final own?) return own(r);
        r.response.write(jsonEncode({'proof': real ? await proofOf(key, r.uri.queryParameters['nonce']!) : 'f' * 64}));
      } else if (r.uri.path == '/big') {
        for (var i = 0; i < 200; i++) {
          r.response.add(Uint8List(64 << 10)..fillRange(0, 64 << 10, i));
          if (i % 20 == 0) await r.response.flush();
        }
      } else if (r.uri.path == '/api/v1/server/home-key') {
        r.response.write(jsonEncode({'key': key, 'public_url': ''}));
      } else {
        r.response.write(jsonEncode({'status': 'ok', 'got': body}));
      }
      await r.response.close();
    });
  }

  /// The phone is on another network now: every connection of before is dead, and somebody else has the address.
  Future<void> taken() async {
    await _server.close(force: true);
    real = false;
    sessions.clear();
    asked.clear();
    await open();
  }
}

void main() {
  late Place place;
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    place = Place();
    await place.open();
    addTearDown(() => place._server.close(force: true));
    addTearDown(() => lineProof = null);
  });

  Future<http.Response> ask(http.Client c, String path, {String? body}) {
    final to = Uri.parse('${place.base}$path'), headers = {'Authorization': 'Bearer secret'};
    return body == null ? c.get(to, headers: headers) : c.post(to, headers: headers, body: body);
  }

  test('a connection that proved itself carries all that goes over it', () async {
    final c = lineClient(() => key);
    addTearDown(c.close);
    expect(jsonDecode((await ask(c, '/x')).body)['status'], 'ok');
    expect(jsonDecode((await ask(c, '/x', body: 'y' * 3000000)).body)['got'], 3000000);
    final big = (await ask(c, '/big')).bodyBytes;
    expect((big.length, big.first, big[big.length ~/ 2], big.last), (200 * (64 << 10), 0, 100, 199));
    expect(place.asked.where((p) => p.endsWith('/proof')), hasLength(1), reason: 'the connection is kept, and asked once');
    expect(await Future.wait([for (var i = 0; i < 20; i++) ask(c, '/x').then((r) => r.statusCode)]), everyElement(200));
  });

  test('on another network the session goes to nobody, also in the middle of a backup', () async {
    final c = lineClient(() => key);
    addTearDown(c.close);
    await ask(c, '/x');
    await place.taken();
    for (var i = 0; i < 3; i++) {
      await expectLater(ask(c, '/api/v1/uploads/1', body: 'a private photo'), throwsA(anyOf(isA<SocketException>(), isA<http.ClientException>())));
    }
    expect(place.asked, isNotEmpty);
    expect(place.sessions, isEmpty);
    place.real = true; // home again
    expect((await ask(c, '/x')).statusCode, 200);
  });

  for (final MapEntry(key: name, value: answer) in <String, Future<void> Function(HttpRequest)>{
    'no such thing': (r) async => (r.response..statusCode = 404).close(),
    'yes to all': (r) async => (r.response..write('<html>Welcome to our Wi-Fi</html>')).close(),
    'sent on': (r) async => r.response.redirect(Uri.parse('/elsewhere')),
    'without end': (r) async => (r.response..add(Uint8List(1 << 20))).close(),
    'nothing at all': (r) => Completer<void>().future,
    'cut off': (r) async => (await r.response.detachSocket(writeHeaders: false)).destroy(),
    'nonsense': (r) async {
      final s = await r.response.detachSocket(writeHeaders: false);
      s.write('HTTP/1.1 200 OK\r\nTransfer-Encoding: chunked\r\n\r\nzz\r\n');
      await s.flush();
    },
  }.entries) {
    test('somebody who answers with $name gets nothing', () async {
      proofWithin = const Duration(milliseconds: 500);
      addTearDown(() => proofWithin = const Duration(seconds: 10));
      place.proof = answer;
      final c = lineClient(() => key);
      addTearDown(c.close);
      await expectLater(ask(c, '/x'), throwsA(anyOf(isA<SocketException>(), isA<http.ClientException>())));
      expect(place.sessions, isEmpty);
      expect(place.asked, ['/api/v1/server/proof']);
    });
  }

  for (final (name, chunked, close) in [('in parts', true, false), ('and ends the connection', false, true), ('in parts and ends it', true, true)]) {
    test('a proxy that gives the answer $name is no hindrance', () async {
      place.proof = (r) async {
        final said = utf8.encode(jsonEncode({'proof': await proofOf(key, r.uri.queryParameters['nonce']!)}));
        r.response.headers.chunkedTransferEncoding = chunked;
        if (!chunked) r.response.contentLength = said.length;
        r.response.persistentConnection = !close;
        if (chunked) {
          r.response.add(said.sublist(0, 9));
          await r.response.flush();
          r.response.add(said.sublist(9));
        } else {
          r.response.add(said);
        }
        await r.response.close();
      };
      final c = lineClient(() => key);
      addTearDown(c.close);
      for (var i = 0; i < 3; i++) {
        expect((await ask(c, '/x')).statusCode, 200);
      }
    });
  }

  test('before the key is learned it is as it was', () async {
    final c = lineClient(() => null);
    addTearDown(c.close);
    expect((await ask(c, '/x')).statusCode, 200);
    expect(place.asked, ['/x']);
  });

  test('an Api learns the key over its signed-in connection, and from then on asks for the proof', () async {
    final api = Api(place.base, token: 'secret'), way = Connection(api, remote: place.base, onLocalNetwork: () async => true);
    await way.apply();
    await way.learnProofKey();
    expect((way.unreachable, api.proofKey, lineProof), (false, key, key));
    await place.taken();
    await expectLater(api.children('x'), throwsA(isA<ApiError>().having((e) => e.code, 'code', 'network')));
    expect(place.sessions, isEmpty);
    // A new sign-in is to a new server, or to the same one set up anew.
    await Connection.forgetProof();
    expect((lineProof, Api(place.base).proofKey), (null, null));
  });

  test('pictures and documents the framework fetches itself go the same way', () async {
    await HttpOverrides.runWithHttpOverrides(() async {
      final c = http.Client();
      addTearDown(c.close);
      lineProof = key;
      expect((await ask(c, '/x')).statusCode, 200);
      await place.taken();
      await expectLater(ask(c, '/x'), throwsA(anyOf(isA<SocketException>(), isA<http.ClientException>())));
      expect(place.sessions, isEmpty);
    }, ProvenLines());
  });

  test('which addresses anyone may have', () {
    for (final a in ['http://192.168.1.5:8044', 'http://nas', 'http://nas.local:8044', 'http://100.101.102.103:8044', 'http://nas.tail0000.ts.net', 'http://[fd7a:115c:a1e0::1]:8044', 'http://[::ffff:192.168.1.5]:8044', 'http://[::ffff:100.101.102.103]:8044', 'http://[::ffff:c0a8:105]:8044']) {
      expect(needsProof(a), isTrue, reason: a);
    }
    for (final a in ['https://192.168.1.5', 'https://nas.tail0000.ts.net', 'http://kept.example.org', 'https://kept.example.org', 'http://8.8.8.8', 'http://[::ffff:8.8.8.8]']) {
      expect(needsProof(a), isFalse, reason: a);
    }
  });
}
