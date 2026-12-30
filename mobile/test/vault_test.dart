import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:cryptography/cryptography.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/data_limit.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/vault.dart';
import 'package:keptbox/vault_key.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

import 'fake_phone.dart';

// test/fixtures/vault was made by the web app's own code: tool/vault_web.mjs vectors.
// With KEPT_VAULT_OUT set, this also leaves files for tool/vault_web.mjs check.
Uint8List pattern(int n) => Uint8List.fromList(List.generate(n, (i) => (i * 31 + 7) % 251));

class _Phone implements FolderPhone {
  @override
  Future<Map<String, String>> placeIds() async => {};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async {}
  _Phone(this.dir, this.files);
  final Directory dir;
  final Map<String, String> files;
  final _times = <String, int>{};
  Map<String, String> remembered = {};
  bool wifi = true;
  String? broken; // one the phone does not open

  void change(String path, String text) {
    files[path] = text;
    _times[path] = 2;
  }

  @override
  Future<bool> onWifi() async => wifi;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async => [for (final e in files.entries) FolderEntry(e.key, e.key, e.value.length, _times[e.key] ?? 1)];
  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => e.path == broken ? throw PlatformException(code: 'gone') : FileData(File('${dir.path}/from-phone')..writeAsStringSync(files[e.path]!));
  @override
  Future<Map<String, String>> seen() async => remembered;
  @override
  Future<void> saveSeen(Map<String, String> seen) async => remembered = seen;
  @override
  Future<String?> upload(String key) async => null;
  @override
  Future<void> saveUpload(String key, String? location) async {}
}

/// As the phone's AES should behave, here by plain Dart through the public functions' format.
class _Cipher implements VaultCipher {
  _Cipher({this.flip = false, this.lax = false, this.garble = false});
  final bool flip, lax, garble; // seals other bytes; takes what was changed; opens to other bytes
  int sealed = 0, opened = 0;

  List<int> _nonce(int i, bool last) => [last ? 1 : 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, (i >> 8) & 255, i & 255];
  List<int> _aad(List<int> id, int i, bool last) => [...ascii.encode('KBV1'), ...id, 0, 0, 0, 0, 0, 0, (i >> 8) & 255, i & 255, last ? 1 : 0];

  @override
  Future<void> seal(String from, String to, List<int> key, List<int> fileId, int real, {int? padded}) async {
    sealed++;
    final size = padded ?? real;
    final plain = [...(await File(from).readAsBytes()).take(real), ...List.filled(size - real, 0)], gcm = AesGcm.with256bits(), out = <int>[];
    final count = max(1, (size + chunkSize - 1) ~/ chunkSize);
    for (var i = 0; i < count; i++) {
      final last = i == count - 1;
      final box = await gcm.encrypt(plain.sublist(i * chunkSize, min(size, (i + 1) * chunkSize)), secretKey: SecretKey(key), nonce: _nonce(i, last), aad: _aad(fileId, i, last));
      out.addAll([...box.cipherText, ...box.mac.bytes]);
    }
    if (flip) out[0] ^= 1;
    await File(to).writeAsBytes(out, mode: FileMode.append);
  }

  @override
  Future<void> open(String from, String to, List<int> key, List<int> fileId, int size, {int skip = 0}) async {
    opened++;
    await File(to).writeAsBytes([1, 2, 3]); // as the phone's does: earlier chunks are out before a later one fails
    final sealed = (await File(from).readAsBytes()).sublist(skip), gcm = AesGcm.with256bits(), out = <int>[];
    final count = max(1, (size + chunkSize - 1) ~/ chunkSize);
    var at = 0;
    for (var i = 0; i < count; i++) {
      final last = i == count - 1, n = last ? size - i * chunkSize : chunkSize;
      final body = sealed.sublist(at, at + n), mac = sealed.sublist(at + n, at + n + 16);
      at += n + 16;
      try {
        out.addAll(await gcm.decrypt(SecretBox(body, nonce: _nonce(i, last), mac: Mac(mac)), secretKey: SecretKey(key), aad: _aad(fileId, i, last)));
      } on SecretBoxAuthenticationError {
        if (!lax) rethrow;
        out.addAll(body);
      }
    }
    if (garble) out[0] ^= 1;
    await File(to).writeAsBytes(out);
  }
}

class _SealsTheWrongFile extends Vault {
  _SealsTheWrongFile(super.api, super.rootId, super.temp, this.other);
  final File other;
  @override
  Future<String> sealForMove(File plain, File sealed) => super.sealForMove(other, sealed);
}

void main() {
  final fixture = jsonDecode(File('test/fixtures/vault/vault.json').readAsStringSync()) as Map<String, dynamic>;
  final Map<String, dynamic> header = fixture['header'];
  final String password = fixture['password'], recovery = fixture['recovery'];
  late VaultKeys keys;
  late Directory dir;

  setUpAll(() async => keys = await vaultKeys(await unlockWithRecovery(header, recovery)));
  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('kbv');
  });
  tearDown(() => dir.delete(recursive: true));

  Future<Map<String, dynamic>> metaOf(String name) => openMeta(keys, fixture['files'][name]['meta']);
  File sealedOf(String name) => File('test/fixtures/vault/$name.kbv');

  group('what the web app made', () {
    test('its password opens the vault, normalized the same way', () async {
      final byPassword = await unlockWithPassword(header, password);
      expect(byPassword, await unlockWithRecovery(header, recovery));
    });

    test('a wrong password does not', () async {
      await expectLater(unlockWithPassword(header, '${password}x'), throwsA(isA<VaultError>()));
    });

    test('a wrong recovery key does not', () async {
      await expectLater(unlockWithRecovery(header, '0' * 52), throwsA(isA<VaultError>()));
      await expectLater(unlockWithRecovery(header, 'nonsense'), throwsA(isA<VaultError>()));
    });

    test('recovery keys read like the web reads them', () {
      final clean = recovery.replaceAll('-', '');
      expect(decodeRecovery(clean), decodeRecovery(recovery));
      expect(decodeRecovery(recovery.toLowerCase()), decodeRecovery(recovery));
      expect(decodeRecovery(recovery.replaceAll('0', 'O').replaceAll('1', 'I')), decodeRecovery(recovery));
      expect(decodeRecovery('${clean}00000000'), isNull);
      expect(decodeRecovery(clean.substring(1)), isNull);
      expect(decodeRecovery('U' * 52), isNull);
    });

    for (final name in ['empty', 'one', 'chunk', 'more']) {
      test('its file "$name" opens byte for byte', () async {
        final meta = await metaOf(name);
        expect(meta['name'], '$name özel.bin');
        final out = File('${dir.path}/out');
        await openFile(keys, sealedOf(name), out, fileId: meta['file_id'], size: meta['size']);
        expect(await out.readAsBytes(), pattern(meta['size']));
        expect(sealedSize(meta['size']), await sealedOf(name).length());
      });
    }
  });

  group('a changed file is refused and leaves nothing', () {
    Future<void> refused(List<int> bytes, Map<String, dynamic> meta, {int? size}) async {
      final bad = File('${dir.path}/bad')..writeAsBytesSync(bytes);
      final out = File('${dir.path}/out');
      await expectLater(openFile(keys, bad, out, fileId: meta['file_id'], size: size ?? meta['size']), throwsA(isA<VaultError>()));
      expect(await out.exists(), false);
      expect(await File('${out.path}.part').exists(), false);
    }

    test('one bit in the last chunk, the first chunk, the wrapped key', () async {
      final meta = await metaOf('more');
      for (final at in [-1, headerBytes + 5, 30]) {
        final b = await sealedOf('more').readAsBytes();
        b[at < 0 ? b.length + at : at] ^= 1;
        await refused(b, meta);
      }
    });

    test('the end cut off where a chunk ends', () async {
      final meta = await metaOf('more');
      final b = (await sealedOf('more').readAsBytes()).sublist(0, headerBytes + chunkSize + 16);
      await refused(b, meta, size: chunkSize);
    });

    test('chunks swapped', () async {
      final plain = File('${dir.path}/plain')..writeAsBytesSync(pattern(chunkSize * 3));
      final sealed = File('${dir.path}/sealed');
      final id = await sealFile(keys, plain, sealed);
      final b = await sealed.readAsBytes();
      const step = chunkSize + 16;
      final swapped = [...b.sublist(0, headerBytes), ...b.sublist(headerBytes + step, headerBytes + 2 * step), ...b.sublist(headerBytes, headerBytes + step), ...b.sublist(headerBytes + 2 * step)];
      await refused(swapped, {'file_id': id, 'size': chunkSize * 3});
    });

    test('the contents of another file under this name', () async {
      final meta = await metaOf('one');
      await refused(await sealedOf('empty').readAsBytes(), {...meta, 'size': 0});
    });

    test('not a vault file at all, and too short', () async {
      final meta = await metaOf('one');
      await refused(List.filled(sealedSize(1), 65), meta);
      await refused([1, 2, 3], meta);
    });
  });

  test('sizes are padded as the web pads them, by at most 6.25 %', () {
    // The same numbers are in web/src/lib/vault/crypto.test: both must agree, or neither opens the other's.
    const want = {0: 256, 1: 256, 255: 256, 256: 256, 257: 272, 1000: 1024, 4097: 4352, 1048575: 1048576, 1048576: 1048576, 1048577: 1081344, 123456789: 123731968, 5368709243: 5435817984};
    for (final e in want.entries) {
      expect(paddedSize(e.key), e.value, reason: '${e.key}');
    }
    for (var n = 256; n < 50000000; n = n * 3 ~/ 2 + 7) {
      expect(paddedSize(n) >= n && paddedSize(n) <= n * 1.0625, true, reason: '$n');
    }
  });

  test('a padded file cut to the length it would have unpadded opens nothing', () async {
    for (final size in [5, chunkSize + 5]) {
      final plain = File('${dir.path}/cp$size')..writeAsBytesSync(pattern(size));
      final sealed = File('${dir.path}/cs$size');
      final id = await sealFile(keys, plain, sealed);
      final bad = File('${dir.path}/cb$size')..writeAsBytesSync((await sealed.readAsBytes()).sublist(0, sealedSize(size)));
      final out = File('${dir.path}/co$size');
      await expectLater(openFile(keys, bad, out, fileId: id, size: size), throwsA(isA<VaultError>()), reason: '$size');
      expect(await out.exists(), false);
      // And a size the name does not say: neither padded nor not.
      final longer = File('${dir.path}/cl$size')..writeAsBytesSync([...await sealed.readAsBytes(), 0]);
      await expectLater(openFile(keys, longer, out, fileId: id, size: size), throwsA(isA<VaultError>()));
    }
  });

  test('a header with weakened settings is refused', () {
    Map<String, dynamic> kdf(Object? m, Object? t, Object? p) => {...header, 'kdf': {'m': m, 't': t, 'p': p}};
    expect(headerIsSafe(header), true);
    for (final h in [kdf(1024, 3, 1), kdf(65536, 1, 1), kdf(65536, 3, 0), kdf(1 << 22, 3, 1), kdf('65536', 3, 1), {...header, 'version': 2}, {...header, 'kdf': null}]) {
      expect(headerIsSafe(h), false, reason: '$h');
    }
  });

  test('what this code seals opens again, and each time differently', () async {
    final out = Platform.environment['KEPT_VAULT_OUT'];
    final written = <Map<String, dynamic>>[];
    for (final size in [0, 1, chunkSize - 1, chunkSize, chunkSize + 1, chunkSize * 2 + 3]) {
      final plain = File('${dir.path}/p$size')..writeAsBytesSync(pattern(size));
      final sealed = File('${dir.path}/s$size'), again = File('${dir.path}/a$size');
      final id = await sealFile(keys, plain, sealed);
      expect(await sealed.length(), sealedSize(paddedSize(size)), reason: 'the server sees a rounded size');
      await openFile(keys, sealed, File('${dir.path}/o$size'), fileId: id, size: size);
      expect(await File('${dir.path}/o$size').readAsBytes(), pattern(size));
      final other = await sealFile(keys, plain, again);
      expect(other, isNot(id));
      expect(await again.readAsBytes(), isNot(await sealed.readAsBytes()));
      if (out != null) {
        await sealed.copy('$out/d$size.kbv');
        written.add({'file': 'd$size.kbv', 'meta': await sealMeta(keys, {'file_id': id, 'name': 'dart ş $size', 'type': '', 'size': size, 'mtime': 1})});
      }
    }
    if (out != null) File('$out/dart.json').writeAsStringSync(jsonEncode({'password': password, 'header': header, 'files': written}));
  });

  group('the vault against a server', () {
    late Map<String, List<int>> stored;
    late Map<String, String> metas;
    late List<String> calls;
    late List<String> names;
    late Map<String, String> uploadMeta;
    late Map<String, String?> revisions; // what the trash was asked for
    String? bent, brokenRead, refused; // a stored file that comes back changed, or not at all; one the trash refuses
    late String? vaultHeader;
    (String, int)? offered; // what the server says the vault is, in place of what it was given
    final inTrash = <String>{};
    var headerWrites = <String>[];
    var failMeta = 0;
    Future<void> Function(String id)? naming; // before a name is stored
    var saysGone = true; // a server from before that question does not
    int? isNow; // which vault the server says it has, if it knows of that
    final sealedFor = <int?>[];
    var seq = 0;

    Api api() => Api('https://k', token: 't', client: MockClient((r) async {
          final path = r.url.path;
          calls.add('${r.method} ${path.replaceFirst('/api/v1', '')}');
          if (path.endsWith('/me/vault') && r.method == 'PUT') {
            vaultHeader = jsonDecode(r.body)['header'];
            headerWrites.add(vaultHeader!);
          }
          if (path.endsWith('/me/vault')) return http.Response(jsonEncode({'header': offered?.$1 ?? vaultHeader, 'revision': offered?.$2 ?? 1, 'began': ?isNow}), 200);
          if (path.endsWith('/me/vault/items')) {
            return http.Response(jsonEncode({'items': [for (final e in metas.entries) {'id': e.key, 'rev': 1, 'size': stored[e.key]?.length ?? 0, 'meta': e.value}]}), 200);
          }
          if (path.endsWith('/files/gone')) {
            if (!saysGone) return http.Response('', 404);
            return http.Response(jsonEncode({'gone': [for (final id in jsonDecode(r.body)['ids'] as List) if (!metas.containsKey(id)) id]}), 200);
          }
          if (path.contains('/me/vault/items/')) {
            await naming?.call(path.split('/').last);
            if (failMeta-- > 0) return http.Response('', 503);
            final began = jsonDecode(r.body)['began'];
            sealedFor.add(began);
            if (began != null && isNow != null && began != isNow) return http.Response(jsonEncode({'error': {'code': 'other_vault', 'message': 'started over'}}), 409);
            metas[path.split('/').last] = jsonDecode(r.body)['meta'];
            return http.Response('{}', 200);
          }
          if (path.endsWith('/children')) return http.Response(jsonEncode({'id': 'vf', 'name': vaultFolder, 'kind': 'dir'}), 201);
          if (path.endsWith('/uploads')) {
            uploadMeta = {for (final p in r.headers['Upload-Metadata']!.split(',')) p.split(' ').first: utf8.decode(base64.decode(p.split(' ').last))};
            names.add(uploadMeta['filename']!);
            return http.Response('', 201, headers: {'location': '/api/v1/uploads/u', 'upload-offset': '0'});
          }
          if (r.method == 'PATCH') {
            final id = 'n${++seq}';
            stored[id] = r.bodyBytes;
            return http.Response('', 204, headers: {'kept-node-id': id, 'upload-offset': '${r.bodyBytes.length}'});
          }
          if (path.endsWith('/sha256')) {
            final id = path.split('/')[4];
            calls.add('hash $id');
            if (id == brokenRead) return http.Response('', 503);
            final bytes = Uint8List.fromList(stored[id]!);
            if (id == bent && bytes.isNotEmpty) bytes[bytes.length - 1] ^= 1;
            return http.Response(jsonEncode({'sha256': (await Sha256().hash(bytes)).bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join(), 'rev': 1}), 200);
          }
          if (path.endsWith('/content')) {
            final id = path.split('/')[4];
            calls.add('read $id');
            if (id == brokenRead) return http.Response('', 503);
            final bytes = Uint8List.fromList(stored[id]!);
            if (id == bent && bytes.isNotEmpty) bytes[bytes.length - 1] ^= 1;
            if (RegExp(r'bytes=(\d+)-(\d+)').firstMatch(r.headers['Range'] ?? '') case final m?) {
              final from = int.parse(m[1]!), to = min(int.parse(m[2]!), bytes.length - 1);
              calls.add('range $id $from');
              return http.Response.bytes(bytes.sublist(from, to + 1), 206);
            }
            return http.Response.bytes(bytes, 200);
          }
          if (r.method == 'GET' && path.contains('/nodes/')) {
            return http.Response(jsonEncode({'id': path.split('/').last, 'name': 'x', 'kind': 'file', 'size': stored[path.split('/').last]?.length ?? 0, 'rev': 1, 'mtime': 0}), 200);
          }
          if (r.method == 'POST' && (path.endsWith('/nodes/trash') || path.endsWith('/trash/purge'))) {
            final trash = path.endsWith('/nodes/trash'), body = jsonDecode(r.body) as Map;
            final ids = [for (final x in body[trash ? 'items' : 'ids'] as List) trash ? '${x['id']}' : '$x'];
            // A folder that only its files name is nothing the server knows.
            bool stays(String id) => id == refused || id.contains(':');
            final went = [for (final id in ids) if (!stays(id)) id];
            for (final id in went) {
              trash ? inTrash.add(id) : inTrash.remove(id);
              metas.remove(id);
            }
            return http.Response(jsonEncode({trash ? 'trashed' : 'purged': went, 'refused': [for (final id in ids) if (stays(id)) {'id': id, 'code': 'stale', 'message': 'changed'}]}), 200);
          }
          if (r.method == 'DELETE') {
            final id = path.split('/').last;
            if (path.contains('/trash/')) calls.add('purge $id');
            if (path.contains('/nodes/')) revisions[id] = r.headers['If-Match'];
            if (id == refused) return http.Response(jsonEncode({'error': {'code': 'stale', 'message': 'changed'}}), 412);
            metas.remove(id);
            stored.remove(id);
            return http.Response('', 204);
          }
          return http.Response('', 404);
        }))..wait = (_) async {};

    Future<Vault> opened() async {
      final v = Vault(api(), 'root', Directory('${dir.path}/temp'));
      expect(await v.load(), true);
      await v.recover(recovery);
      return v;
    }

    test('a new password leaves no copy of the old one on the server: the header is written twice (review F2)', () async {
      final v = await opened();
      headerWrites = [];
      await v.changePassword('a new long password');
      expect(headerWrites, hasLength(2));
      expect(headerWrites.first, headerWrites.last, reason: 'the server keeps the one before the last: that is the new one too');
      final again = Vault(api(), 'root', Directory('${dir.path}/temp2'));
      await again.load();
      await again.unlock('a new long password');
      expect(again.isOpen, true);
    });

    test('a new recovery key takes the old one back, here and in the server\'s safety copy (review F2)', () async {
      final v = await opened();
      final before = vaultHeader; // the tests after this one open it with the fixture's key
      headerWrites = [];
      final fresh = await v.newRecoveryKey();
      expect(fresh, isNot(recovery));
      expect(headerWrites, hasLength(2));
      expect(headerWrites.first, headerWrites.last);
      final again = Vault(api(), 'root', Directory('${dir.path}/temp3'));
      await again.load();
      await expectLater(again.recover(recovery), throwsA(anything), reason: 'the old key opens nothing');
      await again.recover(fresh);
      expect(again.isOpen, true);
      vaultHeader = before;
    });

    group('a vault that was deleted on another device while it is open here', () {
      Future<(Vault, int Function())> stale() async {
        isNow = 1700000000000;
        addTearDown(() {
          isNow = null;
          sealedFor.clear();
        });
        final v = await opened();
        var said = 0;
        v.onAnew = () => said++;
        calls.clear();
        return (v, () => said);
      }

      final original = Node('orig', 'deed.txt', false, 5, 'text/plain', 1, 0);

      test('takes no file from My files: the original stays, and the copy nobody can open goes', () async {
        final (v, said) = await stale();
        stored['orig'] = Uint8List.fromList(utf8.encode('deed!'));
        isNow = isNow! + 5000;
        await expectLater(v.bringIn(original), throwsA(isA<VaultError>().having((e) => e.message, 'why', Vault.anewText)));
        expect(stored['orig'], isNotNull, reason: 'the only copy');
        expect(calls.where((c) => c.contains('orig') && c.startsWith('DELETE')), isEmpty);
        expect(sealedFor, [1700000000000]);
        expect(stored.keys.where((k) => k == 'n$seq'), isEmpty);
        expect(v.isOpen, false);
        expect(said(), 1);
      });

      test('the same vault takes it', () async {
        final (v, said) = await stale();
        stored['orig'] = Uint8List.fromList(utf8.encode('deed!'));
        await v.bringIn(original);
        expect(stored['orig'], isNull);
        expect(sealedFor, everyElement(1700000000000));
        expect(v.isOpen, true);
        expect(said(), 0);
      });

      test('locked while the last check of a move runs, the original stays', () async {
        final (v, _) = await stale();
        stored['orig'] = Uint8List.fromList(utf8.encode('deed!'));
        await expectLater(
          v.bringIn(original, picture: (_) async {
            await v.lock();
            return null;
          }),
          throwsA(isA<VaultError>()),
        );
        expect(stored['orig'], isNotNull);
      });

      test('writes nothing over the header of the new one, and closes', () async {
        final (v, said) = await stale();
        headerWrites = [];
        isNow = isNow! + 5000;
        await expectLater(v.addPhone('Mine'), throwsA(isA<VaultError>()));
        expect(headerWrites, isEmpty);
        expect(v.isOpen, false);
        expect(said(), 1);
      });

      test('an old header is known again after hundreds of others', () async {
        SharedPreferences.setMockInitialValues({});
        addTearDown(() => offered = null);
        final v = Vault(api(), 'root', Directory('${dir.path}/temp'));
        String nth(int i) => jsonEncode({...jsonDecode(vaultHeader!) as Map<String, dynamic>, 'n': i});
        for (var i = 1; i <= 400; i++) {
          offered = (nth(i), i);
          await v.load();
          expect(v.older, isNull);
        }
        offered = (nth(1), 401);
        await v.load();
        expect(v.older, (seen: 400, now: 401));
      });

      test('says so when the list has only what it cannot read', () async {
        final (v, said) = await stale();
        final before = {...metas};
        addTearDown(() => metas
          ..clear()
          ..addAll(before));
        isNow = isNow! + 5000;
        metas
          ..clear()
          ..['theirs'] = base64.encode(List.filled(60, 7));
        await expectLater(v.list(), throwsA(isA<VaultError>()));
        expect(v.isOpen, false);
        expect(said(), 1);
      });
    });

    group('a film while it arrives (K918)', () {
      Future<(Vault, VaultFile, Uint8List)> film() async {
        final v = await opened();
        final bytes = Uint8List.fromList(List.generate(2 * chunkSize + 12345, (i) => (i * 31 + i ~/ 7) & 255));
        await v.add(File('${dir.path}/film')..writeAsBytesSync(bytes), name: 'trip.mp4', type: 'video/mp4');
        return (v, (await v.list()).singleWhere((f) => f.name == 'trip.mp4'), bytes);
      }

      Future<(int, String?, List<int>)> get(Uri url, [String? range]) async {
        final client = HttpClient();
        try {
          final q = await client.getUrl(url);
          if (range != null) q.headers.set('range', range);
          final a = await q.close();
          final body = <int>[];
          await for (final part in a) {
            body.addAll(part);
          }
          return (a.statusCode, a.headers.value('content-range'), body);
        } finally {
          client.close(force: true);
        }
      }

      test('parts come as asked, across pieces, only the pieces needed read; the whole too', () async {
        final (v, f, bytes) = await film();
        final feed = await v.feed(f);
        expect(feed.url.host, '127.0.0.1');
        calls.clear();
        final from = chunkSize - 100, to = chunkSize + 99;
        final (status, said, body) = await get(feed.url, 'bytes=$from-$to');
        expect(status, 206);
        expect(said, 'bytes $from-$to/${bytes.length}');
        expect(body, bytes.sublist(from, to + 1));
        expect(calls.where((c) => c.startsWith('range')), hasLength(2), reason: 'two pieces, not the film');
        final (_, _, tail) = await get(feed.url, 'bytes=-10');
        expect(tail, bytes.sublist(bytes.length - 10));
        final (whole, _, all) = await get(feed.url);
        expect(whole, 200);
        expect(all, bytes);
        final (refused, _, _) = await get(feed.url, 'bytes=${bytes.length}-');
        expect(refused, 416);
        await feed.close();
      });

      test('nobody without its address gets anything, and it stops when the vault locks', () async {
        final (v, f, _) = await film();
        final feed = await v.feed(f);
        final guess = feed.url.replace(pathSegments: ['0' * 64, 'trip.mp4']);
        final (status, _, body) = await get(guess);
        expect(status, 404);
        expect(body, isEmpty);
        final (other, _, _) = await get(feed.url.replace(pathSegments: [feed.url.pathSegments.first.substring(1), 'trip.mp4']));
        expect(other, 404);
        await v.lock();
        await expectLater(get(feed.url), throwsA(isA<SocketException>()));
      });

      test('a piece changed on the server gives nothing of itself', () async {
        final (v, f, bytes) = await film();
        final feed = await v.feed(f);
        bent = f.id; // the last byte, in the last piece
        final (status, _, body) = await get(feed.url, 'bytes=0-${chunkSize - 1}').then((x) => x, onError: (_) => (0, null, <int>[]));
        expect(status, 206, reason: 'the first piece is sound');
        expect(body, bytes.sublist(0, chunkSize));
        final last = 2 * chunkSize;
        Object? broke;
        List<int> got = [];
        try {
          got = (await get(feed.url, 'bytes=$last-')).$3;
        } catch (e) {
          broke = e;
        }
        expect(got, isEmpty, reason: 'nothing of the changed piece');
        expect(broke ?? got, isNotNull);
        bent = null;
        await feed.close();
      });
    });

    group('dropped while it is locked', () {
      final folder = WatchedFolder('uri', 'Signal', wifiOnly: false, toVault: true, dest: 'Backups/Signal');
      late _Phone phone;
      Future<Dropper> phoneOnList(Vault v, [String name = 'Pixel']) => v.addPhone(name, places: [folder.place]);
      Future<BackupResult> drop(Dropper d, [WatchedFolder? into]) => runDroppedFolders(api(), phone, 'root', d, [into ?? folder], Directory('${dir.path}/drops'));
      setUp(() => phone = _Phone(dir, {'signal.backup': 'yesterday', 'old/a.txt': 'first'}));

      test('from a date on: an older file is not dropped', () async {
        final v = await opened(), d = await phoneOnList(v);
        await v.lock();
        phone._times['old/a.txt'] = DateTime(2026, 12, 25).millisecondsSinceEpoch;
        final late = await drop(d, folder.copyWith(from: () => DateTime(2026, 12, 25)));
        expect((late.sent, late.failed, late.stopped), (1, 0, null));
        expect(phone.remembered.keys.where((k) => !k.contains('\n')), ['vault|uri|old/a.txt']);
      });

      test('it goes without the vault, opens to the same bytes, and from then on is an ordinary item', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        await v.lock(); // from here on the phone has no key of the vault
        final res = await drop(d);
        expect((res.sent, res.failed, res.stopped), (2, 0, null));
        expect(metas.values.where((m) => m.startsWith(droppedPrefix)), hasLength(2));
        for (final n in names) {
          expect(n, isNot(contains('signal')), reason: 'nothing of the name reaches the server');
        }
        expect(Directory('${dir.path}/drops').listSync(), isEmpty, reason: 'nothing unsealed stays behind');

        final again = await opened();
        final all = await again.list();
        expect(again.unreadable, 0);
        final file = all.firstWhere((f) => f.name == 'signal.backup');
        expect(file.folder, 'Backups/Signal');
        expect(await (await again.open(file)).readAsString(), 'yesterday');
        // Adopted: under the vault's own key now.
        expect(metas.values.where((m) => m.startsWith(droppedPrefix)), isEmpty);
        expect(await (await again.open((await again.list()).firstWhere((f) => f.name == 'a.txt'))).readAsString(), 'first');
        expect((await again.list()).where((f) => f.isFolder).map((f) => f.path), containsAll(['Backups', 'Backups/Signal', 'Backups/Signal/old']));
      });

      test('what has gone is not sent again, and what changed is', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        await drop(d);
        expect((await drop(d)).sent, 0);
        phone.change('signal.backup', 'today');
        expect((await drop(d)).sent, 1);
      });

      test('of a daily file only the newest stays, and what was put here otherwise is left alone', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        final own = File('${dir.path}/own')..writeAsStringSync('mine, by hand');
        await v.add(own, name: 'signal.backup', folder: 'Backups/Signal');
        await drop(d);
        phone.change('signal.backup', 'today');
        await drop(d);
        final again = await opened();
        calls.clear();
        final same = (await again.list()).where((f) => f.name == 'signal.backup').toList();
        final texts = [for (final f in same) await (await again.open(f)).readAsString()];
        expect(texts, unorderedEquals(['mine, by hand', 'today']), reason: 'a stolen phone must not wipe a file by naming it');
        expect(calls.where((c) => c.startsWith('purge')), isEmpty, reason: 'the older drop goes to the trash, not for good: its date is the phone\'s to say (review F5)');
      });

      test('files of one name in different folders are different files', () async {
        phone = _Phone(dir, {'here/same.txt': 'one', 'there/same.txt': 'two'});
        final v = await opened();
        await drop(await phoneOnList(v));
        final again = await opened();
        expect((await again.list()).where((f) => f.name == 'same.txt').map((f) => f.folder), unorderedEquals(['Backups/Signal/here', 'Backups/Signal/there']));
      });

      test('an open vault never goes back to an older header: a phone taken off the list stays off it', () async {
        final before = vaultHeader; // the tests after this one start from it
        addTearDown(() {
          vaultHeader = before;
          offered = null;
          metas.clear();
          stored.clear();
        });
        final v = await opened();
        final stolen = await phoneOnList(v), other = await phoneOnList(v, 'Second');
        final withStolen = vaultHeader!;
        await drop(stolen);
        offered = (vaultHeader!, 5);
        await v.load();
        offered = null;
        await v.removePhone(base64.encode(await stolen.public()));
        final without = vaultHeader!;
        offered = (without, 6);
        await v.load();

        for (final revision in [4, 7]) { // as it was, or with a higher number on it
          offered = (withStolen, revision);
          final dropped = {...metas};
          await v.list();
          expect(v.unreadable, 2, reason: 'what it drops is refused still');
          expect(metas, dropped, reason: 'not adopted');
          expect((await v.phones()).map((p) => p['name']), ['Second']);
          expect(v.older, isNotNull);
          headerWrites = [];
          await expectLater(v.removePhone(base64.encode(await other.public())), throwsA(isA<VaultError>()));
          await expectLater(v.addPhone('Third'), throwsA(isA<VaultError>()));
          await expectLater(v.setPhonePlaces(base64.encode(await other.public()), ['Private']), throwsA(isA<VaultError>()));
          expect(headerWrites, isEmpty, reason: 'nothing old is written back as new');
        }

        // Locked, the person is told; saying why takes what the server has.
        await v.lock();
        await v.acceptOlder();
        expect(v.older, isNull);
        await v.recover(recovery);
        expect((await v.phones()).map((p) => p['name']), ['Pixel', 'Second']);
      });

      test('a dropped name with an impossible size is refused', () async {
        final v = await opened(), d = await newDropper(v.key!);
        for (final (size, good) in [(-1, false), (-(1 << 40), false), (1 << 53, false), ((1 << 53) - 1, true), (0, true)]) {
          final meta = await sealDropped(d, {'file_id': base64.encode(List.filled(16, 1)), 'file_key': base64.encode(List.filled(32, 1)), 'name': 'a', 'type': '', 'size': size, 'mtime': 1});
          final got = openDropped(v.key!, [base64.encode(await d.public())], meta);
          good ? expect((await got)['size'], size) : await expectLater(got, throwsA(isA<VaultError>()));
        }
      });

      test('a phone drops only into the vault\'s folders it was given; one added before that, anywhere (review F5)', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        final elsewhere = WatchedFolder('uri2', 'Other', wifiOnly: false, toVault: true, dest: 'Private');
        await drop(d, elsewhere);
        final before = {...metas};
        final again = await opened();
        await again.list();
        expect(again.unreadable, 2, reason: 'a stolen phone cannot put files where it was never sent to');
        expect(metas, before, reason: 'not adopted');

        // Its folders as they are now, said by an open vault on that phone: then they are taken in.
        expect(await again.setPhonePlaces((await again.phones()).single['key'] as String, ['Backups/Signal', 'Private']), true);
        expect(await again.setPhonePlaces((await again.phones()).single['key'] as String, ['Private', 'Backups/Signal']), false, reason: 'the same, in another order');
        await again.list();
        expect(again.unreadable, 0);

        // Added before there were places: anywhere, until it opens the vault itself.
        final old = await newDropper(again.key!);
        final list = await again.phones();
        await again.setPhonePlaces('none', []); // nothing on the list by that key: nothing changes
        expect(await again.phones(), list);
        await again.replacePhones([...list, {'key': base64.encode(await old.public()), 'name': 'Old'}]);
        phone = _Phone(dir, {'note.txt': 'old phone'});
        await drop(old, WatchedFolder('uri3', 'Notes', wifiOnly: false, toVault: true, dest: 'Anywhere'));
        final third = await opened();
        expect((await third.list()).where((f) => f.name == 'note.txt').single.folder, 'Anywhere');
      });

      test('a phone\'s place covers what is below it, not a folder that only starts the same', () {
        expect(dropAllowed('Backups/Signal', ['Backups/Signal']), true);
        expect(dropAllowed('Backups/Signal/old', ['Backups/Signal']), true);
        expect(dropAllowed('Backups/SignalX', ['Backups/Signal']), false);
        expect(dropAllowed('', ['Backups/Signal']), false);
        expect(dropAllowed('Anything/at/all', ['']), true, reason: 'the top: everything');
        expect(dropAllowed('Backups', []), false);
      });

      test('what goes into the vault says no name outside it: not to the list of what was sent (review F6)', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        final said = <String>[];
        final res = await runDroppedFolders(api(), phone, 'root', d, [folder], Directory('${dir.path}/drops'), onSent: (name, size, id, node, [vaultFolder]) => said.add('$name|$vaultFolder'), onProgress: (p) => said.add('progress ${p.name}'));
        expect(res.sent, 2);
        expect(said.where((s) => s.contains('signal') || s.contains('a.txt')), isEmpty);
        expect(said.where((s) => !s.startsWith('progress')), unorderedEquals(['|Backups/Signal', '|Backups/Signal/old']));
      });

      test('a name from a phone not on the list is listed as unreadable and left as it is', () async {
        final v = await opened();
        await phoneOnList(v);
        final stranger = await newDropper(v.key!);
        await drop(stranger);
        final before = {...metas};
        final again = await opened();
        await again.list();
        expect(again.unreadable, 2);
        expect(metas, before, reason: 'not adopted');
      });

      test('a phone removed drops no more, and what it dropped before stays readable', () async {
        final v = await opened();
        final d = await phoneOnList(v), other = await phoneOnList(v, 'Second');
        expect((await v.phones()).map((p) => p['name']), ['Pixel', 'Second']);
        await drop(d);
        await v.list(); // adopted
        Future<String> number(Dropper p) async => base64.encode((await Sha256().hash(await p.public())).bytes.sublist(0, 8));
        expect((jsonDecode(vaultHeader!) as Map)['dropper_ids'], [await number(d), await number(other)]);
        await v.removePhone(base64.encode(await d.public()));
        expect((await v.phones()).map((p) => p['name']), ['Second']);
        expect((jsonDecode(vaultHeader!) as Map)['dropper_ids'], [await number(other)], reason: 'how a computer sees that it was taken off');
        phone.change('signal.backup', 'from a stolen phone');
        await drop(d);
        final again = await opened();
        final all = await again.list();
        expect(again.unreadable, 1);
        expect(await (await again.open(all.firstWhere((f) => f.name == 'signal.backup'))).readAsString(), 'yesterday');
        // The other phone still can.
        phone.change('old/a.txt', 'second phone');
        await drop(other);
        final third = await opened();
        final texts = [for (final f in (await third.list()).where((f) => f.name == 'a.txt')) await (await third.open(f)).readAsString()];
        expect(texts, ['second phone']);
      });

      test('the list of phones cannot be changed by the server', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        await drop(d);
        final h = jsonDecode(vaultHeader!) as Map<String, dynamic>;
        final bad = base64.decode(h['droppers']);
        bad[20] ^= 1;
        vaultHeader = jsonEncode({...h, 'droppers': base64.encode(bad)});
        final again = await opened();
        await again.list();
        expect(again.unreadable, 2);
        vaultHeader = jsonEncode({...h, 'droppers': base64.encode(utf8.encode('[{"key":"AAAA","name":"server"}]'))});
        final third = await opened();
        await third.list();
        expect(third.unreadable, 2);
      });

      test('the name and the file must belong together', () async {
        phone = _Phone(dir, {'signal.backup': 'fives', 'old/a.txt': 'alike'}); // a size that differs is caught sooner
        final v = await opened();
        final d = await phoneOnList(v);
        await drop(d);
        final all = await (await opened()).list();
        final a = all.firstWhere((f) => f.name == 'a.txt'), b = all.firstWhere((f) => f.name == 'signal.backup');
        // The server swaps the two contents.
        final held = stored[a.id]!;
        stored[a.id] = stored[b.id]!;
        stored[b.id] = held;
        final again = await opened();
        final list = await again.list();
        await expectLater(again.open(list.firstWhere((f) => f.name == 'a.txt')), throwsA(isA<VaultError>()));
        // A changed byte in a chunk, with the right name.
        final changed = Uint8List.fromList(held);
        changed[changed.length - 1] ^= 1;
        stored[a.id] = changed;
        await expectLater(again.open(list.firstWhere((f) => f.name == 'a.txt')), throwsA(isA<VaultError>()));
      });

      // Issue #5: 18 folders were backed up, the vault was left while it took them in, and 11 of them were never seen again,
      // on the phone and in the browser, though every file was there.
      Iterable<VaultFile> sent(List<VaultFile> all) => all.where((f) => !f.isFolder && f.folder.startsWith('Backups/Signal/'));
      Set<String> foldersIn(List<VaultFile> all) => {for (final f in all) if (f.isFolder) f.path};

      for (final left in [18, 11, 1, 0]) {
        test('the vault locked with $left of 18 names still to be taken in: every folder is seen the next time', () async {
          phone = _Phone(dir, {for (var i = 0; i < 18; i++) 'sub$i/a.txt': 'text $i'});
          final v = await opened(), d = await phoneOnList(v);
          await v.lock();
          expect((await drop(d)).sent, 18);
          final again = await opened();
          final going = again.list().then<void>((_) {}, onError: (_) {});
          for (var i = 0; i < 100000 && metas.values.where((m) => m.startsWith(droppedPrefix)).length > left; i++) {
            await Future<void>.delayed(Duration.zero);
          }
          await again.lock();
          await going;
          final all = await (await opened()).list();
          expect(sent(all), hasLength(18));
          expect(sent(all).where((f) => !foldersIn(all).contains(f.folder)), isEmpty, reason: 'a file in a folder nobody sees');
          expect(foldersIn(all), containsAll(['Backups', 'Backups/Signal', for (var i = 0; i < 18; i++) 'Backups/Signal/sub$i']));
        });
      }

      test('two looks at once make each folder once', () async {
        phone = _Phone(dir, {for (var i = 0; i < 6; i++) 'sub$i/a.txt': 'text $i'});
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        calls.clear();
        await Future.wait([v.list(), v.list(), v.list()]);
        expect(calls.where((c) => c == 'POST /uploads'), hasLength(8), reason: 'made once, not made three times and tidied up');
        final paths = [for (final f in await v.list()) if (f.isFolder) f.path]..sort();
        expect(paths, ['Backups', 'Backups/Signal', for (var i = 0; i < 6; i++) 'Backups/Signal/sub$i']);
        expect(metas, hasLength(8 + 6), reason: 'on the server too');
      });

      // The list is there before all of it is taken in: what the person does with it meanwhile counts.
      test('renamed, moved or deleted while it is being taken in: it stays so', () async {
        phone = _Phone(dir, {for (var i = 0; i < 12; i++) 'f$i.txt': 'text $i', 'x/g.txt': 'old'});
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        phone.change('x/g.txt', 'newer');
        await drop(d); // two of one name: the older goes to the trash
        final begun = <String>[], go = Completer<void>(), some = Completer<void>();
        naming = (id) async {
          if (!(metas[id]?.startsWith('d1.') ?? false) || begun.contains(id)) return; // a second word on one overtakes the first
          begun.add(id);
          if (begun.length == 6) some.complete();
          await go.future;
        };
        addTearDown(() => naming = null);
        final shown = Completer<List<VaultFile>>(), taken = v.list(first: shown.complete);
        final list = await shown.future;
        await some.future; // six names on their way, the others not yet
        VaultFile of(bool Function(VaultFile f) which) => list.firstWhere((f) => !f.isFolder && which(f));
        final onTheWay = of((f) => begun.contains(f.id) && f.folder == 'Backups/Signal'), later = of((f) => !begun.contains(f.id) && f.folder == 'Backups/Signal');
        final twins = list.where((f) => f.name == 'g.txt').toList()..sort((a, b) => (a.meta['mtime'] as int).compareTo(b.meta['mtime'] as int));
        expect(twins, hasLength(2));
        final jobs = [
          v.changing(v.renamed(list, onTheWay, 'one.txt'))(),
          v.changing(v.renamed(list, later, 'two.txt'))(),
          v.changing(v.renamed(list, twins.first, 'kept.txt'))(), // it has another name now: nothing takes its place
        ];
        await pumpEventQueue();
        go.complete();
        await Future.wait(jobs);
        await taken;
        final now = {for (final f in await v.list()) if (!f.isFolder) f.id: f.name};
        expect((now[onTheWay.id], now[later.id]), ('one.txt', 'two.txt'));
        expect((now[twins.first.id], now[twins.last.id]), ('kept.txt', 'g.txt'));
        expect(now, hasLength(14));
        expect(metas.values.where((m) => m.startsWith('d1.')), isEmpty);
      });

      test('emptied on the server: the look says that all of it would go, and it goes', () async {
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        var look = await lookOver(phone, folder, api: api(), rootId: 'root');
        expect((look.goes, look.sent), (0, 2));
        metas.clear();
        look = await lookOver(phone, folder, api: api(), rootId: 'root');
        expect((look.goes, look.sent), (2, 0), reason: 'nothing of it is on the server');
        expect((await drop(d)).sent, 2);
        expect(metas, hasLength(2));
      });

      test('one deleted in the vault does not come back by itself, the look says so, and compared from the start it goes', () async {
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        final a = (await v.list()).firstWhere((f) => f.name == 'a.txt');
        await v.remove(a);
        var look = await lookOver(phone, folder, api: api(), rootId: 'root');
        expect((look.goes, look.sent), (0, 1));
        expect(look.stays, {Stays.gone: 1});
        expect((await drop(d)).sent, 0);
        final again = folder.copyWith(fresh: true);
        look = await lookOver(phone, again, api: api(), rootId: 'root');
        expect((look.goes, look.sent), (1, 1));
        expect((await drop(d, again)).sent, 1, reason: 'only that one');
        expect((await v.list()).where((f) => !f.isFolder).map((f) => f.name), unorderedEquals(['a.txt', 'signal.backup']));
      });

      test('a server that cannot say what it has: nothing goes a second time', () async {
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        saysGone = false;
        addTearDown(() => saysGone = true);
        expect((await lookOver(phone, folder, api: api(), rootId: 'root')).goes, 0);
        expect((await drop(d)).sent, 0);
      });

      test('sent by 0.10.6, which wrote down no ids: the emptied vault is seen all the same, one with something in it is believed', () async {
        final v = await opened(), d = await phoneOnList(v);
        await drop(d);
        phone.remembered.removeWhere((k, _) => k.contains('\n'));
        expect(phone.remembered, hasLength(2));
        expect((await drop(d)).sent, 0);
        // The open vault finds them by their names, and writes the ids down.
        expect((await runVaultFolders(v, phone, [folder])).sent, 0);
        expect(phone.remembered.keys.where((k) => k.contains('\n')), hasLength(2));
        phone.remembered.removeWhere((k, _) => k.contains('\n'));
        metas.clear();
        expect((await lookOver(phone, folder, api: api(), rootId: 'root')).goes, 2);
        expect((await drop(d)).sent, 2);
      });

      test('what went after this phone was taken off the list goes again once the vault is open: nobody could read it', () async {
        final v = await opened(), d = await phoneOnList(v);
        await v.removePhone(base64.encode(await d.public()));
        offered = (vaultHeader!, 2);
        addTearDown(() => offered = null);
        await v.lock();
        expect((await drop(d)).sent, 2);
        final again = await opened();
        await again.list();
        expect((again.unreadable, await again.hasPhone(base64.encode(await d.public()))), (2, false));
        expect((await runVaultFolders(again, phone, [folder])).sent, 2);
        expect(sent(await again.list()).map((f) => f.name), ['a.txt']);
        expect((await runVaultFolders(again, phone, [folder])).sent, 0);
      });

      test('a key is for its vault, also after a new password or recovery key, and not for one started over', () async {
        final v = await opened(), d = await v.addPhone('Pixel');
        final back = Dropper.fromJson(jsonDecode(jsonEncode(d)));
        expect(back.of, d.of);
        expect(await back.isFor(v.header!), true);
        await v.changePassword('a new long password');
        expect(await back.isFor(v.header!), true, reason: 'the recovery key is the same');
        expect(await back.isFor((await createVault('quite another vault')).header), false);
        expect(await Dropper(d.seed, d.box).isFor((await createVault('quite another vault')).header), true, reason: 'from before this was written down');
      });

      test('it says how much goes, how much went, and of which folder', () async {
        final v = await opened(), d = await phoneOnList(v), heard = <({bool looking, bool inFolders, String? where, int total, int done, int bytes, int bytesTotal, int bytesDone})>[];
        await runDroppedFolders(api(), phone, 'root', d, [folder], Directory('${dir.path}/drops'), onProgress: (p) => heard.add((looking: p.looking, inFolders: p.inFolders, where: p.where, total: p.total, done: p.done, bytes: p.bytes, bytesTotal: p.bytesTotal, bytesDone: p.bytesDone)));
        final all = 'yesterday'.length + 'first'.length;
        expect(heard.every((h) => h.inFolders), true, reason: 'never the photos');
        expect(heard.skip(1).map((h) => h.where).toSet(), {'Signal'});
        final last = heard.last;
        expect((last.looking, last.total, last.done, last.bytes, last.bytesTotal, last.bytesDone), (false, 2, 2, all, all, all));
        expect(heard.any((h) => h.done == 1 && h.bytes > 0 && h.bytes < all), true, reason: 'it moves with each file');
      });

      test('a name that cannot be saved stays dropped, is shown, and is taken in later', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        await drop(d);
        failMeta = 100;
        final again = await opened();
        expect(await again.list(), isNotEmpty);
        expect(metas.values.where((m) => m.startsWith(droppedPrefix)), hasLength(2));
        failMeta = 0;
        await again.list();
        expect(metas.values.where((m) => m.startsWith(droppedPrefix)), isEmpty);
      });

      test('waiting for Wi-Fi and a full server stop it without losing the place', () async {
        final v = await opened();
        final d = await phoneOnList(v);
        phone.wifi = false;
        final wait = await runDroppedFolders(api(), phone, 'root', d, [folder.copyWith(wifiOnly: true)], Directory('${dir.path}/drops'));
        expect((wait.sent, wait.waiting), (0, 1));
        expect(names.where((n) => n.endsWith('.kbv')), isEmpty);
      });
    });

    group('a dropped name, tried to be broken', () {
      late List<int> vaultKey;
      late Dropper d;
      late List<String> allowed;
      const meta = {'file_id': 'AAAAAAAAAAAAAAAAAAAAAA==', 'name': 'a.txt', 'type': '', 'size': 1, 'mtime': 5, 'file_key': 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA='};
      setUp(() async {
        vaultKey = await unlockWithRecovery(header, recovery);
        d = await newDropper(vaultKey);
        allowed = [base64.encode(await d.public())];
      });
      List<int> bytesOf(String v) => base64.decode(v.substring(droppedPrefix.length));
      String back(List<int> b) => '$droppedPrefix${base64.encode(b)}';
      Future<String> flipped(int at) async {
        final b = bytesOf(await sealDropped(d, meta));
        b[at < 0 ? b.length + at : at] ^= 1;
        return back(b);
      }

      final rejected = throwsA(isA<VaultError>());

      test('whole, it opens', () async => expect(await openDropped(vaultKey, allowed, await sealDropped(d, meta)), meta));

      test('a changed bit anywhere is refused: ephemeral key, phone, sealed text, signature', () async {
        for (final at in [0, 31, 32, 39, 40, 52, -65, -64, -1]) {
          await expectLater(openDropped(vaultKey, allowed, await flipped(at)), rejected, reason: 'byte $at');
        }
      });

      test('an ephemeral key swapped for one that fits another name', () async {
        final a = bytesOf(await sealDropped(d, meta)), b = bytesOf(await sealDropped(d, {...meta, 'name': 'b.txt'}));
        await expectLater(openDropped(vaultKey, allowed, back([...b.sublist(0, 32), ...a.sublist(32)])), rejected);
      });

      test('signed by a phone not on the list, also one claiming the id of one that is', () async {
        final stranger = await newDropper(vaultKey);
        await expectLater(openDropped(vaultKey, allowed, await sealDropped(stranger, meta)), rejected);
        final theirs = bytesOf(await sealDropped(stranger, meta)), id = bytesOf(await sealDropped(d, meta)).sublist(32, 40);
        await expectLater(openDropped(vaultKey, allowed, back([...theirs.sublist(0, 32), ...id, ...theirs.sublist(40)])), rejected);
      });

      test('with an empty list nothing opens', () async => expectLater(openDropped(vaultKey, const [], await sealDropped(d, meta)), rejected));

      test('made for another vault', () async {
        final other = List.generate(32, (i) => i + 1);
        final there = await newDropper(other);
        await expectLater(openDropped(vaultKey, [base64.encode(await there.public())], await sealDropped(there, meta)), rejected);
      });

      test('a box handed out by a server: the signature names the box, and the vault cannot read it', () async {
        final serverKey = List.generate(32, (i) => 200 - i);
        final tricked = Dropper(d.seed, await dropBoxPublic(serverKey));
        await expectLater(openDropped(vaultKey, allowed, await sealDropped(tricked, meta)), rejected);
      });

      test('a low order ephemeral key, from a phone on the list that means harm', () async {
        // Everyone could read what is sealed under the secret this gives: it must not count as sealed.
        final eph = List.filled(32, 0), box = await dropBoxPublic(vaultKey);
        final key = await Hkdf(hmac: Hmac.sha256(), outputLength: 32).deriveKey(secretKey: SecretKey(List.filled(32, 0)), nonce: [...eph, ...box], info: utf8.encode('KBD1 meta'));
        final nonce = List.filled(12, 7);
        final made = await AesGcm.with256bits().encrypt(utf8.encode(jsonEncode(meta)), secretKey: key, nonce: nonce, aad: utf8.encode('KBD1 meta'));
        final sealed = [...nonce, ...made.cipherText, ...made.mac.bytes];
        final id = (await Sha256().hash(await d.public())).bytes.sublist(0, 8);
        final signature = await Ed25519().sign([...utf8.encode('KBD1 meta signature'), ...box, ...eph, ...id, ...sealed], keyPair: await Ed25519().newKeyPairFromSeed(d.seed));
        await expectLater(openDropped(vaultKey, allowed, back([...eph, ...id, ...sealed, ...signature.bytes])), rejected);
      });

      test('a low order ephemeral key', () async {
        final b = bytesOf(await sealDropped(d, meta));
        await expectLater(openDropped(vaultKey, allowed, back([...List.filled(32, 0), ...b.sublist(32)])), rejected);
      });

      test('nonsense, and cut short', () async {
        await expectLater(openDropped(vaultKey, allowed, '${droppedPrefix}not base64!'), rejected);
        await expectLater(openDropped(vaultKey, allowed, back(List.filled(50, 1))), rejected);
        await expectLater(openDropped(vaultKey, allowed, 'plain'), rejected);
      });

      test('even from a phone on the list it says what a file is, and nothing else', () async {
        for (final bad in <Map<String, dynamic>>[
          {...meta, 'type': vaultFolderType},
          {...meta, 'type': vaultThumbType},
          {...meta, 'file_key': 'AAAA'},
          {...meta}..remove('file_key'),
          {...meta}..remove('file_id'),
          {...meta, 'size': 'big'},
          {...meta, 'folder': 1}, // would break the vault's list (review F5)
          {...meta, 'type': 5},
          {...meta, 'name': ''},
          {...meta, 'name': 'a/b'},
        ]) {
          await expectLater(openDropped(vaultKey, allowed, await sealDropped(d, bad)), rejected, reason: '$bad');
        }
      });

      test('a stolen device does not get out of its folders by a name that leads back up', () async {
        final given = {base64.encode(await d.public()): ['Backups/PC']};
        Future<Map<String, dynamic>> dropped(Map<String, dynamic> as) async => openDropped(vaultKey, allowed, await sealDropped(d, {...meta, ...as}), places: given);
        expect((await dropped({'folder': 'Backups/PC/2026..old/...'}))['folder'], 'Backups/PC/2026..old/...');
        for (final folder in ['Backups/PC/..', 'Backups/PC/../../Private', 'Backups/PC/./x', 'Backups/PC/a/..//b', '../Backups/PC']) {
          await expectLater(dropped({'folder': folder}), rejected, reason: folder);
        }
        for (final name in ['..', '.']) {
          await expectLater(dropped({'folder': 'Backups/PC', 'name': name}), rejected, reason: name);
        }
      });

      test('a sealed name of the vault, or a file key seal, is no dropped name', () async {
        final plain = await sealMeta(keys, meta);
        await expectLater(openDropped(vaultKey, allowed, plain), rejected);
        await expectLater(openDropped(vaultKey, allowed, '$droppedPrefix$plain'), rejected);
      });

      test('what a computer dropped opens here too', () async {
        final f = jsonDecode(File('test/fixtures/vault/dropped-computer.json').readAsStringSync()) as Map<String, dynamic>;
        expect(headerIsSafe(jsonDecode(f['header'])), isTrue);
        final m = await openDropped(vaultKey, [f['computer']], f['meta'], places: {f['computer']: ['Backups/Bilgisayarım/Belgeler']});
        expect([m['name'], m['folder']], [f['name'], f['folder']]);
        final out = File('${dir.path}/computer');
        await openFile(await vaultKeys(vaultKey), File('test/fixtures/vault/dropped-computer.kbv'), out, fileId: m['file_id'], size: m['size'], ownKey: base64.decode(m['file_key']));
        expect(await out.readAsString(), f['text']);
      });

      test('the fixture the web checks opens here too', () async {
        final f = jsonDecode(File('test/fixtures/vault/dropped.json').readAsStringSync()) as Map<String, dynamic>;
        final m = await openDropped(vaultKey, [f['phone']], f['meta']);
        expect(m['name'], f['name']);
        final v = await vaultKeys(vaultKey);
        final out = File('${dir.path}/fixture');
        await openFile(v, File('test/fixtures/vault/dropped.kbv'), out, fileId: m['file_id'], size: m['size'], ownKey: base64.decode(m['file_key']));
        expect(await out.readAsString(), f['text']);
        expect(base64.encode(await dropBoxPublic(vaultKey)), f['box']);
      });
    });

    setUp(() {
      stored = {};
      metas = {};
      calls = [];
      names = [];
      uploadMeta = {};
      revisions = {};
      bent = brokenRead = refused = null;
      inTrash.clear();
      vaultHeader = jsonEncode(header);
      failMeta = 0;
    });

    test('no vault yet, and a weakened one', () async {
      vaultHeader = null;
      expect(await Vault(api(), 'root', dir).load(), false);
      vaultHeader = jsonEncode({...header, 'kdf': {'m': 8, 't': 1, 'p': 1}});
      await expectLater(Vault(api(), 'root', dir).load(), throwsA(isA<VaultError>()));
    });

    test('the server sees neither the name nor the contents', () async {
      final v = await opened();
      final secret = File('${dir.path}/doc')..writeAsStringSync('the secret words');
      await v.add(secret, name: 'tax 2026.pdf');
      expect(names.single, matches(RegExp(r'^[0-9a-f]{32}\.kbv$')));
      final sent = latin1.decode(stored.values.single);
      expect(sent, startsWith('KBV1'));
      expect(sent, isNot(contains('secret')));
      // Not three letters: what is sealed is written in letters too, and now and then has them by chance.
      expect(metas.values.single, isNot(anyOf(contains('tax 2026'), contains(base64.encode(utf8.encode('tax 2026'.substring(0, 6)))))));
      expect(v.temp.listSync(), isEmpty);
      final list = await v.list();
      expect(list.single.name, 'tax 2026.pdf');
      expect(await (await v.open(list.single)).readAsString(), 'the secret words');
    });

    test('a picture made while a file is here unsealed is sealed beside it, and its failing fails nothing', () async {
      final v = await opened();
      await v.add(File('${dir.path}/clip')..writeAsStringSync('a video'), name: 'clip.mp4', picture: (plain) async => [1, 2, 3, 4]);
      await v.list();
      final clip = (await v.list()).single;
      final small = v.thumbs[clip.fileId];
      expect(small, isNotNull);
      expect(await (await v.open(small!)).readAsBytes(), [1, 2, 3, 4]);
      await v.add(File('${dir.path}/doc')..writeAsStringSync('a pdf'), name: 'doc.pdf', picture: (plain) async => throw Exception('cannot read it'));
      expect((await v.list()).map((f) => f.name).toSet(), {'clip.mp4', 'doc.pdf'});
    });

    test('a name that could not be stored at first is tried again', () async {
      final v = await opened();
      failMeta = 2;
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a');
      expect(metas, hasLength(1));
    });

    test('a name that cannot be stored is an error and leaves nothing here', () async {
      final v = await opened();
      failMeta = 99;
      await expectLater(v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a'), throwsA(isA<ApiError>()));
      expect(v.temp.listSync(), isEmpty);
    });

    group('moving into the vault', () {
      const text = 'the words of the original';
      final original = Node('orig', 'plans.txt', false, text.length, 'text/plain', 3, 1500000000000);
      String copyId() => stored.keys.firstWhere((k) => k != 'orig');
      setUp(() => stored['orig'] = Uint8List.fromList(utf8.encode(text)));

      test('the original goes only after the copy came back, and keeps its name, type and date', () async {
        final v = await opened();
        final parts = <double>[];
        await v.bringIn(original, progress: parts.add);
        final during = [...calls];
        final file = (await v.list()).single;
        expect(file.name, 'plans.txt');
        expect(file.meta['type'], 'text/plain');
        expect(file.meta['mtime'], 1500000000000);
        expect(await (await v.open(file)).readAsString(), text);
        final readBack = calls.indexOf('hash ${file.id}');
        expect(readBack, greaterThan(calls.indexWhere((c) => c.startsWith('PATCH'))));
        expect(during, isNot(contains('read ${file.id}')), reason: 'checked by its hash, not read back');
        expect(calls.indexOf('DELETE /nodes/orig'), greaterThan(readBack));
        expect(calls.indexOf('DELETE /trash/orig'), greaterThan(calls.indexOf('DELETE /nodes/orig')), reason: 'in the trash it could still be read');
        expect(revisions['orig'], '"3"', reason: 'the revision that was read');
        expect(stored.containsKey('orig'), isFalse);
        expect(latin1.decode(stored[file.id]!), isNot(contains('original')));
        expect(parts.last, 1);
      });

      test('a copy already on the phone is used, and nothing is downloaded', () async {
        final v = await opened();
        final here = File('${dir.path}/kept')..writeAsStringSync(text);
        MoveTiming? took;
        await v.bringIn(original, local: here, timing: (t) => took = t);
        expect(calls, isNot(contains('read orig')));
        expect(took?.downloaded, false);
        expect(await (await v.open((await v.list()).single)).readAsString(), text);
        expect(here.existsSync(), true, reason: 'the phone\'s copy is not this code\'s to delete');
        expect(stored.containsKey('orig'), isFalse);
      });

      test('a copy on the phone of another size is not trusted', () async {
        final v = await opened();
        final here = File('${dir.path}/kept')..writeAsStringSync('older');
        await v.bringIn(original, local: here);
        expect(calls, contains('read orig'));
        expect(await (await v.open((await v.list()).single)).readAsString(), text);
      });

      test('nothing readable stays behind', () async {
        final v = await opened();
        await v.bringIn(original);
        expect(v.temp.listSync(recursive: true), isEmpty);
      });

      Future<void> stays(Vault v) async {
        await expectLater(v.bringIn(original), throwsA(isA<Exception>()));
        expect(stored['orig'], isNotNull, reason: 'the original');
        expect(v.temp.listSync(recursive: true), isEmpty);
      }

      test('a copy the server changed stays out, and the original stays', () async {
        final v = await opened();
        // The next file to be stored is the one that is bent.
        bent = 'n${seq + 1}';
        await stays(v);
        expect(metas, isEmpty);
        expect(calls, isNot(contains('DELETE /nodes/orig')));
      });

      test('a copy that cannot be read back stays out, and the original stays', () async {
        final v = await opened();
        brokenRead = 'n${seq + 1}';
        await stays(v);
        expect(metas, isEmpty);
        expect(calls, isNot(contains('DELETE /nodes/orig')));
      });

      test('a copy that opens fine but holds something else stays out, and the original stays', () async {
        // Only a mistake here could make one: the server cannot, without the key.
        final other = File('${dir.path}/other')..writeAsStringSync('another file altogether!!');
        final v = _SealsTheWrongFile(api(), 'root', Directory('${dir.path}/temp'), other);
        await v.load();
        await v.recover(recovery);
        await stays(v);
        expect(metas, isEmpty);
        expect(calls, isNot(contains('DELETE /nodes/orig')));
      });

      test('a download cut short never reaches the vault', () async {
        final v = await opened();
        stored['orig'] = Uint8List.fromList(utf8.encode('the words'));
        await stays(v);
        expect(calls.where((c) => c.startsWith('PATCH')), isEmpty);
      });

      test('a file changed in the meantime is left where it is', () async {
        final v = await opened();
        refused = 'orig';
        await stays(v);
        expect(copyId(), isNotNull, reason: 'the copy is good, and now there are two');
        expect(calls, isNot(contains('DELETE /trash/orig')));
      });
    });

    group('moving out of the vault', () {
      const text = 'out in the open again';
      Future<(Vault, VaultFile)> withFile() async {
        final v = await opened();
        await v.add(File('${dir.path}/doc')..writeAsStringSync(text), name: 'tax.txt', type: 'text/plain', mtime: 1500000000000);
        calls.clear();
        return (v, (await v.list()).single);
      }

      test('the vault copy goes only after the server gave the same bytes back', () async {
        final (v, f) = await withFile();
        await v.takeOut(f);
        final out = stored.keys.firstWhere((k) => k != f.id, orElse: () => '');
        expect(utf8.decode(stored[out]!), text);
        expect(uploadMeta['filename'], 'tax.txt');
        expect(uploadMeta['parent_id'], 'root');
        expect(uploadMeta['mtime'], '1500000000000');
        expect(calls.indexOf('DELETE /nodes/${f.id}'), greaterThan(calls.indexOf('read $out')));
        expect(metas, isEmpty);
        expect(v.temp.listSync(recursive: true), isEmpty);
      });

      Future<void> stays(Vault v, VaultFile f) async {
        await expectLater(v.takeOut(f), throwsA(isA<Exception>()));
        expect(metas.containsKey(f.id), isTrue, reason: 'the vault copy');
        expect(calls, isNot(contains('DELETE /nodes/${f.id}')));
        expect(v.temp.listSync(recursive: true), isEmpty);
      }

      test('what comes back different is taken away, and the vault keeps its copy', () async {
        final (v, f) = await withFile();
        bent = 'n${seq + 1}';
        await stays(v, f);
        expect(stored.keys, [f.id]);
      });

      test('what cannot be read back is taken away, and the vault keeps its copy', () async {
        final (v, f) = await withFile();
        brokenRead = 'n${seq + 1}';
        await stays(v, f);
        expect(stored.keys, [f.id]);
      });

      test('a date the server would refuse does not hold a file in the vault', () async {
        final v = await opened();
        await v.add(File('${dir.path}/doc')..writeAsStringSync(text), name: 'a.txt', mtime: 0);
        await v.takeOut((await v.list()).single);
        expect(uploadMeta.containsKey('mtime'), isFalse);
      });
    });

    group('folders', () {
      Future<Vault> withTree() async {
        final v = await opened();
        await v.addFolder('Trips', '');
        await v.addFolder('2024', 'Trips');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a.txt', folder: 'Trips/2024');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('y'), name: 'b.txt', folder: 'Trips');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('z'), name: 'c.txt');
        return v;
      }

      VaultFile item(List<VaultFile> all, String name) => all.firstWhere((f) => f.name == name);

      test('a file knows its folder, and the server sees only one more sealed file', () async {
        final v = await withTree();
        final all = await v.list();
        expect(item(all, 'a.txt').path, 'Trips/2024/a.txt');
        expect(item(all, 'c.txt').folder, '');
        expect(item(all, '2024').isFolder, isTrue);
        expect(metas.values.join(), isNot(contains('Trips')));
        expect(names.every((n) => n.endsWith('.kbv')), isTrue);
        expect(v.temp.listSync(), isEmpty);
      });

      test('renaming a folder takes what is in it along, at any depth', () async {
        final v = await withTree();
        final was = await v.list();
        await v.changing(v.renamed(was, item(was, 'Trips'), 'Travel'))();
        final all = await v.list();
        expect(item(all, 'a.txt').folder, 'Travel/2024');
        expect(item(all, 'b.txt').folder, 'Travel');
        expect(item(all, '2024').folder, 'Travel');
        expect(item(all, 'c.txt').folder, '');
      });

      test('moving a folder takes what is in it along, and not into itself', () async {
        final v = await withTree();
        await v.addFolder('Old', '');
        var all = await v.list();
        await v.changing(v.moved(all, [item(all, '2024')], 'Old'))();
        all = await v.list();
        expect(item(all, 'a.txt').path, 'Old/2024/a.txt');
        expect(() => v.moved(all, [item(all, 'Old')], 'Old/2024'), throwsA(isA<VaultError>()));
        expect(item(await v.list(), 'a.txt').path, 'Old/2024/a.txt');
      });

      test('a folder with a similar name is not inside', () async {
        final v = await opened();
        await v.addFolder('Trip', '');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'k.txt', folder: 'Trips');
        final all = await v.list();
        expect(Vault.inside(all, item(all, 'Trip')), isEmpty);
      });

      test('a folder in the trash takes what is in it', () async {
        final v = await withTree();
        final all = await v.list();
        expect(await v.removing(all, [item(all, 'Trips')])(), isEmpty);
        expect((await v.list()).map((f) => f.name), ['c.txt']);
        expect(inTrash, isEmpty, reason: 'nobody could open it there');
      });

      test('many go in a few requests, each with its picture; one the server refuses stays with its own', () async {
        final v = await withTree();
        final doc = File('${dir.path}/doc')..writeAsStringSync('p');
        for (final n in ['p', 'q']) {
          await v.add(doc, name: '$n.jpg', picture: (_) async => utf8.encode('small $n'));
        }
        final all = await v.list(), kept = item(all, 'q.jpg');
        refused = kept.id;
        calls.clear();
        final left = await v.removing(all, [item(all, 'Trips'), item(all, 'a.txt'), item(all, 'p.jpg'), kept])();
        expect(left.map((r) => (r.id, r.message)), [(kept.id, 'changed')]);
        expect(calls, ['POST /nodes/trash', 'POST /nodes/trash', 'POST /trash/purge']);
        expect((await v.list()).map((f) => f.name).toSet(), {'c.txt', 'q.jpg'});
        expect(v.thumbs.keys, [kept.fileId]);
      });

      test('deleting and moving go on with the vault locked meanwhile', () async {
        final v = await withTree();
        await v.add(File('${dir.path}/doc')..writeAsStringSync('p'), name: 'p.jpg', picture: (_) async => utf8.encode('small'));
        final all = await v.list();
        final small = v.thumbs.length;
        final moving = v.changing(v.moved(all, [item(all, 'c.txt')], 'Trips')), going = v.removing(all, [item(all, 'b.txt'), item(all, 'p.jpg')]);
        await v.lock();
        await moving();
        expect(await going(), isEmpty);
        expect(small, 1);
        final after = await (await opened()).list();
        expect(item(after, 'c.txt').folder, 'Trips');
        expect(after.where((f) => f.name == 'b.txt'), isEmpty);
        expect(inTrash, isEmpty);
        expect(stored.keys.toSet().intersection(metas.keys.toSet()), hasLength(4), reason: 'the picture went with its file');
      });

      test('what is shown before the server knows holds against an older list, and is over with the job', () async {
        final v = await withTree();
        final all = await v.list(), behind = VaultBehind(), wait = Completer<void>();
        final a = item(all, 'a.txt'), b = item(all, 'b.txt'), to = v.moved(all, [b], '').single;
        final job = behind.run({a.id: null, b.id: to}, () => wait.future);
        expect(behind.over(all).map((f) => f.path), isNot(contains(a.path)));
        expect(item(behind.over(all), 'b.txt').folder, '');
        final before = behind.shown;
        wait.complete();
        await job;
        expect(behind.over(all).map((f) => f.path), contains(a.path), reason: 'the server says now');
        expect(behind.over(all, before).map((f) => f.path), isNot(contains(a.path)), reason: 'asked for before it was over');
      });

      test('one after the other, and a failure stops none of the next', () async {
        final behind = VaultBehind(), done = <int>[];
        final first = behind.run({}, () async {
          await Future<void>.delayed(const Duration(milliseconds: 20));
          done.add(1);
          throw VaultError('no');
        });
        final second = behind.run({}, () async => done.add(2));
        await expectLater(first, throwsA(isA<VaultError>()));
        await second;
        expect(done, [1, 2]);
      });

      test('a move in lands in the folder chosen', () async {
        final v = await withTree();
        stored['orig'] = Uint8List.fromList(utf8.encode('hello'));
        await v.bringIn(Node('orig', 'n.txt', false, 5, 'text/plain', 1, 0), folder: 'Trips');
        expect(item(await v.list(), 'n.txt').folder, 'Trips');
      });
    });

    group('folders of the vault', () {
      Future<void> put(String id, String name, String type, {String folder = '', int size = 1}) async =>
          metas[id] = await sealMeta(await vaultKeys(await unlockWithRecovery(jsonDecode(vaultHeader!), recovery)), {'file_id': id, 'name': name, 'type': type, 'size': size, 'mtime': 5, if (folder.isNotEmpty) 'folder': folder});

      test('one that is nowhere but in its files is seen, and can be renamed, moved and deleted like any other', () async {
        await put('f1', 'a.txt', '', folder: 'Backups/Phone');
        await put('f2', 'b.txt', '', folder: 'Backups/Phone/sub');
        await put('f3', 'c.txt', '', folder: 'Other');
        final v = await opened();
        var all = await v.list();
        expect(all.where((f) => f.isFolder).map((f) => f.path), unorderedEquals(['Backups', 'Backups/Phone', 'Backups/Phone/sub', 'Other']));
        calls.clear();
        await v.changing(v.renamed(all, all.firstWhere((f) => f.path == 'Backups/Phone'), 'Pixel'))();
        expect(calls.where((c) => c.startsWith('PUT')), unorderedEquals(['PUT /me/vault/items/f1', 'PUT /me/vault/items/f2']), reason: 'the server is asked nothing of what it does not have');
        all = await v.list();
        expect(all.map((f) => f.path), unorderedEquals(['Backups', 'Backups/Pixel', 'Backups/Pixel/sub', 'Other', 'Backups/Pixel/a.txt', 'Backups/Pixel/sub/b.txt', 'Other/c.txt']));
        await v.changing(v.moved(all, [all.firstWhere((f) => f.path == 'Backups/Pixel')], 'Other'))();
        all = await v.list();
        expect(all.map((f) => f.path), unorderedEquals(['Other', 'Other/Pixel', 'Other/Pixel/sub', 'Other/Pixel/a.txt', 'Other/Pixel/sub/b.txt', 'Other/c.txt']));
        expect(await v.removing(all, [all.firstWhere((f) => f.path == 'Other/Pixel')])(), isEmpty);
        expect(metas.keys, ['f3']);
      });

      test('one that is there twice is shown once, and the one too many goes: whoever deleted it lost what is in both', () async {
        await put('d2', 'Trips', vaultFolderType, size: 0);
        await put('d1', 'Trips', vaultFolderType, size: 0);
        await put('f1', 'a.txt', '', folder: 'Trips');
        final all = await (await opened()).list();
        expect([for (final f in all) (f.id, f.path)], unorderedEquals([('d1', 'Trips'), ('f1', 'Trips/a.txt')]));
        await pumpEventQueue();
        expect(metas.keys, unorderedEquals(['d1', 'f1']));
      });

      test('a path written in an odd way hides nothing', () async {
        await put('f1', 'a.txt', '', folder: '/Trips//2026/');
        final all = await (await opened()).list();
        expect(all.map((f) => f.path), unorderedEquals(['Trips', 'Trips/2026', 'Trips/2026/a.txt']));
      });
    });

    group('folders backed up into the vault', () {
      final folder = WatchedFolder('uri', 'Signal', toVault: true, wifiOnly: false);

      test('from a date on: an older file stays out of it', () async {
        final v = await opened(), phone = _Phone(dir, {'old.txt': 'first', 'new.txt': 'other'});
        phone._times['new.txt'] = DateTime(2026, 12, 25).millisecondsSinceEpoch;
        expect((await runVaultFolders(v, phone, [folder.copyWith(from: () => DateTime(2026, 12, 25))])).sent, 1);
        expect((await v.list()).where((f) => !f.isFolder).map((f) => f.path), ['Backups/Signal/new.txt']);
        expect((await runVaultFolders(v, phone, [folder])).sent, 1, reason: 'without the date it goes');
      });

      test('are sealed into Backups, once, and a changed file replaces its copy', () async {
        final v = await opened();
        final phone = _Phone(dir, {'sub/a.txt': 'first', 'b.txt': 'other'});
        expect((await runVaultFolders(v, phone, [folder, WatchedFolder('plain', 'Plain')])).sent, 2);
        var all = await v.list();
        expect(all.where((f) => !f.isFolder).map((f) => f.path).toSet(), {'Backups/Signal/sub/a.txt', 'Backups/Signal/b.txt'});
        expect(all.where((f) => f.isFolder).map((f) => f.path).toSet(), {'Backups', 'Backups/Signal', 'Backups/Signal/sub'});
        expect(stored.values.map(latin1.decode).join(), isNot(contains('first')));
        expect(v.temp.listSync(recursive: true), isEmpty);

        expect((await runVaultFolders(v, phone, [folder])).sent, 0, reason: 'nothing new');

        phone.change('sub/a.txt', 'second!');
        expect((await runVaultFolders(v, phone, [folder])).sent, 1);
        all = await v.list();
        final copies = all.where((f) => f.name == 'a.txt').toList();
        expect(copies, hasLength(1));
        expect(await (await v.open(copies.single)).readAsString(), 'second!');
      });

      test('are left alone by the backup that runs in the background, which has no key', () async {
        final phone = _Phone(dir, {'a.txt': 'secret'});
        final res = await runFolderBackup(api(), phone, 'root', [folder]);
        expect(res.sent, 0);
        expect(stored, isEmpty);
      });

      test('a changed file that cannot be sealed leaves the older copy in place', () async {
        final v = await opened();
        final phone = _Phone(dir, {'a.txt': 'first'});
        await runVaultFolders(v, phone, [folder]);
        phone.change('a.txt', 'second');
        failMeta = 99;
        final res = await runVaultFolders(v, phone, [folder]);
        expect((res.sent, res.stopped != null), (0, true));
        failMeta = 0;
        final copy = (await v.list()).firstWhere((f) => f.name == 'a.txt');
        expect(await (await v.open(copy)).readAsString(), 'first');
      });

      // The page of the open vault goes through the run all backups go through, and leaving it is not "Stop".
      test('the vault is left in the middle: the folder is not through, and goes on by itself', () async {
        Notify.off = true;
        lockFile = () async => File('${dir.path}/backup.lock');
        SharedPreferences.setMockInitialValues({'camera-folders': [jsonEncode(folder)]});
        final v = await opened(), phone = _Phone(dir, {'a.txt': 'x', 'b.txt': 'y', 'c.txt': 'z'}), names = <String>[];
        var left = false;
        Future<BackupResult> go() => BackupMonitor.runHere(api(), FakePhone([]), 'root', photos: false, only: {'uri'}, vault: v, folderPhone: phone, stop: () => left, onVaultFile: (name) {
              names.add(name);
              left = names.length == 2;
            });
        expect((await go()).sent, 1);
        var f = (await watchedFolders()).single;
        expect((f.unfinished, f.goesOn, f.lastRun, f.dueNow(DateTime.now(), charging: true)), (true, true, null, true));
        left = false;
        expect((await go()).sent, 2);
        f = (await watchedFolders()).single;
        expect((f.unfinished, f.goesOn, f.lastRun != null), (false, false, true));
        expect((await v.list()).where((f) => !f.isFolder).map((f) => f.name), unorderedEquals(['a.txt', 'b.txt', 'c.txt']));
      });

      test('one the phone does not open keeps none of the others back', () async {
        final v = await opened(), phone = _Phone(dir, {'a.txt': 'x', 'bad.txt': 'y', 'c.txt': 'z'})..broken = 'bad.txt';
        final res = await runVaultFolders(v, phone, [folder]);
        expect((res.sent, res.failed, res.stopped), (2, 1, null));
        phone.broken = null;
        expect((await runVaultFolders(v, phone, [folder])).sent, 1);
      });

      test('many files: the list of the vault is not asked for again with each of them', () async {
        final v = await opened(), phone = _Phone(dir, {for (var i = 0; i < 30; i++) 'sub${i % 3}/$i.txt': 'text $i'});
        calls.clear();
        await runVaultFolders(v, phone, [folder]);
        expect(calls.where((c) => c == 'GET /me/vault/items').length, lessThan(5));
        expect((await v.list()).where((f) => f.isFolder).map((f) => f.path), unorderedEquals(['Backups', 'Backups/Signal', 'Backups/Signal/sub0', 'Backups/Signal/sub1', 'Backups/Signal/sub2']));
      });

      test('wait for Wi-Fi if they should', () async {
        final v = await opened();
        final phone = _Phone(dir, {'a.txt': 'x'})..wifi = false;
        expect((await runVaultFolders(v, phone, [WatchedFolder('uri', 'S', toVault: true)])).sent, 0);
      });

      test('keep to the limit on mobile data: what fits goes and counts, the rest waits (K7207)', () async {
        final v = await opened();
        final phone = _Phone(dir, {'a.txt': 'x' * 5000, 'b.txt': 'small'})..wifi = false;
        final data = MobileData(limit: 1000);
        expect((await runVaultFolders(v, phone, [folder], data: data)).sent, 1);
        expect((await v.list()).where((f) => !f.isFolder).map((f) => f.name), ['b.txt']);
        expect(data.used, inInclusiveRange(5, 1000));
        phone.wifi = true;
        expect((await runVaultFolders(v, phone, [folder], data: data)).sent, 1);
      });
    });

    test('a small picture opens in memory, from what is kept, and nothing readable stays', () async {
      final v = await opened();
      v.sealedPictures = Directory('${dir.path}/kept');
      await v.add(File('${dir.path}/doc')..writeAsStringSync('a big picture'), name: 'p.jpg');
      final picture = (await v.list()).single;
      await v.addThumb(picture, utf8.encode('a small picture'));
      await v.list();
      final small = v.thumbs[picture.fileId]!;
      expect(utf8.decode(await v.openPicture(small)), 'a small picture');
      final kept = v.sealedPictures!.listSync().whereType<File>().toList();
      expect(kept, hasLength(1));
      expect(latin1.decode(kept.single.readAsBytesSync()), isNot(contains('small')), reason: 'kept sealed');
      stored.clear(); // the server has nothing to give now
      expect(utf8.decode(await v.openPicture(small)), 'a small picture', reason: 'a second look asks nothing of it');
      for (final e in v.temp.listSync(recursive: true).whereType<File>()) {
        expect(latin1.decode(e.readAsBytesSync()), isNot(contains('small')), reason: 'no plain copy in ${e.path}');
      }
    });

    test('a thumbnail is sealed, kept out of the list, and goes with its file', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('a big picture'), name: 'p.jpg');
      final picture = (await v.list()).single;
      await v.addThumb(picture, utf8.encode('a small picture'));
      final seen = await v.list();
      expect(seen.map((f) => f.name), ['p.jpg']);
      final small = v.thumbs[picture.fileId]!;
      expect(await (await v.open(small)).readAsString(), 'a small picture');
      expect(stored.values.map(latin1.decode).join(), isNot(contains('small')));
      await v.remove(seen.single);
      expect(metas, isEmpty, reason: 'nothing left of either');
      expect(v.temp.listSync().whereType<File>(), isEmpty);
    });

    group('the phone\'s own AES', () {
      tearDown(() => trustCipher(null, dir));

      test('is used when it gives the same bytes, and files stay readable either way', () async {
        final fast = _Cipher();
        expect(await trustCipher(fast, Directory('${dir.path}/c')), isTrue);
        expect(cipherName, 'native');
        final v = await opened();
        final text = 'x' * (chunkSize + 7);
        await v.add(File('${dir.path}/doc')..writeAsStringSync(text), name: 'big.txt');
        final f = (await v.list()).single;
        expect(fast.sealed, greaterThan(1));
        expect(await (await v.open(f)).readAsString(), text);
        await trustCipher(null, dir);
        expect(cipherName, 'dart');
        expect(await (await v.open(f)).readAsString(), text, reason: 'sealed the fast way, opened the Dart way');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('dart made'), name: 'small.txt');
        await trustCipher(fast, Directory('${dir.path}/c'));
        final small = (await v.list()).firstWhere((x) => x.name == 'small.txt');
        expect(await (await v.open(small)).readAsString(), 'dart made', reason: 'and the other way round');
      });

      test('what the web sealed opens through it', () async {
        await trustCipher(_Cipher(), Directory('${dir.path}/c'));
        final meta = await metaOf('more');
        final out = File('${dir.path}/out');
        await openFile(keys, sealedOf('more'), out, fileId: meta['file_id'], size: meta['size']);
        expect(await out.readAsBytes(), pattern(meta['size']));
      });

      test('one that gives other bytes is not used', () async {
        expect(await trustCipher(_Cipher(flip: true), Directory('${dir.path}/c')), isFalse);
        expect(cipherName, 'dart');
      });

      test('one that opens a changed file is not used', () async {
        expect(await trustCipher(_Cipher(lax: true), Directory('${dir.path}/c')), isFalse);
        expect(cipherName, 'dart');
      });

      test('one that opens to other bytes is not used', () async {
        expect(await trustCipher(_Cipher(garble: true), Directory('${dir.path}/c')), isFalse);
        expect(cipherName, 'dart');
      });

      test('the name must still fit the file: the server cannot swap two', () async {
        await trustCipher(_Cipher(), Directory('${dir.path}/c'));
        final meta = await metaOf('more'), other = await metaOf('one');
        final out = File('${dir.path}/out');
        await expectLater(openFile(keys, sealedOf('more'), out, fileId: other['file_id'], size: meta['size']), throwsA(isA<VaultError>()));
        await expectLater(openFile(keys, sealedOf('more'), out, fileId: meta['file_id'], size: meta['size'] - 1), throwsA(isA<VaultError>()));
        expect(out.existsSync(), isFalse);
      });

      test('a changed file is refused and leaves nothing', () async {
        await trustCipher(_Cipher(), Directory('${dir.path}/c'));
        final meta = await metaOf('more');
        final bent = File('${dir.path}/bent')..writeAsBytesSync(sealedOf('more').readAsBytesSync());
        final bytes = bent.readAsBytesSync();
        bytes[bytes.length - 3] ^= 1;
        bent.writeAsBytesSync(bytes);
        final out = File('${dir.path}/out');
        await expectLater(openFile(keys, bent, out, fileId: meta['file_id'], size: meta['size']), throwsA(anything));
        expect(out.existsSync(), isFalse);
        expect(File('${out.path}.part').existsSync(), isFalse);
      });
    });

    group('a link to one vault file', () {
      test('carries that file\'s key, which opens it and no other', () async {
        final v = await opened();
        await v.add(File('${dir.path}/doc')..writeAsStringSync('first'), name: 'a.txt', type: 'text/plain');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('second'), name: 'b.txt');
        final files = await v.list();
        final a = files.firstWhere((f) => f.name == 'a.txt'), b = files.firstWhere((f) => f.name == 'b.txt');
        final parts = (await v.linkTo(a)).split('.');
        expect(parts, hasLength(3));
        expect(parts[0], 'v1');
        final key = base64Url.decode(base64Url.normalize(parts[1]));
        expect(key, hasLength(32));
        expect(jsonDecode(utf8.decode(base64Url.decode(base64Url.normalize(parts[2])))), {'n': 'a.txt', 't': 'text/plain', 's': 5});
        expect(key, isNot(base64Url.decode(base64Url.normalize((await v.linkTo(b)).split('.')[1]))));

        // Opened with only that key, as the page does it.
        final sealed = stored[a.id]!, body = sealed.sublist(headerBytes);
        final id = sealed.sublist(4, 20);
        final place = [...ascii.encode('KBV1'), ...id, 0, 0, 0, 0, 0, 0, 0, 0, 1];
        final plain = await AesGcm.with256bits().decrypt(
          SecretBox(body.sublist(0, body.length - 16), nonce: [1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0], mac: Mac(body.sublist(body.length - 16))),
          secretKey: SecretKey(key),
          aad: place,
        );
        // The page keeps the size the link says and drops the padding, zeros all of it.
        expect(utf8.decode(plain.sublist(0, 5)), 'first');
        expect(plain.length, paddedSize(5));
        expect(plain.skip(5).every((x) => x == 0), true);
      });

      test('reads the same as on the web', () {
        // The same line is in web/e2e/vault-crypto.spec.ts.
        expect(linkFragment(List.generate(32, (i) => i), name: 'özel ad.txt', type: 'text/plain', size: 12), 'v1.AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8.eyJuIjoiw7Z6ZWwgYWQudHh0IiwidCI6InRleHQvcGxhaW4iLCJzIjoxMn0');
      });

      test('is not made for a file that is not what its name says', () async {
        final v = await opened();
        await v.add(File('${dir.path}/doc')..writeAsStringSync('one'), name: 'one.txt');
        await v.add(File('${dir.path}/doc')..writeAsStringSync('two'), name: 'two.txt');
        final files = await v.list();
        final one = files.firstWhere((f) => f.name == 'one.txt'), two = files.firstWhere((f) => f.name == 'two.txt');
        final swap = stored[one.id];
        stored[one.id] = stored[two.id]!;
        stored[two.id] = swap!;
        await expectLater(v.linkTo(one), throwsA(isA<VaultError>()));
      });
    });

    test('names are found however they were typed', () {
      final name = foldName('Şubat İşleri ÇİZELGE ı.PDF');
      for (final q in ['subat', 'ŞUBAT', 'isleri', 'cizelge', 'i.pdf']) {
        expect(name.contains(foldName(q)), isTrue, reason: q);
      }
      expect(name.contains(foldName('mart')), isFalse);
    });

    test('a file in the vault may be called anything', () async {
      final v = await opened();
      for (final name in ['sealed', 'x.kbv']) {
        await v.add(File('${dir.path}/doc')..writeAsStringSync('hello'), name: name);
      }
      for (final f in await v.list()) {
        expect(await (await v.open(f)).readAsString(), 'hello');
      }
    });

    test('files are the same only if every byte is', () async {
      File file(String name, List<int> bytes) => File('${dir.path}/$name')..writeAsBytesSync(bytes);
      final big = List.filled(chunkSize + 5, 7);
      expect(await sameBytes(file('a', big), file('b', big)), isTrue);
      expect(await sameBytes(file('c', []), file('d', [])), isTrue);
      expect(await sameBytes(file('e', [...big]..[chunkSize + 4] = 8), file('f', big)), isFalse);
      expect(await sameBytes(file('g', [1, 2]), file('h', [1])), isFalse);
    });

    test('a name from the vault cannot lead out of its folder', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: '../../../evil');
      final plain = await v.open((await v.list()).single);
      expect(plain.parent.parent.path, v.temp.path);
      expect(plain.uri.pathSegments.last, '.._.._.._evil');
      expect(safeName('..'), 'file');
      expect(safeName(''), 'file');
      expect(safeName(r'a\b'), 'a_b');
    });

    test('the server cannot swap two files', () async {
      final v = await opened();
      await v.add(File('${dir.path}/a')..writeAsStringSync('same size'), name: 'a');
      await v.add(File('${dir.path}/b')..writeAsStringSync('SAME SIZE'), name: 'b');
      final swap = stored['n${seq - 1}']!;
      stored['n${seq - 1}'] = stored['n$seq']!;
      stored['n$seq'] = swap;
      final first = (await v.list()).first;
      await expectLater(v.open(first), throwsA(isA<VaultError>()));
    });

    test('renaming keeps the rest, and an item of another vault is counted', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'old');
      final f = (await v.list()).single;
      await v.changing(v.renamed([f], f, 'new'))();
      final renamed = (await v.list()).single;
      expect(renamed.name, 'new');
      expect(renamed.fileId, f.fileId);
      metas['junk'] = base64.encode(List.filled(60, 1));
      expect(await v.list(), hasLength(1));
      expect(v.unreadable, 1);
    });

    test('deleting goes through the trash and does not stay there', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a');
      final f = (await v.list()).single;
      await v.remove(f);
      expect(await v.list(), isEmpty);
      expect(calls.indexOf('DELETE /trash/${f.id}'), greaterThan(calls.indexOf('DELETE /nodes/${f.id}')));
    });

    test('coming back from a viewer removes what it showed, not what is being sealed', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a');
      final plain = await v.open((await v.list()).single);
      final sealing = File('${v.temp.path}/busy.kbv')..writeAsStringSync('sealed');
      await v.forgetOpened();
      expect(await plain.exists(), false);
      expect(await sealing.exists(), true);
      expect(v.isOpen, true);
    });

    test('locking forgets the keys and removes what was opened', () async {
      final v = await opened();
      await v.add(File('${dir.path}/doc')..writeAsStringSync('x'), name: 'a');
      final plain = await v.open((await v.list()).single);
      expect(await plain.exists(), true);
      await v.lock();
      expect(v.isOpen, false);
      expect(await plain.exists(), false);
      expect(await v.temp.exists(), false);
    });
  });

  group('a vault made on the phone', () {
    test('opens with its password and its recovery key, and with nothing else', () async {
      final made = await createVault('a long vault password');
      expect(headerIsSafe(made.header), true);
      expect(await unlockWithPassword(made.header, 'a long vault password'), made.key);
      expect(await unlockWithRecovery(made.header, made.recovery), made.key);
      await expectLater(unlockWithPassword(made.header, 'not the password'), throwsA(isA<VaultError>()));
      expect(jsonEncode(made.header).contains(base64.encode(made.key)), false);
    });

    test('a recovery key survives being written down', () {
      final key = List.generate(32, (i) => (i * 37 + 11) % 256);
      final text = encodeRecovery(key);
      expect(text.split('-').every((g) => g.length <= 4), true);
      expect(decodeRecovery(text), key);
      expect(decodeRecovery(text.toLowerCase().replaceAll('-', ' ')), key);
    });

    test('a new password leaves the recovery key and the vault key alone', () async {
      final made = await createVault('a long vault password');
      final next = await headerWithPassword(made.header, made.key, 'another long password');
      expect(await unlockWithPassword(next, 'another long password'), made.key);
      expect(await unlockWithRecovery(next, made.recovery), made.key);
      await expectLater(unlockWithPassword(next, 'a long vault password'), throwsA(isA<VaultError>()));
    });

    final out = Platform.environment['KEPT_VAULT_OUT'];
    test('leaves one for the web app to open', () async {
      final made = await createVault(fixture['password']);
      File('$out/made-here.json').writeAsStringSync(jsonEncode({'header': made.header, 'recovery': made.recovery, 'key': base64.encode(made.key)}));
    }, skip: out == null ? 'KEPT_VAULT_OUT not set' : false);
  });

  test('locking works with a key that cannot be written to, as one from the fingerprint is', () async {
    final dir = await Directory.systemTemp.createTemp('lock');
    addTearDown(() => dir.delete(recursive: true));
    final vault = Vault(Api('https://k', token: 't', client: MockClient((_) async => http.Response('{}', 200))), 'root', Directory('${dir.path}/temp'));
    await vault.unlockWithKey(Uint8List.fromList(List.filled(32, 7)).asUnmodifiableView());
    expect(vault.isOpen, true);
    await vault.lock();
    expect(vault.isOpen, false);
    expect(vault.key, isNull);
  });

  group('an older header from the server is said (review F10)', () {
    late String offered;
    late int at;
    Vault fresh() => Vault(Api('https://k', token: 't', client: MockClient((r) async => http.Response(jsonEncode({'header': offered, 'revision': at}), 200))), 'root', Directory('${dir.path}/t'));

    test('a lower revision, or another header at the same one, is noticed; a higher one is taken', () async {
      offered = jsonEncode(header);
      at = 5;
      final first = fresh();
      expect(await first.load(), true);
      expect(first.older, isNull);

      at = 3;
      final rolledBack = fresh();
      await rolledBack.load();
      expect(rolledBack.older, (seen: 5, now: 3));

      at = 5;
      offered = jsonEncode({...header, 'droppers': 'c3dhcHBlZA=='});
      final swapped = fresh();
      await swapped.load();
      expect(swapped.older, (seen: 5, now: 5));

      at = 6;
      final newer = fresh();
      await newer.load();
      expect(newer.older, isNull);
      at = 5;
      final behind = fresh();
      await behind.load();
      expect(behind.older, (seen: 6, now: 5), reason: 'the newest seen is remembered');
    });

    test('an old header with a higher number on it is noticed too: the number is the server\'s word', () async {
      offered = jsonEncode(header);
      at = 5;
      await fresh().load();
      offered = jsonEncode({...header, 'droppers': 'bmV3'});
      at = 6;
      await fresh().load();
      offered = jsonEncode(header);
      at = 99;
      final old = fresh();
      await old.load();
      expect(old.older, (seen: 6, now: 99));
      final again = fresh();
      await again.load();
      expect(again.older, isNotNull, reason: 'it is not taken for the newest');
    });

    test('the person can take it, after a start over elsewhere; then it is the newest seen', () async {
      offered = jsonEncode(header);
      at = 9;
      await fresh().load();
      at = 1;
      final restarted = fresh();
      await restarted.load();
      expect(restarted.older, isNotNull);
      await restarted.acceptOlder();
      expect(restarted.older, isNull);
      final again = fresh();
      await again.load();
      expect(again.older, isNull);
    });
  });

  test('the key behind the fingerprint is for its own vault only, and follows a new recovery key made here', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({});
    const channel = MethodChannel('keptbox/platform');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (call) async => call.method == 'lockSeal' ? {'iv': Uint8List(12), 'sealed': Uint8List(48)} : null);
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final keys = VaultKeyStore('robin');
    final made = await createVault('one password');
    expect(await keys.isFor(made.header), false, reason: 'none kept');
    expect(await keys.save(made.key, made.header), true);
    expect(await keys.isFor(made.header), true);
    expect(await keys.isFor(await headerWithPassword(made.header, made.key, 'another')), true, reason: 'the password does not change the key');

    final startedOver = await createVault('one password');
    expect(await keys.isFor(startedOver.header), false);

    final renewed = await headerWithRecovery(made.header, made.key);
    expect(await keys.isFor(renewed.header), false);
    await keys.renew(renewed.header);
    expect(await keys.isFor(renewed.header), true);

    SharedPreferences.setMockInitialValues({'vault-finger-robin': jsonEncode({'iv': 'AA==', 'sealed': 'AA=='})});
    expect(await keys.isFor(made.header), isNull, reason: 'kept by an older version, which noted nothing');
  });

  test('the fingerprint prompt offers the vault password as its way out, and no phone lock (K710)', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    SharedPreferences.setMockInitialValues({'vault-finger-robin': jsonEncode({'iv': base64.encode([1]), 'sealed': base64.encode([2])})});
    Map<dynamic, dynamic>? asked;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), (call) async {
      if (call.method == 'lockOpen') asked = call.arguments as Map;
      return null; // the person chose the password
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(const MethodChannel('keptbox/platform'), null));
    expect(await VaultKeyStore('robin').read(), isNull);
    expect(asked?['cancel'], 'Use the vault password');
    expect('${asked?['subtitle']}', isNot(contains('lock')), reason: 'only a fingerprint opens it (review F4)');
  });
}
