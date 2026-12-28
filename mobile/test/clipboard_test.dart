// What is copied and is a secret says so to the phone, however it is copied.
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/clipboard.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';

void main() {
  late List<String> plain, secret;
  Object? native; // what the native side throws

  setUp(() {
    plain = [];
    secret = [];
    native = null;
    final messenger = TestWidgetsFlutterBinding.ensureInitialized().defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') plain.add((call.arguments as Map)['text'] as String);
      return null;
    });
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method != 'copySecret') return null;
      if (native != null) throw native!;
      secret.add((call.arguments as Map)['text'] as String);
      return null;
    });
    addTearDown(() {
      messenger.setMockMethodCallHandler(SystemChannels.platform, null);
      messenger.setMockMethodCallHandler(platform, null);
    });
  });

  Future<void> show(WidgetTester tester, Widget what) => tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: Scaffold(body: Center(child: what))));

  test('a secret goes the marked way, anything else the plain one', () async {
    await copyText('an address');
    await copyText('KEY-1', secret: true);
    expect([plain, secret], [['an address'], ['KEY-1']]);
  });

  test('where the phone has no such mark it is copied all the same', () async {
    native = MissingPluginException();
    await copyText('KEY-1', secret: true);
    native = PlatformException(code: 'no');
    await copyText('KEY-2', secret: true);
    expect(plain, ['KEY-1', 'KEY-2']);
  });

  testWidgets('the copy button', (tester) async {
    await show(tester, const Column(mainAxisSize: MainAxisSize.min, children: [CopyButton(text: 'KEY-1', secret: true), CopyButton(text: 'https://k/s/1')]));
    await tester.tap(find.text('Copy').first);
    await tester.tap(find.text('Copy').last);
    await tester.pump();
    expect((plain.single, secret.single), ('https://k/s/1', 'KEY-1'));
    expect(find.text('Copied'), findsNWidgets(2));
    await tester.pump(const Duration(seconds: 3));
  });

  testWidgets('a secret chosen by hand: copied as one, and offered to no other app', (tester) async {
    await show(tester, const SecretText('ABCDE FGHJK'));
    final text = tester.getRect(find.byType(SecretText));
    await tester.longPressAt(text.centerLeft + const Offset(20, 0));
    await tester.pumpAndSettle();
    expect([for (final b in tester.widgetList<TextSelectionToolbarTextButton>(find.byType(TextSelectionToolbarTextButton))) (b.child as Text).data], ['Copy', 'Select all'], reason: 'no Share, no search, no translation');
    await tester.tap(find.text('Copy'));
    await tester.pumpAndSettle();
    expect([plain, secret], [isEmpty, ['ABCDE']]);
    expect(find.text('Copy'), findsNothing, reason: 'the menu has gone');
    await tester.longPressAt(text.centerLeft + const Offset(20, 0));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Select all'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Copy'));
    await tester.pumpAndSettle();
    expect([plain, secret.last], [isEmpty, 'ABCDE FGHJK']);
  });
}
