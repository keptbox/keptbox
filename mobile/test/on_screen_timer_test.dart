import 'dart:async';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/on_screen_timer.dart';

void main() {
  Future<void> to(WidgetTester tester, List<AppLifecycleState> states) async {
    for (final s in states) {
      tester.binding.handleAppLifecycleStateChanged(s);
    }
  }

  const leave = [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused];
  const back = [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed];

  testWidgets('a periodic one rests behind the screen and comes at once when the app is back', (tester) async {
    var n = 0;
    final timer = OnScreenTimer.periodic(const Duration(seconds: 2), (_) => n++);
    await tester.pump(const Duration(seconds: 2));
    await tester.pump(const Duration(seconds: 2));
    expect(n, 2);
    await to(tester, leave);
    for (var i = 0; i < 100; i++) {
      await tester.pump(const Duration(seconds: 2));
    }
    expect(n, 2, reason: 'nobody looks');
    await to(tester, back);
    expect(n, 3);
    await tester.pump(const Duration(seconds: 2));
    expect(n, 4, reason: 'and it goes on as before');
    timer.cancel();
    await tester.pump(const Duration(seconds: 10));
    expect((n, timer.isActive), (4, false));
  });

  testWidgets('one that something waits for comes seldom behind the screen', (tester) async {
    var n = 0;
    final timer = OnScreenTimer.periodic(const Duration(seconds: 15), (_) => n++, away: const Duration(minutes: 5));
    await to(tester, leave);
    for (var i = 0; i < 40; i++) {
      await tester.pump(const Duration(seconds: 15)); // ten minutes
    }
    expect(n, 2);
    await to(tester, back);
    expect(n, 3);
    timer.cancel();
  });

  testWidgets('a single one whose time came behind the screen comes when the app is back, once', (tester) async {
    var n = 0;
    final timer = OnScreenTimer(const Duration(seconds: 5), () => n++);
    await to(tester, leave);
    await tester.pump(const Duration(minutes: 1));
    expect((n, timer.isActive), (0, true));
    await to(tester, back);
    expect((n, timer.isActive), (1, false));
    await to(tester, leave);
    await to(tester, back);
    expect(n, 1);
  });

  testWidgets('a single one whose time has not come yet keeps it', (tester) async {
    var n = 0;
    OnScreenTimer(const Duration(seconds: 5), () => n++);
    await to(tester, leave);
    await tester.pump(const Duration(seconds: 1));
    await to(tester, back);
    expect(n, 0);
    await tester.pump(const Duration(seconds: 4));
    expect(n, 1);
  });

  testWidgets('beside another app it is still on screen', (tester) async {
    var n = 0;
    final Timer timer = OnScreenTimer.periodic(const Duration(seconds: 1), (_) => n++);
    await to(tester, [AppLifecycleState.inactive]);
    await tester.pump(const Duration(seconds: 1));
    expect(n, 1);
    await to(tester, [AppLifecycleState.resumed]);
    timer.cancel();
  });
}
