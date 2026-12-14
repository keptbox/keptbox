import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/share_in.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/pool.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

const anyNetwork = MediaRules(photosOnData: true, videosOnData: true);

class _Bytes implements UploadData {
  _Bytes(this.text);
  final String text;
  bool closed = false;
  @override
  Future<int> length() async => text.length;
  @override
  Future<List<int>> read(int offset, int count) async => utf8.encode(text).sublist(offset, offset + count);
  @override
  Future<void> close() async => closed = true;
}

class _Unreadable extends _Bytes {
  _Unreadable() : super('');
  @override
  Future<int> length() async => throw PlatformException(code: 'unreadable');
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late List<String> uploaded; // what finished, in order
  late List<Map<String, dynamic>> inFolder;
  late Map<String, (int, int)> open; // location: received, length
  late List<String> patched;
  late int creates;
  var offlineAfter = 1 << 30;
  var patchDown = false;
  http.Response? refuse;
  // The Camera folder on the server: there, moved elsewhere, or deleted.
  var cameraMoved = false, cameraDeleted = false, listingsFail = false;

  setUp(() async {
    cameraMoved = cameraDeleted = listingsFail = false;
    dir = await Directory.systemTemp.createTemp('kb');
    uploaded = [];
    inFolder = [];
    open = {};
    patched = [];
    creates = 0;
    offlineAfter = 1 << 30;
    patchDown = false;
    refuse = null;
  });
  tearDown(() => dir.delete(recursive: true));

  MediaItem item(String id, {String? name, String? body, String version = ''}) {
    final f = File('${dir.path}/$id')..writeAsStringSync(body ?? 'photo $id');
    return MediaItem(id, name ?? '$id.jpg', () async => f, version: version);
  }

  var metadata = <String, String>{};
  String nameIn(http.BaseRequest r) {
    metadata = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
    return metadata['filename']!;
  }


  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path;
        if (path.endsWith('/nodes/cam')) {
          return cameraDeleted ? http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404) : http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1, 'mtime': 0}), 200);
        }
        if (path.endsWith('/children') && r.method == 'GET') {
          if (listingsFail) return http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'no'}}), 500);
          if (path.contains('/root/')) return http.Response(jsonEncode({'items': [if (!cameraDeleted && !cameraMoved) {'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1, 'mtime': 0}]}), 200);
          return http.Response(jsonEncode({'items': inFolder}), 200);
        }
        if (path.endsWith('/children')) {
          expect(jsonDecode(r.body)['exist_ok'], true);
          return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir'}), 201);
        }
        if (r.method == 'POST') {
          if (uploaded.length >= offlineAfter) throw http.ClientException('down');
          if (refuse != null) return refuse!;
          creates++;
          final at = '/api/v1/uploads/$creates-${nameIn(r)}';
          open[at] = (0, int.parse(r.headers['Upload-Length']!));
          return http.Response('', 201, headers: {'location': at, 'upload-offset': '0'});
        }
        if (r.method == 'HEAD') {
          final s = open[path];
          if (s == null) return http.Response('', 404);
          return http.Response('', 200, headers: {'upload-offset': '${s.$1}', 'upload-length': '${s.$2}'});
        }
        if (patchDown) throw http.ClientException('down');
        patched.add('$path@${r.headers['Upload-Offset']}');
        uploaded.add(path.split('-').last);
        return http.Response('', 204, headers: {'kept-node-id': 'n', 'upload-offset': '${open[path]!.$2}'});
      }))..wait = (_) async {};

  test('at the end of a run each album, what was found in it and the folders are handed on for the albums on the server (K1713); not after Stop', () async {
    final phone = FakePhone([item('a'), item('b')]);
    List<(Album, List<MediaItem>, String)>? found;
    Map<String, String>? places;
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork, albumsToo: (f, p) async {
      found = f;
      places = p;
    });
    expect(found!.single.$1.id, 'camera');
    expect(found!.single.$2.map((m) => m.id), ['a', 'b']);
    expect(found!.single.$3, cameraFolder);
    expect(places![cameraFolder], 'cam');
    found = null;
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork, albumsToo: (f, p) async => found = f);
    expect(found, isNotNull, reason: 'nothing new to send: the albums are still looked after');
    found = null;
    await runCameraBackup(api(), FakePhone([item('c')]), 'root', rules: anyNetwork, stop: () => true, albumsToo: (f, p) async => found = f);
    expect(found, isNull);
    // A failing album step never fails the backup.
    final res = await runCameraBackup(api(), FakePhone([item('d')]), 'root', rules: anyNetwork, albumsToo: (f, p) async => throw StateError('no'));
    expect(res.stopped, isNull);
  });

  test('Stop is heard between albums while looking, not only once files go (K1601)', () async {
    final read = <String>[];
    final phone = _Albums({'Camera': [item('a')], 'WhatsApp': [item('w')]}, read);
    var stopped = false;
    final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules(), stop: () => stopped);
    expect(read, ['Camera', 'WhatsApp']); // not stopped: both looked at
    read.clear();
    final again = _Albums({'Camera': [item('b')], 'WhatsApp': [item('x')]}, read, onRead: () => stopped = true);
    final res2 = await runCameraBackup(api(), again, 'root', rules: const MediaRules(), stop: () => stopped);
    expect(res2.stopped, 'paused');
    expect(read, ['Camera'], reason: 'the next album is not read once Stop was said');
    expect(res.stopped, isNull);
  });

  // K1745: on Android 9 the phone refused to list an album ("ORDER BY LIMIT"), and the whole run failed every
  // time. One the phone will not list is left, said by name, and the others still go.
  test('an album the phone will not list is left, by name, and the others still go', () async {
    final phone = _Unlistable({'Camera': [item('a')], 'Broken': [item('x')], 'WhatsApp': [item('w')]}, 'Broken');
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(res.unread.single, startsWith('Broken: '));
    expect(res.unread.single, contains('near "LIMIT"'));
    expect(res.sent, 2, reason: 'Camera and WhatsApp went');
    expect(res.stopped, isNull, reason: 'the monitor says it, the run itself is not cut');
  });

  test('while it looks, it says which album of how many, how many photos looked at and how many are new (K1701)', () async {
    final phone = _Albums({'Camera': [item('a'), item('b')], 'WhatsApp': [item('w')]}, []);
    final said = <String>[];
    await runCameraBackup(api(), phone, 'root', rules: const MediaRules(), onProgress: (n) {
      if (n.looking && n.where != null) said.add('${n.inFolders} ${n.where} ${n.step}/${n.steps} ${n.checked}/${n.expected} new ${n.found}');
    });
    expect(said, ['false Camera 1/2 0/3 new 0', 'false Camera 1/2 2/3 new 2', 'false WhatsApp 2/2 2/3 new 2', 'false WhatsApp 2/2 3/3 new 3']);
  });

  test('sends what is new, once', () async {
    final phone = FakePhone([item('a'), item('b')]);
    var res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
    expect(res.sent, 2);
    expect(uploaded, ['a.jpg', 'b.jpg']);
    phone.items = [...phone.items, item('c')];
    res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
    expect(res.sent, 1);
    expect(uploaded, ['a.jpg', 'b.jpg', 'c.jpg']);
    expect(phone.released, 2); // let go after each batch of a run: one batch each here
  });

  group('what was deleted on the server', () {
    Future<FakePhone> sentTwo() async {
      final phone = FakePhone([item('a'), item('b')]);
      await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
      expect(uploaded, ['a.jpg', 'b.jpg']);
      uploaded.clear();
      return phone;
    }

    test('a whole folder deleted goes again, all of it', () async {
      final phone = await sentTwo();
      cameraDeleted = true;
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
      expect(res.sent, 2);
      expect(uploaded, ['a.jpg', 'b.jpg']);
    });

    test('also when this phone never learned the folder, as after an update', () async {
      final phone = await sentTwo();
      phone.places = {};
      cameraDeleted = true;
      expect((await runCameraBackup(api(), phone, 'root', rules: const MediaRules())).sent, 2);
    });

    test('one photo deleted stays deleted: the folder is still there', () async {
      final phone = await sentTwo();
      inFolder = []; // neither is there any more
      expect((await runCameraBackup(api(), phone, 'root', rules: const MediaRules())).sent, 0);
      expect(uploaded, isEmpty);
    });

    test('a folder moved or renamed is not deleted', () async {
      final phone = await sentTwo();
      cameraMoved = true;
      expect((await runCameraBackup(api(), phone, 'root', rules: const MediaRules())).sent, 0);
    });

    test('a server that cannot answer sends nothing again', () async {
      final phone = await sentTwo();
      phone.places = {};
      listingsFail = true;
      expect((await runCameraBackup(api(), phone, 'root', rules: const MediaRules())).sent, 0);
      expect(phone.marked, hasLength(2));
    });
  });

  test('waits for permission and for Wi-Fi', () async {
    final phone = FakePhone([item('a')])..wifi = false;
    expect((await runCameraBackup(api(), phone, 'root', rules: const MediaRules())).stopped, 'wifi');
    expect(uploaded, isEmpty);
    expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork)).sent, 1);
    final denied = FakePhone([item('b')])..permission = false;
    expect((await runCameraBackup(api(), denied, 'root', rules: anyNetwork)).stopped, 'permission');
  });

  test('backs up the chosen albums only, and a photo in two albums once', () async {
    final shared = item('a');
    final phone = FakePhone([shared, item('b')])
      ..shelves['screens'] = [item('c')]
      ..shelves['trip'] = [shared, item('d')]
      ..chosen = {'camera', 'trip'};
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(uploaded, ['a.jpg', 'b.jpg', 'd.jpg']);
    phone.chosen = null;
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(uploaded, ['a.jpg', 'b.jpg', 'd.jpg', 'c.jpg']);
  });

  test('after a reinstall nothing is sent twice', () async {
    final a = item('a'), b = item('b', name: 'IMG.jpg', body: 'second');
    inFolder = [
      {'id': '1', 'name': 'a.jpg', 'kind': 'file', 'size': await (await a.open())!.length()},
      {'id': '2', 'name': 'IMG.jpg', 'kind': 'file', 'size': 1},
      {'id': '3', 'name': 'IMG (2).jpg', 'kind': 'file', 'size': 6},
    ];
    final phone = FakePhone([a, b, item('c')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(uploaded, ['c.jpg']);
    expect(res.sent, 1);
    expect(phone.marked, {'a', 'b', 'c'});
  });

  test('a different photo with a name already taken is sent, not skipped', () async {
    inFolder = [
      {'id': '1', 'name': 'IMG_0001.jpg', 'kind': 'file', 'size': 3},
    ];
    final phone = FakePhone([item('a', name: 'IMG_0001.jpg', body: 'longer than the other one')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(res.sent, 1);
    expect(uploaded, ['IMG_0001.jpg']);
  });

  test('FolderIndex treats only the server\'s numbering as the same name', () {
    final i = FolderIndex([Node('1', 'IMG (2).JPG', false, 5, null, 1, 0), Node('2', 'dir', true, 5, null, 1, 0)]);
    expect(i.has('img.jpg', 5), true);
    expect(i.has('img.jpg', 6), false);
    expect(i.has('img2.jpg', 5), false);
    expect(i.has('dir', 5), false);
  });

  test('offline halfway goes on later from where it stopped', () async {
    offlineAfter = 1;
    final phone = FakePhone([item('a'), item('b'), item('c')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(res.stopped, isNotNull);
    expect(phone.marked, {'a'});
    offlineAfter = 1 << 30;
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(uploaded, ['a.jpg', 'b.jpg', 'c.jpg']);
  });

  test('an upload cut off halfway goes on in the next run', () async {
    patchDown = true;
    final phone = FakePhone([item('a')]);
    expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork)).stopped, isNotNull);
    expect(phone.uploads, hasLength(1));
    final at = phone.uploads.values.single;
    open[at] = (3, open[at]!.$2);
    patchDown = false;
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(res.sent, 1);
    expect(creates, 1);
    expect(patched, ['$at@3']);
    expect(phone.uploads, isEmpty);
  });

  test('an unfinished upload is not continued with other bytes', () async {
    patchDown = true;
    final phone = FakePhone([item('a', version: '1')]);
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    patchDown = false;
    phone.items = [item('a', version: '2')]; // edited, same size
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(creates, 2);

    patchDown = true;
    final other = FakePhone([item('b')]);
    await runCameraBackup(api(), other, 'root', rules: anyNetwork);
    patchDown = false;
    other.items = [item('b', body: 'another length')]; // same version, other size
    await runCameraBackup(api(), other, 'root', rules: anyNetwork);
    expect(creates, 4);
    expect(patched.last, endsWith('@0'));
  });

  test('an upload the server forgot starts over', () async {
    patchDown = true;
    final phone = FakePhone([item('a')]);
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    open.clear();
    patchDown = false;
    expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork)).sent, 1);
    expect(creates, 2);
  });

  test('a full account stops the run, a refused file does not', () async {
    refuse = http.Response(jsonEncode({'error': {'code': 'quota_exceeded', 'message': 'full'}}), 413);
    final phone = FakePhone([item('a'), item('b')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(res.stopped, 'full');
    expect(res.failed, 0);
    expect(phone.marked, isEmpty);

    refuse = http.Response(jsonEncode({'error': {'code': 'invalid_name', 'message': 'bad'}}), 400);
    final next = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect((next.stopped, next.failed), (null, 2));
    expect(phone.marked, isEmpty);
  });


  test('a photo keeps the date the phone knows it by, for files with none inside', () async {
    final f = File('${dir.path}/IMG.jpg')..writeAsBytesSync([1, 2, 3]);
    final phone = FakePhone([MediaItem('w', 'IMG.jpg', () async => f, taken: 1234567890)]);
    await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
    expect(metadata['mtime'], '1234567890');
  });

  test('a file that cannot be read is counted and not marked', () async {
    final gone = MediaItem('y', 'y.jpg', () async => File('${dir.path}/nothing'));
    final phone = FakePhone([MediaItem('x', 'x.jpg', () async => null), gone, item('a')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect((res.sent, res.failed), (1, 2));
    expect(phone.marked, {'a'});
  });

  test('more than one batch of marks is all saved', () async {
    final phone = FakePhone([for (var i = 0; i < 60; i++) item('p$i')]);
    await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
    expect(phone.marked, hasLength(60));
  });

  group('what another app shared', () {
    setUp(() => SharedPreferences.setMockInitialValues({}));
    UploadData Function(SharedFile) bytes(String text) => (_) => _Bytes(text);

    test('goes under a safe name, into the folder chosen, with its own date, and is closed', () async {
      final data = _Bytes('pdf');
      expect(await sendShared(api(), 'folder', [SharedFile('content://x', '../../shared_prefs/doc.pdf', mtime: 1234)], open: (_) => data), 'Shared to KeptBox');
      expect(uploaded.single, '.._.._shared_prefs_doc.pdf');
      expect(data.closed, true);
      expect((metadata['parent_id'], metadata['mtime']), ('folder', '1234'));
    });

    test('one of a name to replace goes as a new version, and only that one', () async {
      await sendShared(api(), 'folder', [SharedFile('content://x', 'doc.pdf')], open: bytes('pdf'), replace: {'doc.pdf'});
      expect(metadata['on_conflict'], 'replace');
      await sendShared(api(), 'folder', [SharedFile('content://x', 'other.pdf')], open: bytes('pdf'), replace: {'doc.pdf'});
      expect(metadata['on_conflict'], 'rename');
    });

    test('a failed one says why, and the others still go', () async {
      refuse = http.Response(jsonEncode({'error': {'code': 'quota_exceeded', 'message': 'full'}}), 413);
      expect(await sendShared(api(), 'root', [SharedFile('content://x', 'doc.pdf')], open: bytes('pdf')), 'full');
    });

    test('one the other app no longer lets us read says so', () async {
      expect(await sendShared(api(), 'root', [SharedFile('content://x', 'doc.pdf')], open: (_) => _Unreadable()), isNot('Shared to KeptBox'));
    });
  });

  group('addresses', () {
    test('plain http out on the internet is warned about', () {
      for (final a in ['http://kept.example.com', 'http://8.8.8.8:8080', 'http://172.32.0.1', 'http://100.128.0.1', 'http://[2001:db8::1]/', 'http://10.example.com']) {
        expect(notEncrypted(a), true, reason: a);
      }
    });
    test('https and the own network are not', () {
      for (final a in ['', 'kept.example.com', 'https://kept.example.com', 'http://192.168.1.10:8080', 'http://10.0.0.2', 'http://172.16.3.1', 'http://172.31.3.1', 'http://127.0.0.1:8080', 'http://localhost:8080', 'http://nas', 'http://nas.local', 'http://box.lan', 'http://100.64.1.2', 'http://[fd00::1]:8080', 'http://192', 'http://192.168', 'http://192.168.1']) { // the last three: still being typed
        expect(notEncrypted(a), false, reason: a);
      }
    });
  });

  group('changing account', () {
    setUp(() => SharedPreferences.setMockInitialValues({'camera-sent': ['a', 'b'], 'camera-enabled': true, 'camera-upload-x@1': '/api/v1/uploads/u', 'other': 'kept'}));

    test('the same account keeps what it knows', () async {
      await useAccount('https://k|alice');
      await useAccount('https://k|alice');
      expect((await SharedPreferences.getInstance()).getStringList('camera-sent'), ['a', 'b']);
    });

    test('another one starts clean', () async {
      await useAccount('https://k|alice');
      await useAccount('https://k|bob');
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getKeys().where((k) => k.startsWith('camera-')), isEmpty);
      expect(prefs.getString('other'), 'kept');
      expect(prefs.getString('account'), 'https://k|bob');
    });

    test('signing out leaves nothing of the camera', () async {
      await useAccount('https://k|alice');
      await forgetPhone();
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getKeys(), {'other'});
    });
  });

  test('a run says how it goes, file by file', () async {
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
      if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
      return http.Response('', 201, headers: {'kept-node-id': 'n'});
    }));
    final dir = await Directory.systemTemp.createTemp('progress');
    addTearDown(() => dir.delete(recursive: true));
    final items = <MediaItem>[];
    for (final name in ['a.jpg', 'b.jpg', 'c.jpg']) {
      final f = await File('${dir.path}/$name').writeAsString('photo $name');
      items.add(MediaItem(name, name, () async => f));
    }
    final phone = FakePhone(items);
    final seen = <String>[], sent = <String>[];
    final res = await runCameraBackup(api, phone, 'root', rules: anyNetwork, onSent: (n, _, _, node) => sent.add('$n $node'), onProgress: (p) => seen.add('${p.looking} ${p.done}/${p.total} ${p.name}'));
    expect(res.sent, 3);
    expect(sent, ['a.jpg n', 'b.jpg n', 'c.jpg n'], reason: 'each says where it went on the server');
    expect(seen.first, 'true 0/0 null');
    expect(seen, contains('false 1/3 b.jpg'));
    expect(seen.last, 'false 3/3 c.jpg');
  });

  test('Stop is at once: the file in flight ends at its next chunk, stays on the server to go on (K704)', () async {
    var stopNow = false;
    final asked = <String>[];
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      asked.add('${r.method} ${r.url.path}');
      if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
      if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
      if (r.method == 'POST') return http.Response('', 201, headers: {'location': '/api/v1/uploads/u1'});
      if (r.method == 'PATCH') {
        stopNow = true; // the person presses Stop while this chunk goes
        return http.Response('', 204, headers: {'upload-offset': '${r.bodyBytes.length}'});
      }
      return http.Response('', 204);
    }));
    final dir = await Directory.systemTemp.createTemp('stop');
    addTearDown(() => dir.delete(recursive: true));
    final big = await File('${dir.path}/big.mp4').writeAsBytes(List.filled(20 << 20, 1)); // more than one chunk
    final phone = FakePhone([MediaItem('big', 'big.mp4', () async => big, isVideo: true)]);
    final res = await runCameraBackup(api, phone, 'root', rules: anyNetwork, stop: () => stopNow);
    expect(res.sent, 0);
    expect(res.stopped, 'paused');
    expect(asked.where((a) => a.startsWith('PATCH')), hasLength(1), reason: 'not the rest of the file after Stop');
    expect(asked.where((a) => a.startsWith('DELETE')), isEmpty, reason: 'kept on the server, to go on from there');
    expect(phone.uploads.values, ['/api/v1/uploads/u1'], reason: 'the next run takes it up again');
  });

  test('pausing stops after the file in hand, and the rest waits', () async {
    var uploads = 0; // Stop is pressed while the first file goes up
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
      if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
      uploads++;
      return http.Response('', 201, headers: {'kept-node-id': 'n'});
    }));
    final dir = await Directory.systemTemp.createTemp('pause');
    addTearDown(() => dir.delete(recursive: true));
    final items = <MediaItem>[];
    for (final name in ['a.jpg', 'b.jpg']) {
      final f = await File('${dir.path}/$name').writeAsString('photo $name');
      items.add(MediaItem(name, name, () async => f));
    }
    final phone = FakePhone(items);
    final res = await runCameraBackup(api, phone, 'root', rules: anyNetwork, stop: () => uploads > 0);
    expect(res.sent, 1);
    expect(res.stopped, 'paused');
    expect(await phone.sent(), {'a.jpg'});
  });

  group('what may go over which network', () {
    MediaItem video(String name) => MediaItem(name, '$name.mp4', () async {
          final f = File('${dir.path}/$name.mp4');
          await f.writeAsString(name);
          return f;
        }, isVideo: true);

    test('out of the house the photos go and the videos wait', () async {
      final phone = FakePhone([item('a'), video('v')])..wifi = false;
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules(photosOnData: true));
      expect((res.sent, res.waiting, res.stopped), (1, 1, 'wifi'));
      expect(uploaded, ['a.jpg']);
      phone.wifi = true; // home again: only what waited
      final later = await runCameraBackup(api(), phone, 'root', rules: const MediaRules(photosOnData: true));
      expect((later.sent, later.waiting, later.stopped), (1, 0, null));
      expect(uploaded, ['a.jpg', 'v.mp4']);
    });

    test('with nothing allowed on mobile data nothing touches the network', () async {
      final phone = FakePhone([item('a'), video('v')])..wifi = false;
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
      expect((res.sent, res.waiting, res.stopped), (0, 2, 'wifi'));
      expect(uploaded, isEmpty);
    });

    test('videos can stay out altogether, and are then not waited for', () async {
      final phone = FakePhone([item('a'), video('v')]);
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules(videos: false));
      expect((res.sent, res.waiting, res.stopped), (1, 0, null));
      expect(uploaded, ['a.jpg']);
    });

    test('videos over mobile data only if they were allowed', () async {
      final phone = FakePhone([video('v')])..wifi = false;
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules(videosOnData: true));
      expect(res.sent, 1);
    });

    test('nothing new means all is well, whatever the network', () async {
      final phone = FakePhone([])..wifi = false;
      final res = await runCameraBackup(api(), phone, 'root', rules: const MediaRules());
      expect((res.waiting, res.stopped), (0, null));
    });
  });

  group('a video', () {
    test('gets a picture from the phone, and a backup never fails over it', () async {
      var asked = 0;
      final phone = FakePhone([
        MediaItem('v', 'v.mp4', () async => File('${dir.path}/v')..writeAsStringSync('video'), isVideo: true, poster: () async {
          asked++;
          throw Exception('no picture');
        }),
      ]);
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
      expect((res.sent, res.failed, asked), (1, 0, 1));
    });

    test('a photo does not ask for one', () async {
      var asked = 0;
      final phone = FakePhone([
        MediaItem('p', 'p.jpg', () async => File('${dir.path}/p')..writeAsStringSync('photo'), poster: () async {
          asked++;
          return null;
        }),
      ]);
      await runCameraBackup(api(), phone, 'root', rules: anyNetwork);
      expect(asked, 0);
    });
  });

  group('the list of what was sent', () {
    late List<SentFile> list;
    Future<void> run(Phone phone) async {
      lockFile = () async => File('${dir.path}/backup.lock');
      await BackupMonitor.runHere(api(), phone, 'root');
      final p = await SharedPreferences.getInstance();
      list = [for (final s in p.getStringList('camera-recent') ?? <String>[]) SentFile.fromJson(jsonDecode(s))];
    }

    setUp(() {
      Notify.off = true;
      SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true});
    });

    test('names the photo, so that its picture can be shown', () async {
      await run(FakePhone([item('a')]));
      expect((list.single.id, list.single.failed), ('a', false));
    });

    test('a file that cannot be read is listed once, however often it is tried', () async {
      MediaItem broken() => MediaItem('b', 'b.jpg', () async => null);
      final phone = FakePhone([broken()]);
      await run(phone);
      await run(phone);
      expect(list.length, 1);
      expect((list.single.name, list.single.failed), ('b.jpg', true));
    });

    test('a file that arrives after all leaves the failures', () async {
      final phone = FakePhone([MediaItem('b', 'b.jpg', () async => null)]);
      await run(phone);
      phone.items = [MediaItem('b', 'b.jpg', () async => File('${dir.path}/b')..writeAsStringSync('now'))];
      await run(phone);
      expect(list.length, 1);
      expect((list.single.name, list.single.failed), ('b.jpg', false));
    });
  });

  group('only one run at a time', () {
    late Directory dir;
    setUp(() => dir = Directory.systemTemp.createTempSync('lock'));
    tearDown(() => dir.deleteSync(recursive: true));
    File file() => File('${dir.path}/backup.lock');

    test('a second run is turned away until the first is over', () {
      final first = RunLock(file()), second = RunLock(file());
      expect(first.take(), true);
      expect(second.take(), false);
      first.release();
      expect(second.take(), true);
    });

    test('a run that died does not block the next one for good', () {
      expect(RunLock(file()).take(), true);
      file().setLastModifiedSync(DateTime.now().subtract(const Duration(minutes: 6)));
      expect(RunLock(file()).take(), true);
    });

    test('with a run going the other is told so, and does not count as done', () async {
      lockFile = () async => file();
      RunLock(file()).take();
      final res = await BackupMonitor.runHere(api(), FakePhone([item('a')]), 'root');
      expect(res.elsewhere, true);
    });

    test('a stop from the app reaches a run in another isolate, through a file', () async {
      Notify.off = true;
      SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true, uploadWidthKey: 2});
      lockFile = () async => file();
      // Three go at once by default: those in hand finish, nothing new starts.
      final phone = FakePhone([for (final n in 'abcdef'.split('')) item(n)]);
      final stop = File('${file().path}.stop');
      var first = true;
      final sent = await BackupMonitor.runHere(api(), phone, 'root', onLive: (l) {
        if (l.sent == 1 && first) {
          first = false;
          stop.createSync();
        }
      });
      expect(sent.sent, lessThan(6));
      expect(sent.stopped, 'paused');
      expect(stop.existsSync(), false, reason: 'the next run must not stop at once');
    });

    test('Back up now while another run goes stops it and is remembered until its own run begins (K1601)', () async {
      Notify.off = true;
      SharedPreferences.setMockInitialValues({'camera-enabled': true});
      lockFile = () async => file();
      final stop = File('${file().path}.stop');
      if (stop.existsSync()) stop.deleteSync();
      final m = BackupMonitor();
      // Another run says it is looking: Android's background task, through the file it writes.
      final p = await SharedPreferences.getInstance();
      await p.setString('camera-live', jsonEncode(LiveBackup(looking: true, at: DateTime.now().millisecondsSinceEpoch)));
      await m.run(api(), 'root', allFolders: true, phone: FakePhone([]));
      expect(stop.existsSync(), true, reason: 'what goes on is told to stop at once, not waited for');
      expect(await BackupMonitor.askedBefore(), true, reason: 'remembered, should the app be left meanwhile');
      m.unwatch();
      stop.deleteSync();
    });

    test('a slow run that is still going keeps it', () {
      final first = RunLock(file());
      first.take();
      file().setLastModifiedSync(DateTime.now().subtract(const Duration(minutes: 6)));
      first.touch();
      expect(RunLock(file()).take(), false);
    });

    test('with a run going, another does not look at the phone at all', () async {
      lockFile = () async => file();
      RunLock(file()).take();
      final phone = FakePhone([item('a'), item('b')]);
      final result = await BackupMonitor.runHere(Api('https://k', token: 't', client: MockClient((_) async => fail('no request expected'))), phone, 'root');
      expect(result.sent, 0);
      expect(file().existsSync(), true, reason: 'the lock is the other run\'s');
    });
  });

  group('when a backup is due', () {
    final monday9 = DateTime(2026, 11, 2, 9, 0); // a Monday

    test('every few hours', () {
      const t = BackupTiming(mode: 'hours', hours: 6);
      expect(t.due(monday9, null), true);
      expect(t.due(monday9, monday9.subtract(const Duration(hours: 5))), false);
      expect(t.due(monday9, monday9.subtract(const Duration(hours: 6))), true);
    });

    test('on chosen days at a time, once a day', () {
      const t = BackupTiming(mode: 'days', days: {1, 3}, minute: 8 * 60 + 30);
      expect(t.due(DateTime(2026, 11, 2, 8, 0), null), false); // too early
      expect(t.due(monday9, null), true);
      expect(t.due(monday9, DateTime(2026, 11, 2, 8, 45)), false); // has run today
      expect(t.due(monday9, DateTime(2026, 11, 1, 23, 0)), true);
      expect(t.due(DateTime(2026, 11, 3, 9, 0), null), false); // a Tuesday
      expect(t.due(DateTime(2026, 11, 4, 9, 0), monday9), true); // the Wednesday
    });

    test('an interval of one\'s own, in minutes, is kept and kept to', () {
      final monday9 = DateTime(2026, 11, 9, 9);
      const t = BackupTiming(hours: 1, every: 45);
      expect((t.minutes, t.due(monday9, monday9.subtract(const Duration(minutes: 30))), t.due(monday9, monday9.subtract(const Duration(minutes: 45)))), (45, false, true));
      expect(t.next(monday9, monday9), monday9.add(const Duration(minutes: 45)));
      final back = BackupTiming.fromJson(jsonDecode(jsonEncode(t)));
      expect((back.minutes, back.every), (45, 45));
      expect(BackupTiming.fromJson(jsonDecode(jsonEncode(const BackupTiming(hours: 12)))).minutes, 12 * 60);
    });

    test('a schedule survives being stored, and an old folder gets the default', () {
      const timing = BackupTiming(mode: 'days', hours: 6, days: {2, 5}, minute: 615);
      final back = BackupTiming.fromJson(jsonDecode(jsonEncode(timing.toJson())));
      expect((back.mode, back.hours, back.minute), ('days', 6, 615));
      expect(back.days, {2, 5});
      final old = WatchedFolder.fromJson({'uri': 'u', 'name': 'Signal'});
      expect((old.timing.mode, old.timing.hours, old.wifiOnly, old.lastRun), ('hours', 24, true, null));
      final at = DateTime(2026, 11, 2, 9);
      final saved = WatchedFolder.fromJson(jsonDecode(jsonEncode(WatchedFolder('u', 'S', timing: timing, wifiOnly: false, lastRun: at).toJson())));
      expect((saved.wifiOnly, saved.lastRun, saved.timing.minute), (false, at, 615));
    });

    test('a folder is due by its own schedule', () {
      final f = WatchedFolder('u', 'Signal', timing: const BackupTiming(hours: 6), lastRun: monday9);
      expect(f.due(monday9.add(const Duration(hours: 5))), false);
      expect(f.due(monday9.add(const Duration(hours: 6))), true);
    });
  });
}


/// Albums that say which were read, for Stop while looking (K1601).
class _Albums extends FakePhone {
  _Albums(Map<String, List<MediaItem>> albums, this.read, {this.onRead}) : super(const []) {
    shelves = albums;
  }
  final List<String> read;
  final void Function()? onRead;
  @override
  Future<List<Album>> albums() async => [
        for (final e in shelves.entries)
          Album(e.key, e.key, () async {
            read.add(e.key);
            onRead?.call();
            return e.value;
          }, count: e.value.length),
      ];
}

class _Unlistable extends FakePhone {
  _Unlistable(Map<String, List<MediaItem>> albums, this.broken) : super(const []) {
    shelves = albums;
  }
  final String broken;
  @override
  Future<List<Album>> albums() async => [
        for (final e in shelves.entries)
          Album(e.key, e.key, () async {
            if (e.key == broken) throw Exception('near "LIMIT": syntax error (code 1 SQLITE_ERROR)\nat android.database...');
            return e.value;
          }, count: e.value.length),
      ];
}
