import 'dart:async';
import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/home_layout.dart';
import 'package:keptbox/pictures.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/start_page.dart';
import 'package:keptbox/tailnet.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// The way to the server changes: from home to outside, or Tailscale comes up. The owner, 2026-12-27: "it opens Tailscale by itself,
/// then it turns and turns until I leave the app and come back". Found with the real Tailscale on an emulator: one address that says
/// nothing held up the other that answered, a yes that came after a second and a half was thrown away, Tailscale was asked for once
/// only on each network, and what was asked the old way was waited for.
const home = 'http://192.168.1.5:8044', remote = 'http://100.101.102.103:8044', atHome = '192.168.1.5', outside = '100.101.102.103';
const key = '000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f';

/// Each address answers after a while, or says nothing at all (null).
class Line {
  Line({this.home, this.remote});
  Duration? home, remote;
  bool wifi = true;
  final asked = <http.Request>[];

  late final client = MockClient((r) async {
    asked.add(r);
    final after = r.url.host == atHome ? home : remote;
    if (after == null) return Completer<http.Response>().future;
    if (after > Duration.zero) await Future<void>.delayed(after);
    if (r.url.path == '/api/v1/server/proof') return http.Response(jsonEncode({'proof': await proofOf(key, r.url.queryParameters['nonce']!)}), 200);
    return http.Response('{"items":[],"at":"${r.url.host}"}', 200);
  });

  Connection connection({String at = remoteAddress}) =>
      Connection(Api(at, token: 'secret', client: client), remote: remoteAddress, home: homeAddress, proofKey: key, client: client, onLocalNetwork: () async => wifi);
  static const homeAddress = 'http://192.168.1.5:8044', remoteAddress = 'http://100.101.102.103:8044';
}

const quick = Duration(milliseconds: 30);

/// Nobody answers at "old" any more; whoever waits there can only let go.
class _OldSilent extends http.BaseClient {
  _OldSilent(this.asked);
  final List<String> asked;
  @override
  Future<http.StreamedResponse> send(http.BaseRequest r) async {
    asked.add(r.url.host);
    if (r.url.host == 'old') {
      await (r as http.Abortable).abortTrigger;
      throw http.RequestAbortedException(r.url);
    }
    return http.StreamedResponse(Stream.value([1, 2, 3]), 200, headers: {'content-type': 'image/webp'});
  }
}

void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  // How long [work] takes, in the time of the test; null: more than [most].
  Future<Duration?> takes(WidgetTester tester, Future<void> work, {Duration most = const Duration(seconds: 30)}) async {
    var done = false;
    unawaited(work.whenComplete(() => done = true));
    const step = Duration(milliseconds: 50);
    for (var at = Duration.zero; at <= most; at += step) {
      await tester.pump(step);
      if (done) return at;
    }
    return null;
  }

  // Timers of questions nobody waits for any more end within this.
  Future<void> over(WidgetTester tester) => tester.pump(const Duration(seconds: 30));

  group('one address says nothing', () {
    testWidgets('at home, the silence outside holds nothing up', (tester) async {
      final c = Line(home: quick).connection();
      expect(await takes(tester, c.apply()), lessThan(const Duration(milliseconds: 300)));
      expect((c.atHome, c.unreachable, c.api.base), (true, false, home));
      await over(tester);
      expect((c.atHome, c.unreachable), (true, false));
    });

    testWidgets('away, the silence at home costs a moment, also after a while without the server', (tester) async {
      final line = Line(), c = line.connection();
      await takes(tester, c.apply());
      expect(c.unreachable, isTrue);
      line.remote = quick;
      expect(await takes(tester, c.apply()), lessThan(const Duration(seconds: 2)), reason: 'it was six');
      expect((c.atHome, c.unreachable, c.api.base), (false, false, remote));
      await over(tester);
    });

    testWidgets('at home goes on being first when both answer, the one outside sooner', (tester) async {
      final c = Line(home: const Duration(milliseconds: 600), remote: quick).connection();
      await takes(tester, c.apply());
      expect((c.atHome, c.api.base), (true, home));
      await over(tester);
    });

    testWidgets('on mobile data nobody waits for home', (tester) async {
      final c = (Line(remote: quick)..wifi = false).connection();
      expect(await takes(tester, c.apply()), lessThan(const Duration(milliseconds: 300)));
      expect(c.unreachable, isFalse);
      await over(tester);
    });
  });

  group('the address is changed while it is asked', () {
    // The sign-in went to whoever sits at the new one: the old one's yes counted for it, and nothing had asked it for its proof.
    test('a yes of the one before says nothing of the new one', () async {
      const other = 'http://100.99.98.97:8044';
      final held = Completer<void>(), stranger = <http.Request>[];
      final client = MockClient((r) async {
        if (r.url.host == '100.99.98.97') {
          stranger.add(r);
          return Completer<http.Response>().future;
        }
        await held.future;
        return http.Response(jsonEncode({'proof': await proofOf(key, r.url.queryParameters['nonce']!)}), 200);
      });
      final c = Connection(Api(remote, token: 'secret', client: client), remote: remote, proofKey: key, client: client, onLocalNetwork: () async => false);
      final before = c.apply();
      await Future<void>.delayed(quick);
      final change = c.setAddresses(remote: other);
      await Future<void>.delayed(quick);
      held.complete();
      await before;
      unawaited(c.api.me().then((_) {}, onError: (_) {}));
      await Future<void>.delayed(quick);
      expect([for (final r in stranger) if (r.headers.containsKey('Authorization') || r.headers.containsKey('authorization')) r.url.path], isEmpty);
      await change;
      expect(c.unreachable, isTrue);
      expect(c.api.stranger, isTrue);
    });
  });

  group('Tailscale comes up', () {
    testWidgets('a way so slow that each answer takes three seconds is found at the first of them', (tester) async {
      final line = Line()..wifi = false, c = line.connection();
      await takes(tester, c.apply());
      line.remote = const Duration(seconds: 3);
      expect(await takes(tester, c.newLine()), lessThan(const Duration(seconds: 4)));
      expect(c.unreachable, isFalse);
      await over(tester);
      expect(c.unreachable, isFalse, reason: 'those asked after it say nothing else');
    });

    testWidgets('one that carries nothing for the first seconds is found within a second or two of carrying', (tester) async {
      final line = Line()..wifi = false, c = line.connection();
      await takes(tester, c.apply());
      final round = c.newLine();
      await tester.pump(const Duration(seconds: 5));
      line.remote = quick;
      expect(await takes(tester, round), lessThan(const Duration(seconds: 2)));
      expect(c.unreachable, isFalse);
      await over(tester);
    });

    testWidgets('word of it in the middle of a round begins the round anew', (tester) async {
      final line = Line()..wifi = false, c = line.connection();
      await takes(tester, c.apply());
      unawaited(c.newLine()); // Tailscale went off
      for (var i = 0; i < 12; i++) {
        await tester.pump(const Duration(milliseconds: 500));
      }
      unawaited(c.newLine()); // and came up
      for (var i = 0; i < 10; i++) {
        await tester.pump(const Duration(milliseconds: 500));
      }
      final before = line.asked.length;
      await tester.pump(const Duration(milliseconds: 1500));
      expect(line.asked.length, greaterThan(before), reason: 'eleven seconds after the first word, five after the second: it still asks');
      await over(tester);
    });

    testWidgets('asked for while the app does not know yet that it is away: connecting, not offline', (tester) async {
      final line = Line(home: quick), c = line.connection();
      await takes(tester, c.apply());
      line.home = null;
      c.expect();
      expect(c.connecting, isFalse, reason: 'so far it is connected');
      await takes(tester, c.apply());
      expect((c.unreachable, c.connecting), (true, true));
      await over(tester);
      expect((c.unreachable, c.connecting), (true, false), reason: 'and not for ever');
    });
  });

  group('what was asked the old way', () {
    testWidgets('is asked again the new way, at once', (tester) async {
      final line = Line(home: quick), c = line.connection();
      await takes(tester, c.apply());
      line
        ..home = null
        ..remote = quick;
      Object? got;
      unawaited(c.api.albums().then((v) => got = v, onError: (Object e) => got = e));
      await tester.pump(const Duration(milliseconds: 100));
      expect(got, isNull);
      await takes(tester, c.apply());
      await tester.pump(const Duration(milliseconds: 100));
      expect(got, isA<List<Object?>>(), reason: '$got');
      final asked = line.asked.where((r) => r.url.path == '/api/v1/albums').toList();
      expect([for (final r in asked) r.url.host], [atHome, outside]);
      expect(asked.last.headers['Authorization'], 'Bearer secret');
      await over(tester);
    });

    testWidgets('a change is never sent twice', (tester) async {
      final line = Line(home: quick), c = line.connection();
      await takes(tester, c.apply());
      line
        ..home = null
        ..remote = quick;
      unawaited(c.api.alarmSeen(1).catchError((_) {}));
      await tester.pump(const Duration(milliseconds: 100));
      await takes(tester, c.apply());
      await tester.pump(const Duration(seconds: 1));
      expect(line.asked.where((r) => r.method == 'POST'), hasLength(1));
      await over(tester);
    });

    testWidgets('while the way is the same nothing is asked again', (tester) async {
      final line = Line(home: const Duration(seconds: 2)), c = line.connection();
      c.api.base = home;
      line.home = quick;
      await takes(tester, c.apply());
      line.home = const Duration(seconds: 1);
      unawaited(c.api.albums().then((_) {}, onError: (_) {}));
      await tester.pump(const Duration(milliseconds: 50));
      await takes(tester, c.apply());
      await tester.pump(const Duration(seconds: 2));
      expect(line.asked.where((r) => r.url.path == '/api/v1/albums'), hasLength(1));
      await over(tester);
    });

    // To an address that has not proved to be the server nothing goes, not even again.
    testWidgets('is not asked again where nobody proved to be the server', (tester) async {
      final line = Line(home: quick), c = line.connection();
      await takes(tester, c.apply());
      line.home = null;
      Object? got;
      unawaited(c.api.albums().then((v) => got = v, onError: (Object e) => got = e));
      await tester.pump(const Duration(milliseconds: 100));
      await takes(tester, c.apply());
      expect((c.unreachable, c.api.stranger), (true, true));
      await tester.pump(const Duration(milliseconds: 100));
      expect(got, isA<ApiError>(), reason: 'the page hears of it, and shows what is on the phone');
      expect(line.asked.where((r) => r.url.path == '/api/v1/albums' && r.url.host == outside), isEmpty);
      await over(tester);
    });

    testWidgets('a change that nobody saw as a break counts too', (tester) async {
      final line = Line(home: quick), c = line.connection();
      await takes(tester, c.apply());
      final before = c.ways;
      await takes(tester, c.apply());
      expect(c.ways, before);
      line
        ..home = null
        ..remote = quick;
      await takes(tester, c.apply());
      expect((c.unreachable, c.ways), (false, before + 1));
      await over(tester);
    });
  });

  group('pictures', () {
    test('one on its way when the way changes is asked for anew, at the new address', () async {
      var at = 'old';
      final asked = <String>[];
      final line = PictureLine(atOnce: 2, find: (_) async => null, keep: (_, _, _) async {}, client: _OldSilent(asked));
      final f = line.of('a', () => ('http://$at/a', const {}))..look();
      await pumpEventQueue();
      expect(asked, ['old']);
      at = 'new';
      line.again();
      expect(await f.bytes.timeout(const Duration(seconds: 2)), [1, 2, 3]);
      expect(asked, ['old', 'new']);
    });
  });

  group('on screen', () {
    setUp(() async {
      SharedPreferences.setMockInitialValues({'camera-enabled': true});
      await HomeLayout.instance.load();
      BackupMonitor.instance
        ..holdForLook = true
        ..live = null;
    });
    tearDown(() => BackupMonitor.instance
      ..holdForLook = false
      ..unwatch());

    Future<App> open(WidgetTester tester, Line line) async {
      tester.view.physicalSize = const Size(393, 852);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      final c = line.connection();
      await takes(tester, c.apply());
      final app = App(api: c.api, me: Me('robin', 'root', 103 << 30), connection: c, signOut: () async {});
      startPage.value = StartPage.files; // a page that needs no more than a list
      addTearDown(() => startPage.value = StartPage.home);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Shell(app: app)));
      await tester.pump(const Duration(seconds: 1));
      return app;
    }

    Future<void> close(WidgetTester tester) async {
      await tester.pumpWidget(const SizedBox());
      await over(tester);
      BackupMonitor.instance.unwatch();
    }

    testWidgets('the pages load again also when nobody saw the way break', (tester) async {
      final line = Line(home: quick), app = await open(tester, line);
      final before = Transfers.instance.arrived.value;
      line
        ..home = null
        ..remote = quick;
      await takes(tester, app.connection.apply());
      await tester.pump();
      expect(app.connection.unreachable, isFalse);
      expect(Transfers.instance.arrived.value, before + 1);
      await takes(tester, app.connection.apply());
      await tester.pump();
      expect(Transfers.instance.arrived.value, before + 1, reason: 'the same way: nothing loads for it');
      await close(tester);
    });

    testWidgets('a server that is back is found in seconds, not in a quarter of a minute', (tester) async {
      final line = Line(home: quick), app = await open(tester, line);
      line.home = null;
      await takes(tester, app.connection.apply());
      expect(app.connection.unreachable, isTrue);
      await tester.pump(const Duration(seconds: 8));
      line.home = quick;
      for (var i = 0; i < 8; i++) {
        await tester.pump(const Duration(milliseconds: 500));
      }
      expect(app.connection.unreachable, isFalse);
      await close(tester);
    });

    testWidgets('another network under the open app: the server is asked for at once', (tester) async {
      const net = MethodChannel('dev.fluttercommunity.plus/connectivity'), changes = EventChannel('dev.fluttercommunity.plus/connectivity_status');
      final phone = tester.binding.defaultBinaryMessenger;
      late MockStreamHandlerEventSink says;
      phone
        ..setMockMethodCallHandler(net, (_) async => ['wifi'])
        ..setMockStreamHandler(changes, MockStreamHandler.inline(onListen: (_, sink) {
          says = sink;
        }));
      addTearDown(() => phone
        ..setMockMethodCallHandler(net, null)
        ..setMockStreamHandler(changes, null));
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      final line = Line(home: quick), app = await open(tester, line);
      Future<int> asked(List<String> kinds) async {
        final before = line.asked.length;
        says.success(kinds);
        await tester.pump();
        await tester.pump(const Duration(milliseconds: 100));
        return line.asked.length - before;
      }

      expect(await asked(['wifi']), 0, reason: 'the same network, said once more');
      expect(await asked(['none']), 0, reason: 'nobody to ask there');
      expect(await asked(['mobile']), greaterThan(0));
      await tester.pump(const Duration(seconds: 9));
      expect(app.connection.unreachable, isFalse);
      await close(tester);
    });

    testWidgets('after a minute without it, it is asked for more seldom', (tester) async {
      final line = Line(home: quick), app = await open(tester, line);
      line.home = null;
      await takes(tester, app.connection.apply());
      for (var i = 0; i < 90; i++) {
        await tester.pump(const Duration(seconds: 1));
      }
      int asked() => line.asked.where((r) => r.url.path.endsWith('/proof') && r.url.host == atHome).length;
      final before = asked();
      for (var i = 0; i < 60; i++) {
        await tester.pump(const Duration(seconds: 1));
      }
      expect(asked() - before, inInclusiveRange(3, 5));
      await close(tester);
    });

    testWidgets('a picture that could not be had is asked for when the server is there again; one that is there is not', (tester) async {
      final was = thumbnailOf;
      addTearDown(() => thumbnailOf = was);
      var there = false;
      final made = <String>[];
      final good = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');
      thumbnailOf = (_, n, _) {
        made.add(n.id);
        return MemoryImage(there || n.id == 'had' ? good : Uint8List.fromList([1, 2, 3]));
      };
      Node photo(String id) => Node.fromJson({'id': id, 'name': '$id.jpg', 'kind': 'file', 'size': 9, 'mime': 'image/jpeg', 'rev': 1, 'mtime': 0, 'parent_id': 'root'});
      final api = Api(home, client: Line().client);
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Column(children: [for (final id in ['had', 'lost']) SizedBox.square(dimension: 90, child: Preview(api: api, node: photo(id), fill: true))]),
      ));
      for (var i = 0; i < 4; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 40)));
        await tester.pump(const Duration(milliseconds: 40));
      }
      made.clear();
      there = true;
      picturesAgain();
      await tester.pump();
      expect(made, ['lost']);
      made.clear();
      picturesAgain();
      await tester.pump();
      await tester.pump(const Duration(seconds: 1));
      expect(made, isEmpty, reason: 'it is there now');
      await over(tester);
    });
  });

  group('Tailscale is asked for again', () {
    const channel = MethodChannel('keptbox/tailnet');
    late Map<String, Object> network;
    late int sent;
    setUp(() {
      SharedPreferences.setMockInitialValues({'connection-tailscale': true});
      sent = 0;
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(channel, (call) async {
        if (call.method == 'connect') sent++;
        return switch (call.method) { 'available' => true, 'network' => network, 'connect' => true, _ => null };
      });
    });

    Map<String, Object> on(int id, {bool vpn = false}) => {'id': id, 'wifi': false, 'mobile': true, 'vpn': vpn};

    // A phone keeps its mobile network for days, and Android keeps the app.
    Future<Tailnet> upOnce(WidgetTester tester) async {
      network = on(1);
      final c = Tailnet(() {}, () async => false, needed: () async => true, clock: () => DateTime(2026));
      addTearDown(c.dispose);
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await tester.pump(const Duration(seconds: 1));
      expect(sent, 1);
      network = on(2, vpn: true);
      unawaited(c.check());
      await tester.pump(const Duration(seconds: 1));
      return c;
    }

    void leave(WidgetTester tester) {
      for (final s in [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused]) {
        tester.binding.handleAppLifecycleStateChanged(s);
      }
    }

    void back(WidgetTester tester) {
      for (final s in [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed]) {
        tester.binding.handleAppLifecycleStateChanged(s);
      }
    }

    testWidgets('the app opened again on the same network with it off: at once', (tester) async {
      await upOnce(tester);
      leave(tester);
      await tester.pump();
      network = on(1);
      back(tester);
      await tester.pump(const Duration(seconds: 1));
      expect(sent, 2);
    });

    testWidgets('turned off by the person while the app is on screen it stays off', (tester) async {
      final c = await upOnce(tester);
      network = on(1);
      unawaited(c.check());
      await tester.pump(const Duration(seconds: 40));
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive); // the panel of quick settings
      tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await tester.pump(const Duration(seconds: 40));
      expect(sent, 1);
    });
  });
}
