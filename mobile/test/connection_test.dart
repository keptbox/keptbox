import 'dart:async';
import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:shared_preferences/shared_preferences.dart';

const home = 'http://192.168.1.5:8044', remote = 'https://away.example', hostHome = '192.168.1.5', hostRemote = 'away.example';
const key = '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f';

/// A network: who answers, and whether the one at the home address is really this server.
class Network {
  Network(this.answering, {this.realServer = true});
  Set<String> answering;
  bool realServer;
  int status = 200;
  bool wifi = true;
  String publicUrl = '';
  final seen = <http.Request>[];

  late final client = MockClient((r) async {
    seen.add(r);
    if (!answering.contains(r.url.host)) throw http.ClientException('no route');
    if (r.url.path == '/api/v1/server/home-key') return http.Response(jsonEncode({'key': key, 'public_url': publicUrl}), 200);
    if (r.url.path == '/api/v1/server/proof') {
      final nonce = r.url.queryParameters['nonce']!;
      return http.Response(jsonEncode({'proof': realServer ? await proofOf(key, nonce) : 'f' * 64}), 200);
    }
    return http.Response('{"status":"ok"}', status);
  });

  Connection connection({String? proofKey = key, Order order = Order.auto}) =>
      Connection(Api(remote, token: 'secret', client: client), remote: remote, home: home, proofKey: proofKey, order: order, client: client, onLocalNetwork: () async => wifi);

  bool asked(String host) => seen.any((r) => r.url.host == host);
}

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  // The same numbers as Go and Python give: the two sides must agree, not only with themselves.
  test('the proof is computed as the server computes it', () async {
    expect(await proofOf(key, '0123456789abcdef_-XY'), 'e4c8599fd144fb5f43bbf522f1eae144473016292f3247fb301974545fbf59b3');
  });

  group('home first', () {
    test('at home, home is used without anyone choosing it', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection();
      await c.apply();
      expect((c.api.base, c.atHome, c.unreachable), (home, true, false));
    });

    test('away from home, the remote address is used', () async {
      final c = Network({hostRemote}).connection();
      await c.apply();
      expect((c.api.base, c.atHome, c.unreachable), (remote, false, false));
    });

    test('on someone else\'s Wi-Fi a stranger at the same address gets nothing', () async {
      final net = Network({hostHome, hostRemote}, realServer: false);
      final c = net.connection();
      await c.apply();
      expect((c.api.base, c.atHome), (remote, false));
      final toStranger = net.seen.where((r) => r.url.host == hostHome);
      expect(toStranger, isNotEmpty);
      for (final r in toStranger) {
        expect(r.headers.containsKey('Authorization'), false);
        expect(r.headers.containsKey('Cookie'), false);
        expect(r.url.toString().contains('secret'), false);
      }
    });

    test('a stranger is not used even with the remote address away', () async {
      final net = Network({hostHome}, realServer: false);
      final c = net.connection();
      await c.apply();
      expect((c.api.base, c.unreachable), (remote, true));
    });

    test('an old answer does not do: each question is new', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection();
      await c.apply();
      await c.apply();
      final nonces = net.seen.where((r) => r.url.path.endsWith('/proof')).map((r) => r.url.queryParameters['nonce']).toList();
      expect(nonces.length, 2);
      expect(nonces.toSet().length, 2);
      expect(nonces.first!.length, greaterThanOrEqualTo(16));
    });

    test('without the key home is not trusted, and a tap still works', () async {
      final c = Network({hostHome, hostRemote}).connection(proofKey: null);
      await c.apply();
      expect(c.atHome, false);
      await c.choose(home: true);
      expect((c.api.base, c.atHome), (home, true));
    });

    test('the key is learned once, over the signed-in connection', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection(proofKey: null);
      await c.learnProofKey();
      expect((c.proofKey, c.atHome), (key, true));
      expect(net.seen.where((r) => r.url.path.endsWith('/home-key')).single.url.host, hostRemote);
      await c.learnProofKey();
      expect(net.seen.where((r) => r.url.path.endsWith('/home-key')).length, 1);
    });

    test('an older server without a key is not an error', () async {
      final client = MockClient((r) async => r.url.path.endsWith('/home-key') ? http.Response('{"error":{"code":"not_found","message":"no"}}', 404) : http.Response('{"status":"ok"}', 200));
      final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, home: home, client: client);
      await c.learnProofKey();
      expect((c.proofKey, c.atHome), (null, false));
    });
  });

  group('a tap', () {
    test('holds, and the next opening of the app is home first again', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection();
      await c.choose(home: false);
      expect((c.api.base, c.atHome), (remote, false));
      await c.apply(); // the app came back from the background
      expect(c.atHome, false);
      final again = net.connection();
      await again.apply();
      expect(again.atHome, true);
    });

    test('a tap made at home does not let a stranger in on another network', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection();
      await c.choose(home: true);
      expect(c.api.base, home);
      net
        ..realServer = false
        ..answering = {hostHome};
      await c.apply();
      expect((c.api.base, c.atHome, c.unreachable), (remote, false, true));
      await expectLater(c.api.me(), throwsA(isA<ApiError>()));
      expect(net.seen.where((r) => r.url.host == hostHome).any((r) => r.headers.containsKey('Authorization')), false);
    });

    test('is for where the person was: after a while away home is first again', () async {
      final c = Network({hostHome, hostRemote}).connection();
      await c.choose(home: false);
      await c.cameBack(const Duration(seconds: 20));
      expect((c.chosen, c.atHome), (false, false));
      await c.cameBack(const Duration(minutes: 5));
      expect((c.chosen, c.atHome), (null, true));
    });

    test('never sends the token to find out', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection();
      await c.choose(home: true);
      for (final r in net.seen) {
        expect(r.headers.containsKey('Authorization'), false);
      }
    });

    test('home chosen and away: the remote address takes over and it is said', () async {
      final c = Network({hostRemote}).connection();
      await c.choose(home: true);
      expect((c.api.base, c.atHome, c.homeDown), (remote, false, true));
    });

    test('remote chosen and away: home takes over, if it proves itself', () async {
      final net = Network({hostHome});
      final c = net.connection();
      await c.choose(home: false);
      expect((c.api.base, c.atHome), (home, true));
      net.realServer = false;
      await c.apply();
      expect((c.api.base, c.unreachable), (remote, true));
    });
  });

  test('neither answers: it is said, and coming back ends it by itself', () async {
    final net = Network({});
    final c = net.connection();
    await c.apply();
    expect((c.api.base, c.unreachable), (remote, true));
    net.answering = {hostRemote};
    await c.apply();
    expect((c.api.base, c.unreachable), (remote, false));
  });

  // Signed in over the home network, with no address for outside: the only address is one that any network has.
  group('home is the only address', () {
    Connection only(Network net, {String? proofKey = key}) =>
        Connection(Api(home, token: 'secret', client: net.client), remote: home, home: home, proofKey: proofKey, client: net.client, onLocalNetwork: () async => net.wifi);

    test('the server itself is used, also over a VPN on mobile data', () async {
      final net = Network({hostHome})..wifi = false;
      final c = only(net);
      await c.apply();
      expect((c.unreachable, c.api.stranger, c.api.base), (false, false, home));
      await c.api.node('x').then((_) {}, onError: (_) {});
      expect(net.seen.last.headers['Authorization'], 'Bearer secret');
    });

    test('on another network, what answers there gets nothing: no token, no file', () async {
      final net = Network({hostHome}, realServer: false);
      final c = only(net);
      await c.apply();
      expect((c.unreachable, c.api.stranger), (true, true));
      final asked = net.seen.length;
      await expectLater(c.api.me(), throwsA(isA<ApiError>().having((e) => e.code, 'code', 'network')));
      expect(net.seen.length, asked, reason: 'not even asked');
      expect(c.api.auth.containsKey('Authorization'), false, reason: 'pictures and videos are asked for by others');
      net.realServer = true; // home again
      await c.apply();
      expect((c.unreachable, c.api.stranger), (false, false));
    });

    test('before the key is learned it is asked as before', () async {
      final c = only(Network({hostHome}), proofKey: null);
      await c.apply();
      expect((c.unreachable, c.api.stranger), (false, false));
    });

    test('signing in again learns the key anew: the server may be a new one', () async {
      SharedPreferences.setMockInitialValues({'connection-proof-key': 'ab' * 32, 'connection-home': home});
      await Connection.forgetProof();
      final p = await SharedPreferences.getInstance();
      expect((p.getString('connection-proof-key'), p.getString('connection-home')), (null, home));
    });
  });

  // 100.64/10 leads to the server only while Tailscale is on. With it off, anyone on a café's Wi-Fi can have that address.
  for (final only in ['http://100.101.102.103:8044', 'http://nas.tail0000.ts.net:8044']) {
    test('a stranger at the Tailscale address $only gets nothing', () async {
      final host = Uri.parse(only).host;
      final net = Network({host}, realServer: false);
      final c = Connection(Api(only, token: 'secret', client: net.client), remote: only, proofKey: key, client: net.client, onLocalNetwork: () async => true);
      await c.apply();
      await expectLater(c.api.me(), throwsA(isA<ApiError>()));
      expect(net.seen, isNotEmpty);
      for (final r in net.seen) {
        expect(r.headers.keys.map((k) => k.toLowerCase()), isNot(contains('authorization')), reason: '${r.url}');
      }
      expect((c.unreachable, c.api.auth.containsKey('Authorization')), (true, false));
      net.realServer = true; // Tailscale is on
      await c.apply();
      expect((c.unreachable, c.api.base, c.api.auth.containsKey('Authorization')), (false, only, true));
    });
  }

  test('a server whose disk is away is still reached', () async {
    final net = Network({hostRemote})..status = 503;
    final c = net.connection();
    await c.apply();
    expect((c.unreachable, c.api.base), (false, remote));
  });

  test('something else answering is not the server', () async {
    final client = MockClient((r) async => http.Response('<html>sign in to this Wi-Fi</html>', 503));
    final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, client: client);
    await c.apply();
    expect(c.unreachable, true);
  });

  test('nor with a 200, as a Wi-Fi with a sign-in page does: a backup would begin there (2026-12-21)', () async {
    for (final page in ['<html>sign in to this Wi-Fi</html>', '["status"]', '{"status":1}', '']) {
      final client = MockClient((r) async => http.Response(page, 200));
      final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, client: client);
      expect(await c.answers(), false, reason: page);
    }
  });

  test('a page that answers everything with 200 proves nothing', () async {
    final client = MockClient((r) async => http.Response('<html>sign in to this Wi-Fi</html>', 200));
    final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, home: home, proofKey: key, client: client);
    await c.apply();
    expect(c.atHome, false);
  });

  test('without a home address there is nothing to switch to', () async {
    final c = Network({hostHome, hostRemote}).connection();
    await c.choose(home: true);
    await c.setAddresses(home: '');
    expect((c.home, c.chosen, c.api.base), (null, null, remote));
  });

  test('the addresses and the key are kept, a tap is not', () async {
    final net = Network({hostRemote});
    final c = net.connection();
    await c.choose(home: false);
    await c.setAddresses(home: home);
    final again = await Connection.load(Api(remote, token: 'secret', client: net.client));
    expect((again.home, again.proofKey, again.chosen), (home, key, null));
  });

  test('with a tunnel only just up it asks again until the server answers, and not for ever', () async {
    final net = Network({});
    final c = net.connection();
    await c.apply();
    expect(c.unreachable, isTrue);
    var waits = 0;
    await c.newLine(wait: (_) async {
      if (++waits == 2) net.answering = {hostRemote};
    });
    expect((c.unreachable, waits), (false, 2));
    net.answering = {};
    waits = 0;
    await Future.wait([for (var i = 0; i < 3; i++) c.newLine(wait: (_) async => waits++)]);
    expect((c.unreachable, waits), (true, 7), reason: 'one round, however many events');
  });

  test('while Tailscale comes up it is connecting, not offline, and for so long only', () async {
    final net = Network({});
    final c = net.connection();
    await c.apply();
    expect((c.unreachable, c.connecting), (true, false));
    c.expect(const Duration(milliseconds: 60));
    await c.apply();
    expect(c.connecting, isTrue, reason: 'one more no while it comes up says nothing');
    net.answering = {hostRemote};
    await c.apply();
    expect((c.unreachable, c.connecting), (false, false));
    c.expect();
    expect(c.connecting, isFalse, reason: 'it is connected');
    net.answering = {};
    await c.apply();
    c.expect(const Duration(milliseconds: 60));
    await Future<void>.delayed(const Duration(milliseconds: 90));
    expect((c.unreachable, c.connecting), (true, false));
  });

  test('a no from before the tunnel was up does not undo what got through since', () async {
    final net = Network({});
    final slow = Completer<http.Response>();
    var first = true;
    final client = MockClient((r) {
      if (!first) return net.client.send(http.Request(r.method, r.url)).then(http.Response.fromStream);
      first = false;
      return slow.future;
    });
    final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, client: client);
    final old = c.apply();
    net.answering = {hostRemote};
    await pumpEventQueue();
    await c.apply();
    expect(c.unreachable, isFalse);
    slow.completeError(http.ClientException('no route'));
    await old;
    expect(c.unreachable, isFalse);
  });

  group('which address is which', () {
    test('home addresses are told from remote ones', () {
      for (final a in ['http://192.168.1.5:8044', '10.0.0.2', 'http://172.20.1.1', 'http://nas:8044', 'http://box.local', 'http://[fd00::1]:8044', 'localhost:8044']) {
        expect(isHomeAddress(a), true, reason: a);
      }
      for (final a in ['https://box.tail0000.ts.net', 'http://100.64.1.2:8080', 'https://files.example.org', 'http://172.32.0.1', 'http://8.8.8.8']) {
        expect(isHomeAddress(a), false, reason: a);
      }
    });

    test('only Tailscale leads to a server without an address on the internet', () async {
      for (final (address, only) in [
        ('https://box.tail0000.ts.net', true), ('http://100.64.1.2:8080', true), ('http://100.127.0.1', true), ('http://[fd7a:115c:a1e0::1]:8044', true),
        ('http://192.168.1.5:8044', true), ('http://nas:8044', true),
        ('https://files.example.org', false), ('http://100.63.0.1', false), ('http://100.128.0.1', false), ('https://ts.net.example.org', false),
      ]) {
        SharedPreferences.setMockInitialValues({});
        expect(await Connection.onlyThroughTailscale(Api(address)), only, reason: address);
        SharedPreferences.setMockInitialValues({'connection-remote': address});
        expect(await Connection.onlyThroughTailscale(Api('http://192.168.1.9')), only, reason: 'signed in at home, $address saved');
      }
    });

    test('signed in at a home address, the server\'s public address becomes the remote one', () async {
      final net = Network({hostHome, hostRemote})..publicUrl = remote;
      final c = await Connection.load(Api(home, token: 'secret', client: net.client));
      expect((c.home, c.remote), (home, home));
      await c.learnProofKey();
      expect((c.home, c.remote, c.proofKey), (home, remote, key));
      final again = await Connection.load(Api(remote, token: 'secret', client: net.client));
      expect((again.home, again.remote), (home, remote));
    });

    test('a server with no public address leaves the home one as the only one', () async {
      final net = Network({hostHome});
      final c = await Connection.load(Api(home, token: 'secret', client: net.client));
      await c.learnProofKey();
      expect((c.home, c.remote, c.proofKey), (home, home, key)); // load() asks over a real client, so not whether it answers
    });

    test('a home address typed as the remote one goes where it belongs', () async {
      final c = Network({hostHome, hostRemote}).connection()..home = null;
      await c.setAddresses(remote: home, home: '');
      expect((c.home, c.remote), (home, remote));
    });
  });

  group('order', () {
    test('on mobile data the home address is not even asked', () async {
      final net = Network({hostHome, hostRemote})..wifi = false;
      final c = net.connection();
      await c.apply();
      expect((c.api.base, net.asked(hostHome)), (remote, false));
    });

    test('remote first: home only when remote does not answer', () async {
      final net = Network({hostHome, hostRemote});
      final c = net.connection(order: Order.remote);
      await c.apply();
      expect(c.api.base, remote);
      net.answering = {hostHome};
      await c.apply();
      expect(c.api.base, home);
    });

    test('home first holds on mobile data too, and the choice is kept', () async {
      final net = Network({hostHome, hostRemote})..wifi = false;
      final c = net.connection();
      await c.setOrder(Order.home);
      expect(c.api.base, home);
      final again = await Connection.load(Api(remote, token: 'secret', client: net.client));
      expect(again.order, Order.home);
    });
  });
}
