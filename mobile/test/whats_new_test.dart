import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/whats_new.dart';
import 'package:shared_preferences/shared_preferences.dart';

// What an update brought, shown once.
void main() {
  Future<int?> seen() async => (await SharedPreferences.getInstance()).getInt(WhatsNew.seenKey);

  test('a first install has nothing new, now or after the sign-in', () async {
    SharedPreferences.setMockInitialValues({});
    expect(await WhatsNew.due(signedIn: false), false);
    expect(await WhatsNew.due(signedIn: true), false, reason: 'signed in a moment later');
  });

  test('an update of an app that was signed in is told, until it was seen', () async {
    SharedPreferences.setMockInitialValues({}); // from before there was such a list
    expect(await WhatsNew.due(signedIn: true), true);
    expect(await WhatsNew.due(signedIn: true), true, reason: 'not shown yet');
    SharedPreferences.setMockInitialValues({WhatsNew.seenKey: WhatsNew.number - 1});
    expect(await WhatsNew.due(signedIn: true), true);
    SharedPreferences.setMockInitialValues({WhatsNew.seenKey: WhatsNew.number});
    expect(await WhatsNew.due(signedIn: true), false);
    SharedPreferences.setMockInitialValues({WhatsNew.seenKey: WhatsNew.number + 1});
    expect(await WhatsNew.due(signedIn: true), false, reason: 'an older app put back has nothing new');
  });

  test('signed out as the update came: not told later either', () async {
    SharedPreferences.setMockInitialValues({WhatsNew.seenKey: WhatsNew.number - 1});
    expect(await WhatsNew.due(signedIn: false), false);
    expect(await seen(), WhatsNew.number);
  });

  testWidgets('a few short lines, and one button that puts it away', (tester) async {
    SharedPreferences.setMockInitialValues({});
    expect(WhatsNew.lines.length, inInclusiveRange(1, 4));
    tester.view.physicalSize = const Size(320, 480); // a small phone, with large text
    tester.view.devicePixelRatio = 1;
    tester.platformDispatcher.textScaleFactorTestValue = 1.6;
    addTearDown(tester.view.reset);
    addTearDown(tester.platformDispatcher.clearAllTestValues);
    await tester.pumpWidget(MaterialApp(
      theme: themeOf(KB.dark, Brightness.dark),
      home: Builder(builder: (c) => Scaffold(body: TextButton(onPressed: () => WhatsNew.show(c), child: const Text('go')))),
    ));
    await tester.tap(find.text('go'));
    await tester.pumpAndSettle();
    expect(tester.takeException(), isNull);
    expect(find.text('What’s new'), findsOneWidget);
    expect(await seen(), WhatsNew.number);
    for (final l in WhatsNew.lines) {
      expect(find.text(l.$2), findsOneWidget);
    }
    await tester.tap(find.byKey(const ValueKey('whats-new-ok')));
    await tester.pumpAndSettle();
    expect(find.text('What’s new'), findsNothing);
  });
}
