import 'dart:convert';

import 'package:cryptography/cryptography.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/app_login.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  setUp(() {
    SharedPreferences.setMockInitialValues({});
    FlutterSecureStorage.setMockInitialValues({});
  });

  test('the secret is with the sign-ins, not in the preferences a backup has', () async {
    await startAppLogin('https://k');
    expect((await SharedPreferences.getInstance()).getKeys(), isEmpty);
    expect(await const FlutterSecureStorage().readAll(), hasLength(1));
  });


  Api server(List<Map<String, dynamic>> seen) => Api('https://k', client: MockClient((r) async {
        seen.add(jsonDecode(r.body));
        return http.Response(jsonEncode({'user': {'username': 'alice'}, 'root_id': 'root', 'used_bytes': 0}), 200, headers: {'set-cookie': 'kept_session=tok; Path=/'});
      }));

  test('the page gets only a hash, and the secret goes straight to the server', () async {
    final link = Uri.parse(await startAppLogin('https://k'));
    expect(link.path, '/app-login');
    final challenge = link.queryParameters['challenge']!, state = link.queryParameters['state']!;
    expect(challenge, hasLength(43));
    expect(RegExp(r'^[\w-]{16,64}$').hasMatch(state), true);

    final seen = <Map<String, dynamic>>[];
    final done = await finishAppLogin('keptbox://signed-in?code=abc&state=$state', makeApi: (_) => server(seen));
    expect(done!.$2.username, 'alice');
    expect(done.$1.token, 'tok');
    expect(seen.single['code'], 'abc');
    final hash = await Sha256().hash(utf8.encode(seen.single['verifier']));
    expect(base64Url.encode(hash.bytes).replaceAll('=', ''), challenge);
  });

  test('a link nobody asked for does nothing', () async {
    final seen = <Map<String, dynamic>>[];
    expect(await finishAppLogin('keptbox://signed-in?code=abc&state=x', makeApi: (_) => server(seen)), isNull);
    final link = Uri.parse(await startAppLogin('https://k'));
    final state = link.queryParameters['state']!;
    expect(await finishAppLogin('keptbox://signed-in?code=abc&state=wrong', makeApi: (_) => server(seen)), isNull);
    expect(await finishAppLogin('https://evil/?code=abc&state=$state', makeApi: (_) => server(seen)), isNull);
    expect(await finishAppLogin('keptbox://signed-in?state=$state', makeApi: (_) => server(seen)), isNull);
    expect(seen, isEmpty);
  });

  test('a link works once', () async {
    final state = Uri.parse(await startAppLogin('https://k')).queryParameters['state']!;
    final seen = <Map<String, dynamic>>[];
    expect(await finishAppLogin('keptbox://signed-in?code=abc&state=$state', makeApi: (_) => server(seen)), isNotNull);
    expect(await finishAppLogin('keptbox://signed-in?code=abc&state=$state', makeApi: (_) => server(seen)), isNull);
    expect(seen, hasLength(1));
  });
}
