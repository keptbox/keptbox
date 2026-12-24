import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/tailnet.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  const channel = MethodChannel('keptbox/tailnet');
  final binding = TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = binding.defaultBinaryMessenger;
  late List<String> calls;
  var now = DateTime(2026);
  DateTime later() => now = now.add(Tailnet.gap); // each read is a gap after the last: no send waits
  late bool available, sent;
  late int id;
  late bool answers; // the server, at home or from outside
  late int asked;
  Map<String, Object>? network;

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    calls = [];
    available = sent = true;
    answers = false;
    asked = 0;
    network = null;
    id = 1;
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call.method);
      return switch (call.method) {
        'available' => available,
        'network' => network ?? {'id': id, 'wifi': false, 'mobile': true, 'vpn': false},
        'connect' => sent,
        'disconnect' => true,
        _ => null,
      };
    });
  });

  Future<bool> reaches() async {
    asked++;
    return answers;
  }

  // Twice, as a Wi-Fi that is only just coming up has its moment.
  Future<void> settle(WidgetTester tester) async {
    await tester.pump();
    await tester.pump(Tailnet.again);
    await tester.pump();
  }

  Future<void> show(WidgetTester tester) async {
    await tester.pumpWidget(
      const MaterialApp(
        home: Scaffold(body: SingleChildScrollView(child: TailnetSettings())),
      ),
    );
    await tester.pumpAndSettle();
  }

  Future<void> tap(WidgetTester tester, Finder target) async {
    await tester.ensureVisible(target);
    await tester.tap(target);
    await tester.pumpAndSettle();
  }

  testWidgets('off by default, one switch, and nothing asks where the phone is', (tester) async {
    await show(tester);
    final it = find.byType(SwitchListTile);
    expect(tester.widget<SwitchListTile>(it).value, isFalse);
    await tap(tester, it);
    expect(tester.widget<SwitchListTile>(it).value, isTrue);
    expect(calls, ['available']);
    expect((await SharedPreferences.getInstance()).getBool('connection-tailscale'), isTrue);
  });

  testWidgets('missing or unsupported Tailscale stays off', (tester) async {
    available = false;
    SharedPreferences.setMockInitialValues({'connection-tailscale': true});
    await show(tester);
    final tile = tester.widget<SwitchListTile>(find.byType(SwitchListTile));
    expect(tile.onChanged, isNull);
    expect(tile.value, isFalse);
    expect(find.textContaining('Install or update Tailscale'), findsOneWidget);
    expect((await SharedPreferences.getInstance()).getBool('connection-tailscale'), isFalse);
  });

  testWidgets('where the server answers Tailscale is left alone, on Wi-Fi and on mobile data', (tester) async {
    SharedPreferences.setMockInitialValues({
      'connection-tailscale': true,
      // From when it went by the name of the Wi-Fi: at home with location off this turned Tailscale on.
      'connection-unknown-wifi': true,
      'connection-home-ssids': <String>['Kitchen'],
    });
    int notes = 0;
    final controller = Tailnet(() => notes++, reaches, clock: later);
    addTearDown(controller.dispose);
    answers = true;
    network = {'id': 5, 'wifi': true, 'mobile': false, 'vpn': false};
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    controller.signedIn(true);
    await settle(tester);
    expect((notes, asked), (0, 1));
    for (var i = 0; i < 5; i++) {
      unawaited(controller.check()); // the strength of the signal changes all the time
      await tester.pump();
    }
    await settle(tester);
    expect((notes, asked), (0, 1), reason: 'known for this network');
    network = {'id': 6, 'wifi': false, 'mobile': true, 'vpn': false};
    unawaited(controller.check());
    await tester.pump();
    await settle(tester);
    expect((notes, asked), (0, 2));
    // Away from home, where it does not answer.
    answers = false;
    network = {'id': 7, 'wifi': true, 'mobile': false, 'vpn': false};
    unawaited(controller.check());
    await tester.pump();
    await settle(tester);
    expect((notes, asked), (1, 4));
    final prefs = await SharedPreferences.getInstance();
    expect(prefs.getKeys(), {'connection-tailscale'});
  });

  testWidgets('a Wi-Fi that is only just coming up gets a second chance', (tester) async {
    SharedPreferences.setMockInitialValues({'connection-tailscale': true});
    int notes = 0;
    final controller = Tailnet(() => notes++, reaches, clock: later);
    addTearDown(controller.dispose);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    controller.signedIn(true);
    await tester.pump();
    expect((notes, asked), (0, 1));
    unawaited(controller.check()); // an event in between neither stops it nor asks twice
    await tester.pump();
    answers = true;
    await settle(tester);
    expect((notes, asked), (0, 2));
    // On mobile data for the moment until Wi-Fi is there.
    answers = false;
    id++;
    unawaited(controller.check());
    await tester.pump();
    network = {'id': 50, 'wifi': true, 'mobile': false, 'vpn': false};
    answers = true;
    unawaited(controller.check());
    await tester.pump();
    await settle(tester);
    expect(notes, 0);
    // Another network while it asks, before anything was heard of it: that one has its own turn.
    answers = false;
    network = null;
    id = 55;
    unawaited(controller.check());
    await tester.pump();
    id = 56;
    await settle(tester);
    expect(calls, isNot(contains('connect')));
    // Turned off, or with the app away, while it asks: nothing goes out.
    answers = false;
    network = null;
    id = 60;
    unawaited(controller.check());
    await tester.pump();
    await (await SharedPreferences.getInstance()).setBool('connection-tailscale', false);
    await settle(tester);
    expect(calls, isNot(contains('connect')));
    await (await SharedPreferences.getInstance()).setBool('connection-tailscale', true);
    id = 61;
    unawaited(controller.check());
    await tester.pump();
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    await settle(tester);
    expect(calls, isNot(contains('connect')));
  });

  testWidgets('a VPN is left alone, whoever turned it on', (tester) async {
    SharedPreferences.setMockInitialValues({'connection-tailscale': true});
    int notes = 0;
    final controller = Tailnet(() => notes++, reaches, clock: later);
    addTearDown(controller.dispose);
    network = {'id': 2, 'vpn': true};
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    controller.signedIn(true);
    await settle(tester);
    expect((notes, asked), (0, 0));
    network = null;
    available = false;
    unawaited(controller.check());
    await tester.pump();
    await settle(tester);
    expect(notes, 0);
    expect((await SharedPreferences.getInstance()).getBool('connection-tailscale'), isFalse, reason: 'Tailscale is not there any more');
  });

  testWidgets('one attempt per network across events, consent, failure and resume', (tester) async {
    SharedPreferences.setMockInitialValues({'connection-tailscale': true});
    int notes = 0;
    final controller = Tailnet(() => notes++, reaches, clock: later);
    addTearDown(controller.dispose);
    Future<void> changed() async {
      await messenger.handlePlatformMessage(
        channel.name,
        channel.codec.encodeMethodCall(const MethodCall('changed')),
        null,
      );
      await settle(tester);
    }

    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await changed();
    expect(calls, isNot(contains('network')));
    controller.signedIn(true);
    await settle(tester);
    expect(notes, 1);
    await changed();
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await settle(tester);
    expect(calls.where((m) => m == 'connect'), hasLength(1));
    binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
    id++;
    await changed();
    expect(notes, 1);
    sent = false;
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    await settle(tester);
    await changed();
    expect(calls.where((m) => m == 'connect'), hasLength(3), reason: 'nothing went out, so it tries again');
    expect(notes, 1);
    sent = true;
    id++;
    await changed();
    expect(notes, 2);
    controller.signedIn(false);
    id++;
    await changed();
    expect(notes, 2);
  });

  testWidgets('networks taking turns wait between sends, turning it off and on tries again', (tester) async {
    SharedPreferences.setMockInitialValues({'connection-tailscale': true});
    var clock = DateTime(2026);
    int notes = 0;
    final controller = Tailnet(() => notes++, reaches, clock: () => clock);
    addTearDown(controller.dispose);
    binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
    controller.signedIn(true);
    await settle(tester);
    expect(notes, 1);
    for (var i = 0; i < 3; i++) {
      id++; // the network changes again and again
      unawaited(controller.check());
      await tester.pump();
      await settle(tester);
    }
    expect(calls.where((m) => m == 'connect'), hasLength(1), reason: 'the next send waits');
    clock = clock.add(Tailnet.gap);
    await tester.pump(Tailnet.gap);
    await settle(tester);
    expect(notes, 2, reason: 'after the wait it sends once');
    expect(calls.where((m) => m == 'connect'), hasLength(2));
    final prefs = await SharedPreferences.getInstance();
    clock = clock.add(Tailnet.gap);
    await prefs.setBool('connection-tailscale', false);
    unawaited(controller.check());
    await tester.pump();
    await prefs.setBool('connection-tailscale', true);
    unawaited(controller.check());
    await tester.pump();
    await settle(tester);
    expect(notes, 3);
    controller.dispose();
  });

  group('away and home', () {
    late int notes, lines;
    late bool needed;
    Tailnet make(DateTime Function() clock) {
      final c = Tailnet(() => notes++, reaches,
        needed: () async => needed,
        onLine: () => lines++, clock: clock);
      addTearDown(c.dispose);
      return c;
    }

    setUp(() {
      SharedPreferences.setMockInitialValues({'connection-tailscale': true});
      notes = lines = 0;
      needed = true;
    });

    Map<String, Object> on(int id, {bool wifi = false, bool vpn = false}) => {'id': id, 'wifi': wifi, 'mobile': !wifi, 'vpn': vpn};
    Future<void> goTo(WidgetTester tester, Tailnet c, Map<String, Object> where) async {
      network = where;
      unawaited(c.check());
      await tester.pump();
      await settle(tester);
    }

    testWidgets('on mobile data it does not wait for a server that only Tailscale leads to', (tester) async {
      final c = make(later);
      network = on(1);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await tester.pump(); // no time passes
      expect((notes, asked), (1, 0));
    });

    testWidgets('on mobile data a server with an address on the internet is asked first', (tester) async {
      needed = false;
      answers = true;
      final c = make(later);
      network = on(1);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await settle(tester);
      expect((notes, asked), (0, 1));
    });

    testWidgets('on Wi-Fi a server that says nothing is waited for a second, not longer', (tester) async {
      final silent = Completer<bool>();
      final c = Tailnet(() => notes++, () => silent.future, needed: () async => true, clock: later);
      addTearDown(c.dispose);
      network = on(1, wifi: true);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await tester.pump();
      await tester.pump(const Duration(milliseconds: 900));
      expect(notes, 0);
      await tester.pump(const Duration(milliseconds: 100));
      await tester.pump();
      expect(notes, 1);
    });

    testWidgets('the server is asked again the moment Tailscale is up, once', (tester) async {
      final c = make(later);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await goTo(tester, c, on(1));
      expect((notes, lines), (1, 0));
      await goTo(tester, c, on(2, vpn: true));
      await goTo(tester, c, on(2, vpn: true));
      expect(lines, 1);
    });

    // It did at home, when it had turned it on. The owner, 2026-12-22: "it turns Tailscale off by itself, I did nothing"; and
    // through a tunnel that leads into the home network a café looks like home, in the middle of an upload.
    testWidgets('it never turns Tailscale off, whoever turned it on and wherever the phone is', (tester) async {
      final c = make(later);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await goTo(tester, c, on(1));
      expect(notes, 1);
      answers = true;
      for (final (i, wifi) in [false, true, true, false, true].indexed) {
        await goTo(tester, c, on(2 + i, wifi: wifi, vpn: true));
        binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
        binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
        await settle(tester);
      }
      expect(calls, isNot(contains('disconnect')));
      expect(calls.toSet().difference({'available', 'network', 'connect', 'watch', 'stop'}), isEmpty);
      expect((notes, lines), (1, 1));
    });

    testWidgets('what an earlier version wrote down about turning it off is cleared away', (tester) async {
      SharedPreferences.setMockInitialValues({'connection-tailscale': true, 'connection-tailscale-ours': true});
      final c = make(later);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      c.signedIn(true);
      await goTo(tester, c, on(2, wifi: true, vpn: true));
      expect(calls, isNot(contains('disconnect')));
      expect((await SharedPreferences.getInstance()).getKeys(), {'connection-tailscale'});
    });
  });
}
