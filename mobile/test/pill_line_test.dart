import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/screens/backup.dart';

// The "when" choices of a backup on one line, not two (K1605).
void main() {
  Widget pills(int chosen) => MaterialApp(
        home: Scaffold(
          body: SingleChildScrollView(
            child: Column(children: [
              const SizedBox(height: 300),
              PillLine(chosen: chosen, children: [
                // As wide as the real ones in a phone's font: six together are about twice a phone's width.
                for (final l in ['Soon after you take them', 'Every hour', 'Every 12 hours', 'Every day', 'Other interval', 'On chosen days'])
                  SizedBox(width: 110, height: 38, child: Text(l, key: ValueKey(l), style: const TextStyle(fontSize: 2))),
              ]),
              const SizedBox(height: 900),
            ]),
          ),
        ),
      );

  Future<void> phone(WidgetTester tester) async {
    tester.view.physicalSize = const Size(360, 740);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
  }

  testWidgets('the choices are on one line, the chosen one in sight', (tester) async {
    await phone(tester);
    await tester.pumpWidget(pills(5));
    await tester.pump();
    final first = tester.getTopLeft(find.byKey(const ValueKey('Soon after you take them'))).dy;
    for (final l in ['Every hour', 'Every day', 'On chosen days']) {
      expect(tester.getTopLeft(find.byKey(ValueKey(l))).dy, first, reason: '$l on the same line');
    }
    final last = tester.getRect(find.byKey(const ValueKey('On chosen days')));
    expect(last.left, greaterThanOrEqualTo(0));
    expect(last.right, lessThanOrEqualTo(360), reason: 'the chosen one, at the end, slid into sight');
    expect(tester.getTopLeft(find.byType(PillLine)).dy, 300, reason: 'the sheet around it did not move');
  });

  testWidgets('with the first chosen, the line starts at its beginning', (tester) async {
    await phone(tester);
    await tester.pumpWidget(pills(0));
    await tester.pump();
    expect(tester.getTopLeft(find.byKey(const ValueKey('Soon after you take them'))).dx, greaterThanOrEqualTo(22));
    expect(tester.getRect(find.byKey(const ValueKey('On chosen days'))).left, greaterThan(360), reason: 'off to the side, to slide to');
  });
}
