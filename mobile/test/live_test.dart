
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/vault.dart';

import 'fake_phone.dart';

/// A connection that breaks after a number of chunks.
class Breaks extends http.BaseClient {
  Breaks(this.left);
  int left;
  final _inner = http.Client();
  @override
  Future<http.StreamedResponse> send(http.BaseRequest r) {
    if (r.method == 'PATCH' && left-- <= 0) throw http.ClientException('cut');
    return _inner.send(r);
  }
}

// Against a real server, when given one:
// KEPT_TEST_SERVER=http://127.0.0.1:8080 KEPT_TEST_USER=alice KEPT_TEST_PASSWORD=... flutter test test/live_test.dart
const anyNetwork = MediaRules(photosOnData: true, videosOnData: true);

void main() {
  final server = Platform.environment['KEPT_TEST_SERVER'];
  test('the whole way against a real server', () async {
    final api = Api(server!, client: http.Client());
    final me = await api.login(Platform.environment['KEPT_TEST_USER']!, Platform.environment['KEPT_TEST_PASSWORD']!);
    expect((await Api(server, token: api.token).me()).username, me.username);

    final folder = await api.mkdir(me.rootId, 'From the phone ${DateTime.now().millisecondsSinceEpoch}');
    final dir = await Directory.systemTemp.createTemp('kb');
    final bytes = List.generate(Api.chunk + 5000, (i) => i % 241);
    final file = File('${dir.path}/photo özel.bin')..writeAsBytesSync(bytes);
    final id = await api.upload(file, folder.id, name: 'photo özel.bin');

    final list = await api.children(folder.id);
    expect(list.single.id, id);
    final back = await api.download(list.single, File('${dir.path}/back.bin'));
    expect(await back.readAsBytes(), bytes);

    expect((await api.enableLink([list.single]))['url'], contains('/s/'));
    await api.rename(list.single, 'renamed.bin');
    final renamed = (await api.children(folder.id)).single;
    expect(renamed.name, 'renamed.bin');
    await api.trash(renamed);
    expect(await api.children(folder.id), isEmpty);
    await api.logout();
    await expectLater(Api(server, token: 'x' * 43).me(), throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)));
    await dir.delete(recursive: true);
  }, skip: server == null ? 'KEPT_TEST_SERVER not set' : false);

  test('camera backup against a real server', () async {
    final signIn = Api(server!, client: http.Client());
    final me = await signIn.login(Platform.environment['KEPT_TEST_USER']!, Platform.environment['KEPT_TEST_PASSWORD']!);
    final api = Api(server, token: signIn.token);
    final dir = await Directory.systemTemp.createTemp('kb');
    MediaItem item(String id, String name, List<int> bytes) {
      final f = File('${dir.path}/$id')..writeAsBytesSync(bytes);
      return MediaItem(id, name, () async => f);
    }

    final big = List.generate(Api.chunk * 2 + 5000, (i) => i % 239);
    final items = [item('a', 'small.jpg', [1, 2, 3]), item('b', 'video özel.mp4', big)];

    // The small file takes one chunk, the video one more, then the line breaks.
    final cut = Api(server, token: signIn.token, client: Breaks(2))..wait = (_) async {};
    final phone = FakePhone(items);
    final first = await runCameraBackup(cut, phone, me.rootId, rules: anyNetwork);
    expect(first.stopped, isNotNull);
    expect(first.sent, 1);
    expect(phone.uploads, hasLength(1));

    final second = await runCameraBackup(api, phone, me.rootId, rules: anyNetwork);
    expect((second.sent, second.stopped), (1, null));
    expect(phone.uploads, isEmpty);

    final camera = (await api.children(me.rootId)).singleWhere((n) => n.name == cameraFolder);
    var list = await api.children(camera.id);
    expect(list.map((n) => n.name).toSet(), {'small.jpg', 'video özel.mp4'});
    final back = await api.download(list.singleWhere((n) => n.size == big.length), File('${dir.path}/back'));
    expect(await back.readAsBytes(), big);

    // A reinstall: the phone knows nothing, the folder does.
    final fresh = FakePhone(items);
    expect((await runCameraBackup(api, fresh, me.rootId, rules: anyNetwork)).sent, 0);
    expect(fresh.marked, {'a', 'b'});

    // Another photo under a name already taken arrives, and a reinstall knows that too.
    final clash = [item('c', 'small.jpg', [9, 9, 9, 9])];
    expect((await runCameraBackup(api, FakePhone(clash), me.rootId, rules: anyNetwork)).sent, 1);
    list = await api.children(camera.id);
    expect(list.map((n) => n.name), contains('small (2).jpg'));
    expect((await runCameraBackup(api, FakePhone(clash), me.rootId, rules: anyNetwork)).sent, 0);
    expect(await api.children(camera.id), hasLength(3));
    await dir.delete(recursive: true);
  }, skip: server == null ? 'KEPT_TEST_SERVER not set' : false);

  // Runs between `tool/vault_web.mjs live-create` and `live-check`, which use the web's code.
  final vaultPassword = Platform.environment['KEPT_TEST_VAULT'];
  test('a vault the web made, on a real server', () async {
    final signIn = Api(server!, client: http.Client());
    final me = await signIn.login(Platform.environment['KEPT_TEST_USER']!, Platform.environment['KEPT_TEST_PASSWORD']!);
    final dir = await Directory.systemTemp.createTemp('kbv');
    final vault = Vault(Api(server, token: signIn.token), me.rootId, Directory('${dir.path}/temp'));
    expect(await vault.load(), true);
    await vault.unlock(vaultPassword!);

    final pattern = List.generate(Api.chunk + 12345, (i) => (i * 31 + 7) % 251);
    final web = (await vault.list()).singleWhere((f) => f.name == 'from the web.bin');
    expect(await (await vault.open(web)).readAsBytes(), List.generate(web.size, (i) => (i * 31 + 7) % 251));

    await vault.add(File('${dir.path}/p')..writeAsBytesSync(pattern), name: 'from the phone.bin');
    final mine = (await vault.list()).singleWhere((f) => f.name == 'from the phone.bin');
    expect(await (await vault.open(mine)).readAsBytes(), pattern);
    await vault.lock();
    await dir.delete(recursive: true);
  }, skip: server == null || vaultPassword == null ? 'KEPT_TEST_VAULT not set' : false);
}
