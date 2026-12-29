// The line that breaks off while the vault's own header is being written: the password, the recovery key. What the server took is in force,
// whether its answer came or not, so the person has to be shown it: a recovery key nobody ever saw is a way in that is lost.
import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/vault.dart';
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  String? has, before; // the header the server has, and the copy it keeps of the one it had
  var rev = 0, reading = true;
  var ways = <String>[]; // what happens to each write in turn: 'lost' arrives and its answer does not come back, 'cut' never leaves

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path;
        if (path.endsWith('/me/vault') && r.method == 'PUT') {
          final way = ways.isEmpty ? 'ok' : ways.removeAt(0);
          if (way == 'cut') throw http.ClientException('cut');
          final body = jsonDecode(r.body);
          if (body['revision'] != rev) return http.Response(jsonEncode({'error': {'code': 'stale', 'message': 'the item was changed by someone else'}}), 412);
          before = has;
          has = body['header'];
          rev++;
          if (way == 'lost') throw http.ClientException('lost');
          return http.Response(jsonEncode({'revision': rev}), 200);
        }
        if (path.endsWith('/me/vault')) {
          if (!reading) throw http.ClientException('no line');
          return http.Response(jsonEncode({'header': has, 'revision': rev}), 200);
        }
        if (path.endsWith('/me/vault/items')) return http.Response('{"items":[]}', 200);
        return http.Response('', 404);
      }))
        ..wait = (_) async {};

  Future<bool> keyOpens(String key) async => unlockWithRecovery(jsonDecode(has!), key).then((_) => true, onError: (_) => false);
  Future<bool> passwordOpens(String text) async => unlockWithPassword(jsonDecode(has!), text).then((_) => true, onError: (_) => false);

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('vault-cut');
    has = before = null;
    rev = 0;
    reading = true;
    ways = [];
  });
  tearDown(() => dir.delete(recursive: true));

  Vault fresh() => Vault(api(), 'root', Directory('${dir.path}/t'));
  late String old;
  Future<Vault> made() async {
    final v = fresh();
    await v.load();
    old = await v.create('a long vault password');
    return v;
  }

  test('a new vault whose answer is lost is made all the same, and its recovery key is told', () async {
    ways = ['lost'];
    final v = await made();
    expect(v.isOpen, true);
    expect(await keyOpens(old), true);
  });

  test('with no line at all for a while, making it again finishes the same vault', () async {
    ways = ['lost'];
    reading = false;
    final v = fresh();
    await expectLater(v.create('a long vault password'), throwsA(isA<ApiError>()));
    final there = has;
    reading = true;
    final key = await v.create('a long vault password');
    expect(has, there, reason: 'not another vault over it');
    expect(await keyOpens(key), true);
    expect(await passwordOpens('a long vault password'), true);
  });

  for (final each in const [['ok', 'cut'], ['lost'], ['ok', 'lost']]) {
    test('a new recovery key is told when the writes go: ${each.join(', ')}', () async {
      final v = await made();
      ways = [...each];
      final key = await v.newRecoveryKey();
      expect((await keyOpens(key), await keyOpens(old)), (true, false));
      await v.list();
      expect(before, has, reason: 'the copy of the header before would still open with the old key');
    });

    test('a changed password is no failure when the writes go: ${each.join(', ')}', () async {
      final v = await made();
      ways = [...each];
      await v.changePassword('another long password');
      expect((await passwordOpens('another long password'), await passwordOpens('a long vault password')), (true, false));
      await v.list();
      expect(before, has);
    });
  }

  for (final again in const [false, true]) {
    test('a recovery key in force that nobody was told is made anew and told, once: ${again ? 'the app was closed meanwhile' : 'the vault still open'}', () async {
      var v = await made();
      await v.recoveryShown();
      ways = ['lost'];
      reading = false;
      await expectLater(v.newRecoveryKey(), throwsA(isA<ApiError>()));
      reading = true;
      expect(await keyOpens(old), false, reason: 'the server took the new one');
      if (again) {
        v = fresh();
        await v.load();
        await v.unlock('a long vault password');
      }
      await v.list();
      final late = v.late!;
      expect(await keyOpens(late), true);
      await v.list();
      expect((v.late, await keyOpens(late)), (late, true), reason: 'not another one while this waits to be shown');
      await v.recoveryShown();
      final there = has;
      await v.list();
      expect((v.late, has), (null, there));
    });
  }

  test('a key that is on the screen, or never reached the server, is not made anew', () async {
    final v = await made();
    await v.recoveryShown();
    final key = await v.newRecoveryKey();
    await v.recoveryShown();
    ways = ['cut'];
    await expectLater(v.newRecoveryKey(), throwsA(isA<ApiError>()));
    await v.list();
    expect((v.late, await keyOpens(key)), (null, true));
  });

  test('a new recovery key that never arrived is not told, and the old one goes on opening the vault', () async {
    final v = await made();
    ways = ['cut'];
    await expectLater(v.newRecoveryKey(), throwsA(isA<ApiError>()));
    expect(await keyOpens(old), true);
    expect(await keyOpens(await v.newRecoveryKey()), true, reason: 'and it can be asked for again');
  });

  test('a password whose answer never came is not undone by the next change', () async {
    final v = await made();
    ways = ['lost'];
    reading = false;
    await expectLater(v.changePassword('taken all the same'), throwsA(isA<ApiError>()));
    reading = true;
    expect(await keyOpens(await v.newRecoveryKey()), true);
    expect((await passwordOpens('taken all the same'), await passwordOpens('a long vault password')), (true, false));
  });

  test('a change on another device meanwhile is still said, never written over', () async {
    final v = await made(), other = fresh();
    await other.load();
    await other.unlock('a long vault password');
    await other.changePassword('from the other device');
    final there = has;
    await expectLater(v.changePassword('from here'), throwsA(isA<ApiError>().having((e) => e.code, 'code', 'stale')));
    expect(has, there);
  });

  test('the copy that still opens with the old key is written over in the end, whatever else failed meanwhile', () async {
    final v = await made();
    ways = ['ok', 'cut'];
    await v.newRecoveryKey();
    expect(before == has, false, reason: 'the line broke before the copy was written over');
    ways = ['cut'];
    await expectLater(v.changePassword('another long password'), throwsA(isA<ApiError>()));
    await v.list();
    expect(before == has, true, reason: 'the server still keeps a copy that the old recovery key opens');
  });
}
