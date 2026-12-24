import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';

// 2026-12-23, the owner: On this day stood too far from the bar above it on Photos. Half the room.
void main() {
  testWidgets('a heading with a button and little room over it stands half as far down', (tester) async {
    Future<double> above(double? top) async {
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.light, Brightness.light),
        home: Scaffold(body: Align(alignment: Alignment.topLeft, child: top == null ? Heading('On this day', trailing: IconButton(onPressed: () {}, icon: const Icon(Icons.close, size: 18))) : Heading('On this day', top: top, trailing: IconButton(onPressed: () {}, icon: const Icon(Icons.close, size: 18))))),
      ));
      return tester.getTopLeft(find.text('On this day')).dy;
    }

    final before = await above(null), now = await above(7);
    expect(now / before, closeTo(.5, .06), reason: '$before → $now');
  });
}
