import 'dart:io';

import 'package:flutter/widgets.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/window_opens.dart';

/// Android starts the whole app with nobody there, for a backup in the background or as Bluetooth comes on (2026-12-27).
void main() {
  void state(WidgetTester tester, AppLifecycleState s) => tester.binding.handleAppLifecycleStateChanged(s);

  testWidgets('started with no window, it waits for one, however long that takes', (tester) async {
    tester.binding.resetInternalState();
    bool? waited;
    windowOpens().then((w) => waited = w);
    await tester.pump(const Duration(days: 3));
    expect(waited, null, reason: 'nobody opened it');
    state(tester, AppLifecycleState.inactive);
    await tester.pump(const Duration(milliseconds: 20));
    expect(waited, null, reason: 'on its way to the front');
    state(tester, AppLifecycleState.resumed);
    await tester.pump();
    expect(waited, true);
  });

  testWidgets('opened by the person, it does not wait', (tester) async {
    state(tester, AppLifecycleState.resumed);
    expect(await windowOpens(), false);
  });

  testWidgets('with a question of Android over it, it is there all the same', (tester) async {
    tester.binding.resetInternalState();
    bool? waited;
    windowOpens().then((w) => waited = w);
    state(tester, AppLifecycleState.inactive);
    await tester.pump(const Duration(milliseconds: 499));
    expect(waited, null);
    await tester.pump(const Duration(milliseconds: 2));
    expect(waited, true);
  });

  testWidgets('opened and closed again before it was ready is no window', (tester) async {
    tester.binding.resetInternalState();
    state(tester, AppLifecycleState.detached);
    bool? waited;
    windowOpens().then((w) => waited = w);
    await tester.pump(const Duration(hours: 1));
    expect(waited, null);
    state(tester, AppLifecycleState.resumed);
    await tester.pump();
    expect(waited, true);
  });

  test('the app waits for it before it draws a page, or asks the server anything', () {
    final main = File('lib/main.dart').readAsStringSync(), waits = main.indexOf('await windowOpens()'), draws = main.indexOf('runApp(const KeptBoxApp())');
    expect(waits, isPositive);
    expect(draws, greaterThan(waits));
    // The music's service is waited for by whoever started it.
    expect(main.indexOf('await AudioService.init('), lessThan(waits));
    // Meanwhile a backup in the background has written, and the phone may have changed its language.
    expect(main.indexOf('await prefs.reload();'), allOf(greaterThan(waits), lessThan(draws)));
    expect(main.lastIndexOf('await I18n.load('), allOf(greaterThan(waits), lessThan(draws)));
    expect(File('android/app/src/main/kotlin/app/keptbox/keptbox/MainActivity.kt').readAsStringSync(),
        matches(RegExp(r'fun configureFlutterEngine\(flutterEngine: FlutterEngine\) \{\s+super\.configureFlutterEngine\(flutterEngine\)\s+(//.*\s+)*flutterEngine\.localizationPlugin\.sendLocalesToFlutter\(resources\.configuration\)')),
        reason: 'the new language is said only then');
    // The phone's name comes from the window.
    expect(main.indexOf("'deviceName'"), greaterThan(waits));
  });

  // A backup in the background has an engine of its own, and the music plugin started the whole app for it, which then stayed.
  test('an engine that is not the app\'s own has nothing to do with the music (third_party/audio_service/KEPTBOX.md)', () {
    expect(File('pubspec.yaml').readAsStringSync(), contains('  audio_service:\n    path: third_party/audio_service\n'));
    final plugin = File('third_party/audio_service/android/src/main/java/com/ryanheise/audioservice/AudioServicePlugin.java').readAsStringSync();
    expect(plugin, matches(RegExp(r'loadingMain = true;\s+try \{\s+flutterEngine = new FlutterEngine\(')));
    expect('new FlutterEngine('.allMatches(plugin), hasLength(1));
    expect(plugin, matches(RegExp(r'void onAttachedToEngine\(FlutterPluginBinding binding\) \{\s+others = !loadingMain;\s+if \(others\) return;')));
    expect(plugin, matches(RegExp(r'void onDetachedFromEngine\(FlutterPluginBinding binding\) \{\s+if \(others\) return;')));
  });
}
