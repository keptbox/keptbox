import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/screens/file_sheet.dart' show SheetAction;
import 'package:keptbox/screens/files.dart' show FileCard;
import 'package:keptbox/screens/vault.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  final fixture = jsonDecode(File('test/fixtures/vault/vault.json').readAsStringSync()) as Map<String, dynamic>;
  final header = fixture['header'], recovery = fixture['recovery'] as String;
  late Directory dir;

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('vault-share');
  });
  tearDown(() => dir.delete(recursive: true));

  testWidgets('a failed app handoff removes the opened copy and the vault can still lock', (tester) async {
    FlutterSecureStorage.setMockInitialValues({});
    final sealed = File('test/fixtures/vault/one.kbv').readAsBytesSync();
    final api = Api('https://k', client: MockClient((r) async {
      if (r.url.path.endsWith('/me/vault')) return http.Response(jsonEncode({'header': jsonEncode(header), 'revision': 1}), 200);
      if (r.url.path.endsWith('/me/vault/items')) {
        return http.Response(jsonEncode({'items': [
          {'id': 'sealed', 'rev': 1, 'size': sealed.length, 'meta': fixture['files']['one']['meta']},
        ]}), 200);
      }
      if (r.url.path.endsWith('/content')) return http.Response.bytes(sealed, 200);
      return http.Response('', 404);
    }));
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const paths = MethodChannel('plugins.flutter.io/path_provider');
    messenger.setMockMethodCallHandler(paths, (_) async => dir.path);
    String? handedPath;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'shareTargets') return [{'label': 'Mail', 'target': 'mail/Send'}];
      if (call.method == 'shareFiles') {
        handedPath = call.arguments['items'].single as String;
        expect(File(handedPath!).existsSync(), isTrue);
        throw PlatformException(code: 'share', message: 'App was removed');
      }
      if (call.method == 'vaultSeal') throw PlatformException(code: 'no-native-cipher');
      return null;
    });
    addTearDown(() {
      messenger.setMockMethodCallHandler(platform, null);
      messenger.setMockMethodCallHandler(paths, null);
    });

    Future<void> until(bool Function() done) async {
      final end = DateTime.now().add(const Duration(seconds: 10));
      await tester.runAsync(() async {
        while (!done() && DateTime.now().isBefore(end)) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
          await tester.pump(const Duration(milliseconds: 50));
        }
      });
      expect(done(), isTrue);
    }

    await tester.runAsync(() => tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: VaultScreen(api: api, me: Me('robin', 'root')))));
    await until(() => find.text('Open the vault').evaluate().isNotEmpty);
    await tester.tap(find.text('Forgot it? Use the recovery key'));
    await tester.pump();
    await tester.enterText(find.byType(TextField), recovery);
    await tester.runAsync(() => tester.tap(find.text('Open the vault')));
    await until(() => find.byType(FileCard).evaluate().isNotEmpty);
    await tester.tap(find.descendant(of: find.byType(FileCard), matching: find.byTooltip('More actions')));
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(SheetAction, 'Share'));
    await tester.pumpAndSettle();
    await tester.runAsync(() => tester.tap(find.text('Mail')));
    await until(() => handedPath != null && !File(handedPath!).existsSync() && find.text('Something went wrong').evaluate().isNotEmpty);
    await tester.tapAt(const Offset(30, 40));
    await tester.pumpAndSettle();
    await tester.runAsync(() => tester.tap(find.byTooltip('Lock')));
    await until(() => find.text('Open the vault').evaluate().isNotEmpty);

    // Closed (swiped away) while the app lives on for a transfer: opened again it asks at once, whatever the grace.
    if (find.text('Forgot it? Use the recovery key').evaluate().isNotEmpty) await tester.tap(find.text('Forgot it? Use the recovery key'));
    await tester.pump();
    await tester.enterText(find.byType(TextField), recovery);
    await tester.runAsync(() => tester.tap(find.text('Open the vault')));
    await until(() => find.byType(FileCard).evaluate().isNotEmpty);
    void go(List<AppLifecycleState> states) => states.forEach(tester.binding.handleAppLifecycleStateChanged);
    go([AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused, AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed]);
    await tester.pump();
    expect(find.byType(FileCard), findsOneWidget, reason: 'a moment away is no closing');
    go([AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused, AppLifecycleState.detached, AppLifecycleState.resumed]);
    await until(() => find.text('Open the vault').evaluate().isNotEmpty);
  });
}
