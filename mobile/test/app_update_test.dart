import 'dart:convert';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/app_update.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:shared_preferences/shared_preferences.dart';

// A newer app, told on Home (ADR 0049).
void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    final u = AppUpdate.instance;
    u.version = null;
    u.newest = null;
    u.url = null;
  });

  Api server(Object answer) => Api('https://k', client: MockClient((r) async {
        expect(r.url.path, '/api/v1/updates/app');
        return http.Response(jsonEncode(answer), 200);
      }));

  test('newer is told as the server tells it', () {
    for (final (latest, current, want) in [
      ('1.2.3', '1.2.2', true), ('v1.10.0', '1.9.9', true), ('2.0.0', '1.99.99', true),
      ('1.2.3', '1.2.3', false), ('1.2.2', '1.2.3', false),
      ('1.2.3', 'dev', false), ('1.2.3', 'cde60aa', false), ('nonsense', '1.0.0', false), ('1.2', '1.0.0', false),
    ]) {
      expect(newerVersion(latest, current), want, reason: '$latest over $current');
    }
  });

  test('a newer app is told, and Later keeps it quiet until the next one', () async {
    final u = AppUpdate.instance;
    await u.check(server({'version': '1.3.0', 'url': 'https://example.com/KeptBox.apk'}), current: '1.2.0');
    expect((u.version, u.url), ('1.3.0', 'https://example.com/KeptBox.apk'));
    await u.later();
    expect(u.version, isNull);
    expect(u.newest, '1.3.0', reason: 'still known, for Account\'s row');
    expect(await u.check(server({'version': '1.3.0', 'url': 'https://example.com/KeptBox.apk'}), current: '1.2.0'), true);
    expect(u.version, isNull, reason: 'the same version again after Later');
    await u.check(server({'version': '1.4.0', 'url': 'https://example.com/KeptBox.apk'}), current: '1.2.0');
    expect(u.version, '1.4.0', reason: 'the next one');
  });

  test('not told: the same version, a build without a number, nothing known, a link that is not https', () async {
    final u = AppUpdate.instance;
    await u.check(server({'version': '1.2.0', 'url': 'https://example.com/a.apk'}), current: '1.2.0');
    await u.check(server({'version': '9.0.0', 'url': 'https://example.com/a.apk'}), current: 'dev');
    await u.check(server(<String, Object>{}), current: '1.2.0');
    await u.check(server({'version': '9.0.0', 'url': 'http://example.com/a.apk'}), current: '1.2.0');
    await u.check(server({'version': '9.0.0', 'url': 'javascript:alert(1)'}), current: '1.2.0');
    expect(await u.check(Api('https://k', client: MockClient((r) async => http.Response('nope', 404))), current: '1.2.0'), false);
    expect((u.version, u.newest), (null, null));
  });

  testWidgets('the card is one line: which version, Download, and a cross to put it away', (tester) async {
    var downloads = 0, laters = 0;
    await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        home: Scaffold(body: AppUpdateCard(version: '1.3.0', onDownload: () => downloads++, onLater: () => laters++))));
    expect(find.text('KeptBox 1.3.0 is out'), findsOneWidget);
    expect(tester.getSize(find.byKey(const ValueKey('app-update'))).height, lessThan(60), reason: 'one line, not a card to read');
    expect(find.byTooltip('Hide until the next version'), findsOneWidget);
    await tester.tap(find.byKey(const ValueKey('app-update-download')));
    await tester.tap(find.byKey(const ValueKey('app-update-later')));
    expect((downloads, laters), (1, 1));
  });
}
