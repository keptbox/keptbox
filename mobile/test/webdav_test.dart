import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/webdav.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show SecretText;

void main() {
  late List<Map<String, dynamic>> held;
  late List<String> calls;
  String? copied, secret;
  var twoFactor = false;

  setUp(() {
    held = [];
    calls = [];
    copied = secret = null;
    twoFactor = false;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (call) async {
      if (call.method == 'Clipboard.setData') copied = (call.arguments as Map)['text'];
      return null;
    });
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'copySecret') secret = (call.arguments as Map)['text'];
      return null;
    });
  });

  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        calls.add('${r.method} ${r.url.path}');
        final id = r.url.pathSegments.last;
        switch (r.method) {
          case 'GET':
            return http.Response(jsonEncode({'items': held}), 200);
          case 'POST':
            final name = jsonDecode(r.body)['name'];
            if (jsonDecode(r.body)['password'] != 'my password') { // asked again (K1781)
              return http.Response(jsonEncode({'error': {'code': 'wrong_password', 'message': 'wrong password'}}), 403);
            }
            if (twoFactor && jsonDecode(r.body)['code'] != '123456') {
              final missing = jsonDecode(r.body)['code'] == null;
              return http.Response(jsonEncode({'error': {'code': missing ? 'totp_required' : 'bad_code', 'message': missing ? 'enter the code' : 'this code is not right'}}), 401);
            }
            held.add({'id': 'a${held.length}', 'name': name, 'created_at': 1, 'last_used_at': null});
            return http.Response(jsonEncode({'secret': 'SECRET-CODE', 'username': 'robin'}), 201);
          case 'PATCH':
            held.firstWhere((a) => a['id'] == id)['name'] = jsonDecode(r.body)['name'];
            return http.Response('', 204);
          default:
            held.removeWhere((a) => a['id'] == id);
            return http.Response('', 204);
        }
      }));

  // A question's text box goes a moment after it closes: the test waits that out.
  void web(String name, Future<void> Function(WidgetTester) body) => testWidgets(name, (tester) async {
        await body(tester);
        await tester.pump(const Duration(seconds: 1));
      });

  Future<void> open(WidgetTester tester) async {
    tester.view.physicalSize = const Size(420, 1000);
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    final api = server();
    final app = App(api: api, me: Me('robin', 'root'), connection: Connection(api, remote: api.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: WebDavScreen(app: app)));
    await tester.pumpAndSettle();
  }

  web('with none yet it asks what it is for, and then shows all three together', (tester) async {
    await open(tester);
    expect(find.text('What is it for?'), findsOneWidget);
    await tester.enterText(find.byType(TextField), 'VLC');
    await tester.tap(find.text('Make'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'my password'); // the password again (K1781)
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    expect(find.text('https://k/dav/'), findsOneWidget);
    expect(find.text('robin'), findsOneWidget);
    expect(find.text('SECRET-CODE'), findsOneWidget);
    expect(find.textContaining('not shown again'), findsOneWidget);
    expect(find.text('VLC'), findsNWidgets(2), reason: 'above the fields, and in the list');
    expect(find.text('Make another'), findsOneWidget);
    await tester.pump(const Duration(seconds: 1)); // the question's field goes a moment after it
  });

  web('each has its own copy button', (tester) async {
    await open(tester);
    await tester.enterText(find.byType(TextField), 'VLC');
    await tester.tap(find.text('Make'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'my password'); // the password again (K1781)
    await tester.tap(find.text('Continue'));
    await tester.pumpAndSettle();
    await tester.tap(find.byTooltip('Copy Password'));
    await tester.pump();
    expect((copied, secret), (null, 'SECRET-CODE'), reason: 'the password is copied as a secret');
    expect(find.widgetWithText(SecretText, 'SECRET-CODE'), findsOneWidget, reason: 'chosen by hand too');
    secret = null;
    await tester.tap(find.byTooltip('Copy Address'));
    await tester.pump();
    expect(copied, 'https://k/dav/');
    await tester.tap(find.byTooltip('Copy User name'));
    await tester.pump();
    expect((copied, secret), ('robin', null));
    await tester.pump(const Duration(seconds: 3));
    await tester.pump(const Duration(seconds: 1));
  });

  web('it asks the password before it makes one, and makes none without it (K1781)', (tester) async {
    await open(tester);
    await tester.enterText(find.byType(TextField), 'VLC');
    await tester.tap(find.text('Make'));
    await tester.pumpAndSettle();
    expect(find.text('Account password'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.startsWith('POST')), isEmpty, reason: 'no password: nothing asked of the server');
    expect(find.text('SECRET-CODE'), findsNothing);
    await tester.pump(const Duration(seconds: 1));
  });

  web('with two-factor on it asks for a code too, and makes none with a wrong one', (tester) async {
    twoFactor = true;
    await open(tester);
    Future<void> make(String code) async {
      await tester.enterText(find.byType(TextField), 'VLC');
      await tester.tap(find.text('Make'));
      await tester.pumpAndSettle();
      await tester.enterText(find.byType(TextField), 'my password');
      await tester.tap(find.text('Continue'));
      await tester.pumpAndSettle();
      expect(find.text('Code from your app, or a recovery code'), findsOneWidget);
      await tester.enterText(find.byType(TextField), code);
      await tester.tap(find.text('Continue'));
      await tester.pumpAndSettle();
    }

    await make('000000');
    expect(find.text('SECRET-CODE'), findsNothing);
    expect(find.textContaining('this code is not right'), findsOneWidget);
    await tester.tap(find.text('Make a password'));
    await tester.pumpAndSettle();
    await make('123456');
    expect(find.text('SECRET-CODE'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5));
  });

  web('going back from the question makes nothing', (tester) async {
    await open(tester);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.startsWith('POST')), isEmpty);
    expect(find.text('Make a password'), findsOneWidget);
    await tester.pump(const Duration(seconds: 1));
  });

  web('those there are listed, with when they were used, and no secret', (tester) async {
    held = [{'id': 'a1', 'name': 'NAS', 'created_at': 1, 'last_used_at': 2}, {'id': 'a2', 'name': 'Old', 'created_at': 1, 'last_used_at': null}];
    await open(tester);
    expect(find.text('What is it for?'), findsNothing);
    expect(find.textContaining('Last used'), findsOneWidget);
    expect(find.textContaining('Never used'), findsOneWidget);
    expect(find.text('Password'), findsNothing);
  });

  web('one can be renamed', (tester) async {
    held = [{'id': 'a1', 'name': 'NAS', 'created_at': 1, 'last_used_at': null}];
    await open(tester);
    await tester.tap(find.byTooltip('Rename'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'Laptop');
    await tester.tap(find.text('Rename').last);
    await tester.pumpAndSettle();
    expect(calls, contains('PATCH /api/v1/me/app-passwords/a1'));
    expect(find.text('Laptop'), findsOneWidget);
    await tester.pump(const Duration(seconds: 1));
  });

  web('one can be deleted, after asking', (tester) async {
    held = [{'id': 'a1', 'name': 'NAS', 'created_at': 1, 'last_used_at': null}];
    await open(tester);
    await tester.tap(find.byTooltip('Delete'));
    await tester.pumpAndSettle();
    expect(calls.where((c) => c.startsWith('DELETE')), isEmpty);
    await tester.tap(find.text('Delete').last);
    await tester.pumpAndSettle();
    expect(calls, contains('DELETE /api/v1/me/app-passwords/a1'));
    expect(find.text('NAS'), findsNothing);
  });
}
