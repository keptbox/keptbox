import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/ui/theme.dart';

// The phone's own bars take the page's colour: up to Android 14 they were a grey strip above a light page and a
// black one below it, and dark icons over a picture on black.
void main() {
  Widget on(KB kb, Brightness b, Widget home) => MaterialApp(
        theme: themeOf(kb, b),
        builder: (c, child) => AnnotatedRegion(value: phoneBars(c.kb, b), child: child!),
        home: home,
      );

  testWidgets('a page without a bar of its own', (tester) async {
    await tester.pumpWidget(on(KB.light, Brightness.light, const Scaffold()));
    var now = SystemChrome.latestStyle!;
    expect((now.statusBarColor, now.statusBarIconBrightness), (Colors.transparent, Brightness.dark));
    expect((now.systemNavigationBarColor, now.systemNavigationBarIconBrightness), (KB.light.bg, Brightness.dark));
    await tester.pumpWidget(const SizedBox());
    await tester.pumpWidget(on(KB.dark, Brightness.dark, Scaffold(appBar: AppBar())));
    now = SystemChrome.latestStyle!;
    expect((now.statusBarColor, now.statusBarIconBrightness), (Colors.transparent, Brightness.light));
    expect((now.systemNavigationBarColor, now.systemNavigationBarIconBrightness), (KB.dark.bg, Brightness.light));
  });

  testWidgets('a picture on black has light icons in the light theme too, and only while it is open', (tester) async {
    final nav = GlobalKey<NavigatorState>();
    await tester.pumpWidget(on(KB.light, Brightness.light, Navigator(key: nav, onGenerateRoute: (_) => MaterialPageRoute(builder: (_) => Scaffold(appBar: AppBar())))));
    expect(SystemChrome.latestStyle!.statusBarIconBrightness, Brightness.dark);
    nav.currentState!.push(MaterialPageRoute(builder: (_) => MediaFrame(bar: AppBar(backgroundColor: Colors.black54), child: const SizedBox())));
    await tester.pumpAndSettle();
    var now = SystemChrome.latestStyle!;
    expect((now.statusBarIconBrightness, now.systemNavigationBarColor, now.systemNavigationBarIconBrightness), (Brightness.light, Colors.black, Brightness.light));
    nav.currentState!.pop();
    await tester.pumpAndSettle();
    now = SystemChrome.latestStyle!;
    expect((now.statusBarIconBrightness, now.systemNavigationBarColor), (Brightness.dark, KB.light.bg));
  });

  // Android 15 draws the app under the three buttons, and laid a strip of its own over it: grey on a dark page, and dark
  // with dark buttons once the theme changed while the app was open (the trial on Android 15, 2026-12-26).
  testWidgets('the phone lays no strip of its own under its buttons', (tester) async {
    for (final (kb, b) in [(KB.light, Brightness.light), (KB.dark, Brightness.dark)]) {
      expect(phoneBars(kb, b).systemNavigationBarContrastEnforced, isFalse);
    }
    expect(OnBlack.bars.systemNavigationBarContrastEnforced, isFalse);
  });
}
