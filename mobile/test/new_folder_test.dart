import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:workmanager/workmanager.dart' show Workmanager;
// ignore: depend_on_referenced_packages
import 'package:workmanager_platform_interface/workmanager_platform_interface.dart';

/// Android's scheduler, which a test has not.
class _Scheduler extends WorkmanagerPlatform {
  @override
  Future<void> initialize(Function callbackDispatcher, {bool isInDebugMode = false}) async {}
  @override
  Future<void> cancelByUniqueName(String uniqueName) async {}
}

// Apart from the Backup page's other tests: a run really begins here, and there is one monitor.
void main() {
  const signal = 'content://com.android.externalstorage.documents/tree/primary%3ADownload%2FSignal';

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 10; i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(const Duration(milliseconds: 100));
    }
  }

  // The emulator, 2026-12-26: all of it was on the server before one could say what stays.
  testWidgets('a new folder waits until its page is left, so that one can say what of it goes', (tester) async {
    final asked = <String>[], messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(const MethodChannel('keptbox/folders'), (c) async {
      asked.add(c.method);
      return switch (c.method) {
        'pick' => {'uri': signal, 'name': 'Signal'},
        'phoneState' => {'sdk': 33, 'battery': 80, 'plugged': false, 'saver': false, 'celsius': 30.0, 'maker': 'x', 'exact': true, 'free': true},
        'list' => <dynamic>[],
        _ => null,
      };
    });
    const net = MethodChannel('dev.fluttercommunity.plus/connectivity');
    messenger.setMockMethodCallHandler(net, (c) async => ['wifi']);
    addTearDown(() => messenger.setMockMethodCallHandler(net, null));
    tester.view
      ..physicalSize = const Size(390, 1500)
      ..devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    messenger.setMockMethodCallHandler(const MethodChannel('com.fluttercandies/photo_manager'), (c) async => c.method == 'requestPermissionExtend' ? 2 : null);
    Workmanager(); // the first one puts its own in place
    WorkmanagerPlatform.instance = _Scheduler();
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues({});
    final api = Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'items': []}), 200)));
    final app = App(api: api, me: Me('robin', 'root', 1 << 30), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
    await settle(tester);
    await tester.tap(find.text('Add a folder'));
    await settle(tester);
    expect(find.text('Starts when you leave this page.'), findsOneWidget);
    var f = (await watchedFolders()).single, now = DateTime.now();
    expect((f.due(now), f.lastRun), (false, null));
    expect(f.due(now.add(const Duration(minutes: 16))), true, reason: 'the app was closed on it');
    expect(asked, isNot(contains('list')));
    if (find.text('Allow background work').evaluate().isNotEmpty) await tester.tapAt(const Offset(10, 10));
    await settle(tester);
    await tester.tap(find.byTooltip('Back').last);
    await settle(tester);
    f = (await watchedFolders()).single;
    expect(f.heldUntil, null);
    await settle(tester);
    expect(asked, contains('list'), reason: 'it begins at once, not at the next check');
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
  });
}
