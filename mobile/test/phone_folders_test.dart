import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/phone.dart' show forgetPhone;
import 'package:keptbox/phone_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

const _tree = 'content://com.android.externalstorage.documents/tree/primary%3A';

// The folders' settings on the server (ADR 0110).
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final said = <(String, dynamic)>[];
  var status = 204;
  var phones = <Map<String, dynamic>>[];
  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (r.method == 'GET') return http.Response.bytes(utf8.encode(jsonEncode({'items': phones})), 200);
        said.add(('${r.method} ${r.url.path.split('/').last}', r.body.isEmpty ? null : jsonDecode(r.body)));
        return http.Response(status == 204 ? '' : '{"error":{"code":"x","message":"x"}}', status);
      }));
  Future<void> watch(List<WatchedFolder> folders) async => (await SharedPreferences.getInstance()).setStringList('camera-folders', [for (final f in folders) jsonEncode(f)]);

  setUp(() {
    SharedPreferences.setMockInitialValues({});
    said.clear();
    status = 204;
    phones = [];
  });

  test('said when it changed, not when a backup went, and never what goes into the vault', () async {
    await sayFolders(api(), 'root');
    expect(said, isEmpty, reason: 'nothing is backed up, and nothing was said');
    final f = WatchedFolder('${_tree}Notes', 'Notes', dest: 'Notes', without: ['Old']);
    await watch([f, WatchedFolder('${_tree}Diary', 'Diary', dest: 'My secret place', toVault: true)]);
    await sayFolders(api(), 'root');
    expect(said.single.$1, startsWith('PUT '));
    expect(jsonEncode(said.single.$2), allOf(contains('Notes'), isNot(contains('secret')), isNot(contains('Diary'))));
    expect((said.single.$2['folders'] as List).single.keys, isNot(anyOf(contains('last'), contains('on'), contains('cut'))));
    await foldersRan([f], DateTime(2026, 12, 26));
    await sayFolders(api(), 'root');
    expect(said, hasLength(1), reason: 'when it ran is nothing to say');
    await updateFolder((await watchedFolders()).first.uri, (now) => now.copyWith(wifiOnly: false));
    await sayFolders(api(), 'root');
    expect((said.length, said.last.$1), (2, said.first.$1), reason: 'the same phone');
    await sayFolders(api(), 'another account');
    expect(said, hasLength(3));
    await watch([]);
    await sayFolders(api(), 'another account');
    expect(said.last.$1, startsWith('DELETE '));
  });

  // The emulator, 2026-12-26: a backup in the background knows no model, and "KeptBox Android" took the place of the phone's name.
  test('a backup in the background says the name the app knew', () async {
    addTearDown(() => Api.device = Api.app);
    await watch([WatchedFolder('${_tree}Notes', 'Notes')]);
    await sayFolders(api(), 'root');
    Api.device = 'KeptBox Android (Xiaomi 21081111RG; Android 11)';
    await sayFolders(api(), 'root');
    expect((said.length, said.last.$2['name']), (2, 'Xiaomi 21081111RG'), reason: 'a name learned later is said');
    Api.device = Api.app;
    await sayFolders(api(), 'root');
    expect(said, hasLength(2));
    await updateFolder('${_tree}Notes', (now) => now.copyWith(wifiOnly: false));
    await sayFolders(api(), 'root');
    expect((said.length, said.last.$2['name']), (3, 'Xiaomi 21081111RG'));
  });

  test('a server that did not take it hears it again', () async {
    await watch([WatchedFolder('${_tree}Notes', 'Notes')]);
    status = 500;
    await sayFolders(api(), 'root');
    status = 204;
    await sayFolders(api(), 'root');
    await sayFolders(api(), 'root');
    expect(said, hasLength(2));
  });

  test('whatever the server answers, or does not, nothing of this stops a backup', () async {
    await watch([WatchedFolder('${_tree}Notes', 'Notes')]);
    for (final answer in <Future<http.Response> Function(http.Request)>[
      (r) async => http.Response('', 200),
      (r) async => http.Response('<html>', 200),
      (r) async => http.Response('{"items":{"a":1}}', 200),
      (r) async => http.Response('', 404),
      (r) async => throw http.ClientException('gone'),
      (r) async => throw StateError('anything'),
    ]) {
      final odd = Api('https://k', token: 't', client: MockClient(answer));
      expect(await otherPhones(odd), isEmpty);
      await knowCleared(odd);
      await sayFolders(odd, 'root');
    }
  });

  test('offered is what another phone had and this one has not, never its own', () async {
    await watch([WatchedFolder('${_tree}Notes', 'Notes', dest: 'Notes')]);
    await sayFolders(api(), 'root');
    final mine = said.single.$1.split(' ').last;
    phones = [
      {'id': mine, 'name': 'This', 'updated_at': 2, 'folders': [folderSettings(WatchedFolder('${_tree}Gone', 'Gone'))]},
      {'id': 'old-phone', 'name': 'Old', 'updated_at': 1, 'folders': [
        folderSettings(WatchedFolder('${_tree}Notes', 'Notes', dest: 'Notes')),
        folderSettings(WatchedFolder('${_tree}Signal', 'Signal')),
        {'uri': 5, 'name': 'from a newer app'},
      ]},
      {'id': 'same-phone', 'name': 'Same', 'updated_at': 1, 'folders': [folderSettings(WatchedFolder('${_tree}Notes', 'Notes', dest: 'Notes'))]},
    ];
    final others = await otherPhones(api());
    expect([for (final o in others) '${o.name}: ${o.folders.map((f) => f.name).join(',')}'], ['Old: Signal']);
  });

  test('signing out takes nothing from the server, and whoever signs in again is offered what was here', () async {
    await watch([WatchedFolder('${_tree}Notes', 'Notes', dest: 'Notes')]);
    await sayFolders(api(), 'root');
    final put = said.single;
    await forgetPhone();
    expect((await SharedPreferences.getInstance()).getKeys(), isEmpty);
    await sayFolders(api(), 'root');
    expect(said, hasLength(1), reason: 'nothing is taken from the server');
    phones = [{'id': put.$1.split(' ').last, 'name': 'This', 'updated_at': 1, 'folders': put.$2['folders']}];
    expect((await otherPhones(api())).single.folders.single.name, 'Notes');
  });

  test('a place that holds the only copies is known, also to a folder added by hand', () async {
    phones = [
      {'id': 'old-phone', 'name': 'Old', 'updated_at': 1, 'folders': [folderSettings(WatchedFolder('${_tree}Rec', 'Rec', dest: 'Phone/Rec', clearAfter: 30))]},
    ];
    await watch([WatchedFolder('a', 'A', dest: 'phone/rec'), WatchedFolder('b', 'B', dest: 'Phone/Other'), WatchedFolder('c', 'C', dest: 'Phone/Rec', lastRun: DateTime(2026))]);
    await knowCleared(api());
    expect([for (final f in await watchedFolders()) f.cleared], [true, false, false]);
    expect((await watchedFolders()).first.clearAfter, null, reason: 'nothing leaves this phone for that');
  });
}
