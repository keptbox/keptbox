import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/screens/account.dart';
import 'package:keptbox/screens/server_page.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

// 2026-12-23, the owner: "is the server scanning my face, what is it doing?" The settings for faces and for the text in
// photos were only on a long page in the browser. For whoever runs the server they are in the app, with how far it is.
void main() {
  setUp(() => SharedPreferences.setMockInitialValues({}));

  App appOf(MockClientHandler answer) {
    final api = Api('https://k', token: 't', client: MockClient(answer));
    return App(api: api, me: Me('robin', 'root', 1 << 30, null, true), connection: Connection(api, remote: api.base), signOut: () async {});
  }

  Future<void> show(WidgetTester tester, App app) async {
    tester.view.physicalSize = const Size(1080, 2400);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(navigatorKey: null, theme: themeOf(KB.light, Brightness.light), home: ServerPage(app: app)));
    await tester.pump(const Duration(milliseconds: 50));
    await tester.pump(const Duration(milliseconds: 50));
  }

  testWidgets('says what the server is doing, follows it, and turns the text in photos on', (tester) async {
    var on = false, read = 0;
    final sent = <String>[];
    final app = appOf((r) async {
      if (r.method == 'PUT') {
        sent.add('${r.url.path} ${r.body}');
        on = true;
        read = 1200;
        return http.Response('', 204);
      }
      if (r.url.path.endsWith('/admin/faces')) return http.Response(jsonEncode({'available': true, 'model': 'light', 'recommended': 'arcface', 'scanned': 900, 'photos': 900}), 200);
      return http.Response(jsonEncode({'available': true, 'on': on, 'read': read, 'photos': 4800}), 200);
    });
    await show(tester, app);
    expect(find.text('Done: all 900 photos read. New ones are read as they come.'), findsOneWidget);
    expect(find.text('Off'), findsOneWidget);
    expect(find.byType(LinearProgressIndicator), findsNothing);
    await tester.tap(find.byType(Switch));
    await tester.pumpAndSettle();
    expect(sent, isEmpty, reason: 'what it takes is said first');
    expect(find.textContaining('0.7 GB of memory'), findsOneWidget);
    await tester.tap(find.text('Turn on').last);
    await tester.pump(const Duration(milliseconds: 400));
    await tester.pump(const Duration(milliseconds: 400));
    expect(sent, ['/api/v1/admin/photo-text {"on":true}']);
    expect(find.text('Working: 1,200 of 4,800 photos read'), findsOneWidget);
    expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, closeTo(.25, .001));
    read = 4800;
    await tester.pump(const Duration(seconds: 6));
    await tester.pump(const Duration(milliseconds: 50));
    expect(find.text('Done: all 4,800 photos read. New ones are read as they come.'), findsOneWidget);
    await tester.pumpWidget(const SizedBox());
    await tester.pump(const Duration(seconds: 20)); // nothing left asking
  });

  testWidgets('the faces: off, light or more accurate, asked first', (tester) async {
    var model = 'light';
    final sent = <String>[];
    final app = appOf((r) async {
      if (r.method == 'PUT') {
        sent.add('${r.url.path} ${r.body}');
        model = jsonDecode(r.body)['model'];
        return http.Response('', 204);
      }
      if (r.url.path.endsWith('/admin/faces')) return http.Response(jsonEncode({'available': true, 'model': model, 'recommended': 'arcface', 'scanned': 900, 'photos': 900}), 200);
      return http.Response(jsonEncode({'available': true, 'on': false, 'read': 0, 'photos': 900}), 200);
    });
    await show(tester, app);
    await tester.tap(find.text('Faces in photos'));
    await tester.pumpAndSettle();
    expect(find.text('Light (SFace)'), findsOneWidget);
    expect(find.text('Recommended for this server'), findsOneWidget);
    await tester.tap(find.text('Off').last);
    await tester.pumpAndSettle();
    expect(find.text('Turn off finding faces?'), findsOneWidget);
    expect(sent, isEmpty);
    await tester.tap(find.text('Turn off').last);
    await tester.pumpAndSettle();
    expect(sent, ['/api/v1/admin/faces {"model":"off"}']);
    expect(find.text('Off'), findsNWidgets(2), reason: 'both are off now');
  });

  testWidgets('an older server says that it is older, instead of showing nothing', (tester) async {
    await show(tester, appOf((r) async => r.url.path.endsWith('/admin/faces')
        ? http.Response(jsonEncode({'available': true, 'model': 'off', 'scanned': 0, 'photos': 1}), 200)
        : http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no'}}), 404)));
    expect(find.text('Text in photos'), findsOneWidget);
    expect(find.text('This server is older than the app. Update it to use this.'), findsOneWidget);
    expect(find.byType(Switch), findsNothing);
  });

  testWidgets('Administration opens this page in the app; the rest is a tap away in the browser', (tester) async {
    final opened = <Object?>[];
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      if (c.method == 'openBrowser') opened.add(c.arguments);
      return true;
    });
    addTearDown(() => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    final app = appOf((r) async => r.url.path.endsWith('/admin/faces')
        ? http.Response(jsonEncode({'available': true, 'model': 'off', 'scanned': 0, 'photos': 1}), 200)
        : http.Response(jsonEncode({'available': true, 'on': false, 'read': 0, 'photos': 1, 'items': []}), 200));
    tester.view.physicalSize = const Size(1080, 4200);
    tester.view.devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: AccountScreen(app: app)));
    await tester.pumpAndSettle();
    // Each group of rows says what it is.
    double y(String s) => tester.getTopLeft(find.text(s).first).dy;
    for (final (group, first) in [('Settings', 'Backup'), ('Your files', 'Jobs'), ('Help', 'Logs')]) {
      expect(y(group), lessThan(y(first)), reason: group);
    }
    await tester.tap(find.text('Administration'));
    await tester.pumpAndSettle();
    expect(opened, isEmpty);
    expect(find.byType(ServerPage), findsOneWidget);
    for (final (row, at) in [('People', 'people'), ('Storage and backup', 'storage'), ('Server', 'server')]) {
      await tester.tap(find.widgetWithText(Row2, row));
      await tester.pump();
      expect(opened.last, 'https://k/admin#$at');
    }
  });
}
