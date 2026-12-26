// The phone's question whether KeptBox may see the photos, asked from two places at once. On Android 12 and older the
// second question swallowed the answer to the first (the trial on Android 9, 2026-12-26): the backup that had just been
// switched on waited for that answer for good, and nothing went.
import 'dart:async';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/phone.dart';
import 'package:photo_manager/photo_manager.dart';

/// The library's side on the phone: one question at a time. A second one is told "no" at once, and the first one's
/// answer goes nowhere, for only the last listener is kept.
class _Asks {
  Completer<int>? _first;
  int asked = 0;
  bool granted = false, _lost = false;

  Future<int> ask() {
    asked++;
    if (granted) return Future.value(PermissionState.authorized.index);
    if (_first != null) {
      _lost = true;
      return Future.value(PermissionState.denied.index);
    }
    return (_first = Completer()).future;
  }

  void answer(bool yes) {
    granted = yes;
    final first = _first;
    _first = null;
    if (!_lost) first?.complete((yes ? PermissionState.authorized : PermissionState.denied).index);
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _Asks asks;
  setUp(() {
    asks = _Asks();
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('com.fluttercandies/photo_manager'), (call) async => call.method == 'requestPermissionExtend' ? await asks.ask() : null);
  });

  test('asked from two places at once, both hear the answer, and the person is asked once', () async {
    final a = RealPhone(ask: true).hasPermission(), b = RealPhone(ask: true).hasPermission();
    await pumpEventQueue();
    asks.answer(true);
    expect(await Future.wait([a, b]).timeout(const Duration(seconds: 2)), [true, true]);
    expect(asks.asked, 1);
  });

  test('a no is a no for both, and the next time it asks again', () async {
    final a = RealPhone(ask: true).hasPermission(), b = RealPhone(ask: true).hasPermission();
    await pumpEventQueue();
    asks.answer(false);
    expect(await Future.wait([a, b]).timeout(const Duration(seconds: 2)), [false, false]);
    final c = RealPhone(ask: true).hasPermission();
    await pumpEventQueue();
    asks.answer(true);
    expect(await c.timeout(const Duration(seconds: 2)), isTrue);
    expect(asks.asked, 2);
  });
}
