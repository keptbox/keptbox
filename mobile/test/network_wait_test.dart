import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/network_wait.dart';

// Waiting for the network. Android says how it is the moment one listens: taken for news, a transfer tried again
// several times a second for as long as the server was away (seen on the emulator, 2026-12-22).
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  const check = MethodChannel('dev.fluttercommunity.plus/connectivity'), status = EventChannel('dev.fluttercommunity.plus/connectivity_status');
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  late List<String> now;
  MockStreamHandlerEventSink? sink;

  setUp(() {
    now = ['wifi'];
    messenger.setMockMethodCallHandler(check, (_) async => now);
    messenger.setMockStreamHandler(status, MockStreamHandler.inline(onListen: (_, s) => (sink = s).success(now)));
  });
  tearDown(() {
    messenger.setMockMethodCallHandler(check, null);
    messenger.setMockStreamHandler(status, null);
  });

  Future<bool> ends(Future<void> wait, Duration within) => wait.then((_) => true).timeout(within, onTimeout: () => false);

  test('a network that was there all along is no news: it waits its time', () async {
    final since = Stopwatch()..start();
    final wait = untilOnline(most: const Duration(milliseconds: 600));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    sink!.success(['wifi']); // said again, as when its strength changes
    await wait;
    expect(since.elapsed, greaterThan(const Duration(milliseconds: 550)));
  });

  test('one that comes back, or another one, ends it at once', () async {
    now = ['none'];
    var wait = untilOnline(most: const Duration(seconds: 5));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    sink!.success(['mobile']);
    expect(await ends(wait, const Duration(seconds: 1)), true);

    now = ['mobile'];
    wait = untilOnline(most: const Duration(seconds: 5));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    sink!.success(['wifi']);
    expect(await ends(wait, const Duration(seconds: 1)), true);
  });

  test('one that goes does not end it, and a cancel does', () async {
    var stopped = false;
    final wait = untilOnline(stop: () => stopped, most: const Duration(seconds: 5));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    sink!.success(['none']);
    expect(await ends(wait, const Duration(milliseconds: 300)), false);
    stopped = true;
    expect(await ends(wait, const Duration(seconds: 2)), true);
  });
}
