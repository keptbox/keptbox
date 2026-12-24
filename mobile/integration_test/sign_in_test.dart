// The app on a real device or simulator, against a real server: it starts, signs in, and shows its home.
// Run with a demo server (tools/emu/demo-server.sh, or on the Mac as in tools/ios/README.md):
//   flutter test integration_test/sign_in_test.dart -d <device> --dart-define=KEPT_SERVER=http://127.0.0.1:18080
import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:integration_test/integration_test.dart';
import 'package:keptbox/i18n.dart';
import 'package:keptbox/main.dart' as app;
import 'package:keptbox/screens/shell.dart';

const server = String.fromEnvironment('KEPT_SERVER', defaultValue: 'http://127.0.0.1:18080');
const user = String.fromEnvironment('KEPT_USER', defaultValue: 'robin');
const password = String.fromEnvironment('KEPT_PASSWORD', defaultValue: 'correct horse battery');

/// Pumps until [what] is there, without waiting for every spinner to stop.
Future<void> until(WidgetTester tester, Finder what, {Duration within = const Duration(seconds: 30)}) async {
  final end = DateTime.now().add(within);
  while (DateTime.now().isBefore(end)) {
    await tester.pump(const Duration(milliseconds: 200));
    if (what.evaluate().isNotEmpty) return;
  }
  fail('not seen within $within: $what');
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets('starts, signs in to the server, shows home', (tester) async {
    await app.main();
    await until(tester, find.text(t('Sign in')));
    final fields = find.byType(TextField);
    await tester.enterText(fields.at(0), server);
    await tester.enterText(fields.at(1), user);
    await tester.enterText(fields.at(2), password);
    await tester.tap(find.text(t('Sign in')));
    await until(tester, find.byType(Shell));
    expect(find.text(t('Something went wrong')), findsNothing);
  });
}
