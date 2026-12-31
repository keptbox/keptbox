import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/going_up.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/share_in.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/pool.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/session.dart' show forgetMe, rememberMe;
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
  late Set<String> serverHas; // the bytes in the account, by the sum the tests use: the text itself
  late Set<int>? lengths; // the lengths it says it has; null: those of serverHas. {} with [oldServer]: it has no such question
  var oldServer = false;
  late List<Map<String, dynamic>> verifies; // what it was asked about bytes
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
    serverHas = {};
    lengths = null;
    oldServer = false;
    verifies = [];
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
        if (path.endsWith('/files/sizes')) {
          if (oldServer) return http.Response(jsonEncode({'error': {'code': 'not_found', 'message': 'no'}}), 404);
          final has = lengths ?? {for (final t in serverHas) t.length};
          return http.Response(jsonEncode({'sizes': [for (final s in jsonDecode(r.body)['sizes'] as List) if (has.contains(s)) s]}), 200);
        }
        if (path.endsWith('/files/verify')) {
          verifies.add(jsonDecode(r.body) as Map<String, dynamic>);
          final items = (jsonDecode(r.body)['items'] as List).cast<Map<String, dynamic>>();
          return http.Response(jsonEncode({'items': [for (final i in items) if (serverHas.contains(i['sha256'])) {...i, 'id': 'x'}]}), 200);
        }
        if (r.method == 'POST') {
          if (creates >= offlineAfter) throw http.ClientException('down'); // begun, not done: several go at once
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
    serverHas = {'photo a', 'second'};
    final phone = FakePhone([a, b, item('c')]);
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: (f) async => f.readAsStringSync());
    expect(uploaded, ['c.jpg']);
    expect(res.sent, 1);
    expect(phone.marked, {'a', 'b', 'c'});
  });

  // The owner, 2026-12-22: a library brought in from another program stood in other folders, under other names, and
  // "back up all albums" sent all of it once more.
  group('what the server has already', () {
    Future<String> text(File f) async => f.readAsStringSync();

    test('is not sent again, whatever its name and folder', () async {
      serverHas = {'photo a'};
      final there = <(int, String, String)>[];
      final phone = FakePhone([item('a', name: 'IMG_1.jpg'), item('b', body: 'another one')])..lengths = {'a': 7, 'b': 11};
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text, onThere: (size, id, node) => there.add((size, id, node)));
      expect(uploaded, ['b.jpg']);
      expect((res.sent, res.already, res.failed), (1, 1, 0));
      expect(there, [(7, 'a', 'x')]);
      expect(phone.marked, {'a', 'b'});
      expect(verifies.single['backup'], true);
      expect(verifies.single.containsKey('known'), false);
    });

    test('a length the server has none of is sent without reading the photo first', () async {
      final read = <String>[];
      final phone = FakePhone([item('a'), item('b', body: 'another one')])..lengths = {'a': 7, 'b': 11};
      await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: (f) async {
        read.add(f.path);
        return text(f);
      });
      expect(uploaded, ['a.jpg', 'b.jpg']);
      expect(read, isEmpty);
      expect(verifies, isEmpty);
    });

    // On the emulator, 2026-12-22: 3,500 pictures the server had elsewhere were all looked at again by every run. Their
    // album had no folder there, and that was taken for a deleted one.
    test('an album that was all there already is not looked at again by the next run', () async {
      cameraDeleted = true; // there is no such folder
      serverHas = {'photo a', 'photo b'};
      final phone = FakePhone([item('a'), item('b')])..lengths = {'a': 7, 'b': 7};
      expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text)).already, 2);
      verifies.clear();
      Map<String, String>? places;
      final again = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text, albumsToo: (_, p) async => places = p);
      expect((again.sent, again.already), (0, 0));
      expect(verifies, isEmpty);
      expect(phone.marked, {'a', 'b'});
      expect(places, isEmpty, reason: 'the albums are given folders that are there, no others');
      // One more photo makes the folder; once that is deleted there, all of it is looked at again as before.
      cameraDeleted = false;
      phone.shelves['camera']!.add(item('c', body: 'new one'));
      expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text)).sent, 1);
      expect(phone.places, {cameraFolder: 'cam'});
      serverHas.add('photo d');
      phone.shelves['camera']!.add(item('d'));
      expect((await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text)).already, 1);
      expect(phone.places, {cameraFolder: 'cam'}, reason: 'one that is elsewhere does not make the folder unknown');
      cameraDeleted = true;
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
      expect((res.sent, res.already), (1, 3));
    });

    test('nothing new makes no folder on the server', () async {
      cameraDeleted = true;
      serverHas = {'photo a'};
      final phone = FakePhone([item('a')])..lengths = {'a': 7};
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
      expect((res.sent, res.already), (0, 1));
      expect(phone.places.values.where((id) => id.isNotEmpty), isEmpty);
    });

    test('a server that does not know the question of lengths is asked about the bytes it knows', () async {
      oldServer = true;
      serverHas = {'photo a'};
      final phone = FakePhone([item('a'), item('b', body: 'another one')])..lengths = {'a': 7, 'b': 11};
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: text);
      expect(uploaded, ['b.jpg']);
      expect(res.already, 1);
      expect(verifies.every((v) => v['known'] == true && !v.containsKey('backup')), true);
    });

    test('the same photo kept twice on the phone goes once, also when both are in hand together', () async {
      final phone = FakePhone([item('a', body: 'twin'), item('b', body: 'twin'), item('c', body: 'like')])..lengths = {'a': 4, 'b': 4, 'c': 4};
      lengths = {};
      final summed = <String>[];
      final sending = api();
      final res = await runCameraBackup(sending, phone, 'root', rules: anyNetwork, width: 3, onSent: (name, _, _, _) {
        if (name != 'c.jpg') serverHas = {'twin'};
      }, sum: (f) async {
        summed.add(f.path);
        return text(f);
      });
      expect(summed.toSet().length, summed.length, reason: 'each is read once, however many share its length');
      expect(uploaded, hasLength(2), reason: 'one of the two, whichever was opened first, and the other one');
      expect(uploaded, contains('c.jpg'));
      expect((res.sent, res.already), (2, 1));
      expect(phone.marked, {'a', 'b', 'c'});
    });

    // WhatsApp keeps one sticker hundreds of times. Each waited for all those before it to be written down as well, one
    // after the other: 5 a second on the emulator, with the phone and the server both idle.
    test('many copies of one photo are asked about once, and do not wait for one another to be written down', () async {
      final many = [for (var i = 0; i < 40; i++) 'k$i'];
      serverHas = {'sticker'};
      final phone = FakePhone([for (final k in many) item(k, body: 'sticker')])..lengths = {for (final k in many) k: 7};
      lengths = {7};
      final there = <(String, String)>[];
      var writing = 0, atOnce = 0;
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, width: 8, sum: text, onThere: (_, id, node) async {
        atOnce = max(atOnce, ++writing);
        await Future<void>.delayed(const Duration(milliseconds: 5));
        writing--;
        there.add((id, node));
      });
      expect((res.sent, res.already), (0, 40));
      expect(there.map((t) => t.$1).toSet(), many.toSet());
      expect(there.map((t) => t.$2).toSet(), hasLength(1));
      expect(atOnce, greaterThan(4));
      expect(verifies.length, lessThan(12), reason: 'the first of those in hand asks for the others');
    });

    test('the first of two copies could not be sent: the second goes', () async {
      final phone = FakePhone([item('a', body: 'twin'), item('b', body: 'twin')])..lengths = {'a': 4, 'b': 4};
      lengths = {};
      String? first; // either may be: they are opened together
      final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, width: 2, sum: text, skip: (key) => key == (first ??= key));
      final other = first!.startsWith('a@') ? 'b' : 'a';
      expect(uploaded, ['$other.jpg']);
      expect((res.sent, res.already), (1, 0));
      expect(phone.marked, {other});
    });
  });

  // A photo taken in the app goes up by hand and lies in the gallery as well (the owner, 2026-12-25): the backup finds
  // it there, and it must not go twice.
  group('what goes by hand at the same time', () {
    final by = <int>[];
    Future<BackupResult> run(FakePhone phone) => runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: (f) async => f.readAsStringSync(), byHand: () async => {...by});
    setUp(by.clear);

    test('is left for the next run, which looks at it again; the others go', () async {
      final phone = FakePhone([item('shot', body: 'taken in the app'), item('b')])..lengths = {'shot': 16, 'b': 7};
      by.add('taken in the app'.length);
      final r = await run(phone);
      expect(uploaded, ['b.jpg']);
      expect(r.missed, {'camera': {'shot'}});
      expect((r.sent, r.failed, r.left, r.stopped), (1, 0, 0, null));
      expect(phone.marked, {'b'});

      by.clear();
      serverHas.add('taken in the app'); // it has arrived
      final next = await run(phone);
      expect((next.sent, next.already), (0, 1));
      expect(uploaded, ['b.jpg']);
      expect(phone.marked, {'b', 'shot'});
    });

    test('taken back by the person, it goes with the backup', () async {
      final phone = FakePhone([item('shot', body: 'taken in the app')])..lengths = {'shot': 16};
      by.add('taken in the app'.length);
      await run(phone);
      by.clear();
      expect((await run(phone)).sent, 1);
      expect(uploaded, ['shot.jpg']);
    });

    test('that arrives while the run goes on is found, though the server had none of its length before', () async {
      final phone = FakePhone([item('shot', body: 'taken in the app')])..lengths = {'shot': 16};
      var asked = 0;
      final r = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: (f) async => f.readAsStringSync(), byHand: () async {
        if (asked++ == 0) return {'taken in the app'.length}; // on its way as the run begins, and there right after
        serverHas.add('taken in the app');
        return {};
      });
      expect((r.sent, r.already), (0, 1));
      expect(uploaded, isEmpty);
    });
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

  test('a different photo with the same name and size is sent, not counted as sent (lessons-mobile 1)', () async {
    inFolder = [
      {'id': '1', 'name': 'IMG_0001.jpg', 'kind': 'file', 'size': 5},
    ];
    serverHas = {'first'};
    final phone = FakePhone([item('a', name: 'IMG_0001.jpg', body: 'other')]); // five bytes, other bytes
    final res = await runCameraBackup(api(), phone, 'root', rules: anyNetwork, sum: (f) async => f.readAsStringSync());
    expect(res.sent, 1);
    expect(uploaded, ['IMG_0001.jpg']);
    expect(phone.marked, {'a'});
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
    expect(res.stopped, 'quota');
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

    test('two of one name sent together: the first replaces what was there, the other never the first', () async {
      final how = <String?>[];
      for (final both in [1, 2]) {
        await sendShared(api(), 'folder', [for (var i = 0; i < both; i++) SharedFile('content://$i', 'IMG_1.jpg')], open: bytes('x'), replace: {'IMG_1.jpg'});
        how.add(metadata['on_conflict']);
      }
      expect(how, ['replace', 'rename']);
    });

    test('one of a name to replace goes as a new version, and only that one', () async {
      await sendShared(api(), 'folder', [SharedFile('content://x', 'doc.pdf')], open: bytes('pdf'), replace: {'doc.pdf'});
      expect(metadata['on_conflict'], 'replace');
      expect(metadata['once'], isNull);
      await sendShared(api(), 'folder', [SharedFile('content://x', 'other.pdf')], open: bytes('pdf'), replace: {'doc.pdf'});
      expect(metadata['on_conflict'], 'rename');
      expect(metadata['once'], '1'); // cut off and sent again: there once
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

    // The server moved, or is reached another way: the files kept here were thrown away with all the rest.
    test('the same account at another address of its server is the same one', () async {
      await useAccount('http://192.168.1.5:8080|alice', root: 'r1');
      await rememberMe(Me('alice', 'r1'));
      await forgetMe(); // the token ended
      await useAccount('https://k|alice', root: 'r1');
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getStringList('camera-sent'), ['a', 'b']);
      await useAccount('https://other|alice', root: 'r2');
      expect(prefs.getStringList('camera-sent'), isNull, reason: 'one of the same name on another server is another');
    });

    test('signing out leaves nothing of the camera', () async {
      await useAccount('https://k|alice');
      await rememberMe(Me('alice', 'r1'));
      await forgetMe();
      await forgetPhone();
      final prefs = await SharedPreferences.getInstance();
      expect(prefs.getKeys(), {'other'});
    });

    // Another's shared folder would get this one's photos.
    test('and nothing of where the albums and folders went, or of how the last run stood', () async {
      await RealPhone().saveAlbumDestinations({'c': 'shared:x:Family'});
      final prefs = await SharedPreferences.getInstance();
      for (final key in ['folder-places', 'backup-stopped-at', 'backup-going-asked', 'backup-folders-asked', 'backup-button-asked', 'backup-charging-only']) {
        await prefs.setString(key, '1');
      }
      await prefs.setInt('backup-data-limit', 5);
      GoingUp.instance.asked(['a1']);
      await forgetPhone();
      expect(prefs.getKeys(), {'other', 'backup-data-limit'}, reason: 'how much mobile data may be used is of the phone, not of the account');
      expect(await RealPhone().albumDestinations(), isEmpty);
      expect(GoingUp.instance.waits('a1'), false);
    });
  });

  test('a run says how it goes, file by file', () async {
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (nothingThere(r.url) case final said?) return http.Response(said, 200);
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
      if (nothingThere(r.url) case final said?) return http.Response(said, 200);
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
      if (nothingThere(r.url) case final said?) return http.Response(said, 200);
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

    test('the first new run keeps old camera receipts before the log rotates', () async {
      final prefs = await SharedPreferences.getInstance();
      await prefs.setStringList(cameraRecentKey, [
        jsonEncode(SentFile('local.jpg', 10, 3, id: 'asset', node: 'photo')),
        jsonEncode(SentFile('', 10, 2, id: 'private', node: 'vault-file', vault: 'locked')),
        jsonEncode(SentFile('failed.jpg', 10, 1, id: 'failed', node: 'missing', failed: true)),
      ]);
      await run(FakePhone([]));
      expect(prefs.getStringList(cameraOldReceiptsKey), [jsonEncode(['photo', 'asset', 10])]);
      await prefs.remove(cameraRecentKey);
      await run(FakePhone([]));
      expect(prefs.getStringList(cameraOldReceiptsKey), [jsonEncode(['photo', 'asset', 10])]);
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
  // Upload, from the viewer, of one phone photo that is not backed up (2026-12-20): the backup's own run, so
  // the same checks, receipt and one-at-a-time lock, kept to that one photo.
  group('sending one photo by hand', () {
    late PhoneCopies before;
    late Future<File> Function() lockBefore;
    setUp(() {
      before = PhoneCopies.instance;
      PhoneCopies.instance = PhoneCopies()..place = (() async => dir);
      lockBefore = lockFile;
      lockFile = () async => File('${dir.path}/backup.lock'); // its own, with no run in it
    });
    tearDown(() {
      GoingUp.instance.forget(['a', 'b', 'c']);
      handLooks = const Duration(seconds: 2);
      PhoneCopies.instance = before;
      lockFile = lockBefore;
    });

    test('only the photo asked for goes, it leaves a receipt, and what was sent before stays sent', () async {
      final phone = FakePhone([item('a'), item('b'), item('c')])..marked = {'old'};
      phone.shelves['WhatsApp'] = [item('w')];
      expect(await sendByHand(api(), 'root', [(asset: 'b', album: 'camera')], phone: phone), isNull);
      expect(uploaded, ['b.jpg'], reason: 'not a, c or the WhatsApp one');
      expect(phone.marked, {'old', 'b'}, reason: 'the phone\'s list of what went is added to, never cut down to this one');
      expect((await PhoneCopies.instance.receipts({}))['n'], (asset: 'b', size: 'photo b'.length));
      expect(RunLock(await lockFile()).take(), true, reason: 'the lock is let go afterwards');
    });

    test('one the server has already is not sent, and is joined to the copy there', () async {
      serverHas = {'photo b'};
      final phone = FakePhone([item('b')])..lengths = {'b': 7};
      expect(await sendByHand(api(), 'root', [(asset: 'b', album: 'camera')], phone: phone, sum: (f) async => f.readAsStringSync()), isNull);
      expect(uploaded, isEmpty);
      expect((await PhoneCopies.instance.receipts({}))['x'], (asset: 'b', size: 7));
      expect(await PhoneCopies.instance.knownAsset('x'), 'b');
    });

    Future<String?> send(List<String> ids, FakePhone phone) => sendByHand(api(), 'root', [for (final id in ids) (asset: id, album: 'camera')], phone: phone);

    test('while a backup runs it waits for its turn, says so, and goes when that is over', () async {
      handLooks = const Duration(milliseconds: 10);
      final running = RunLock(await lockFile())..take();
      final phone = FakePhone([item('a')]);
      final how = send(['a'], phone);
      await Future<void>.delayed(const Duration(milliseconds: 80));
      expect(uploaded, isEmpty);
      expect((Transfers.instance.items.single.turn, GoingUp.instance.waits('a')), (true, true));
      running.release();
      expect(await how, isNull);
      expect(uploaded, ['a.jpg']);
      expect(Transfers.instance.items, isEmpty);
    });

    test('cancelled while it waits, nothing goes', () async {
      handLooks = const Duration(milliseconds: 10);
      final running = RunLock(await lockFile())..take();
      final phone = FakePhone([item('a')]);
      final how = send(['a'], phone);
      await Future<void>.delayed(const Duration(milliseconds: 40));
      Transfers.instance.cancel(Transfers.instance.items.single);
      expect(await how, 'Stopped');
      expect(uploaded, isEmpty);
      expect(phone.marked, isEmpty);
      expect(GoingUp.instance.waits('a'), false);
      expect(running.mine, true, reason: 'the lock of the other run is not touched');
      running.release();
    });

    test('many go in one, each is said as through, and all of it as one transfer', () async {
      final ids = [for (var i = 0; i < 30; i++) 'p$i'], phone = FakePhone([for (final id in ids) item(id), item('other')]);
      final seen = <String>{}, parts = <String>{};
      void look() {
        seen.addAll([for (final x in Transfers.instance.items) x.name]);
        parts.addAll([for (final id in ids) if (GoingUp.instance.part(id) != null) id]);
      }

      GoingUp.instance.addListener(look);
      addTearDown(() => GoingUp.instance.removeListener(look));
      expect(await send(ids, phone), isNull);
      expect(uploaded.toSet(), {for (final id in ids) '$id.jpg'});
      expect(seen, {'30 photos and videos'});
      expect(parts, isNotEmpty);
      expect(ids.every(GoingUp.instance.isThrough), true);
      GoingUp.instance.forget(ids);
      expect(ids.any(GoingUp.instance.isThrough), false);
    });

    test('one that went before and is asked for again goes again, and the list of what went loses none', () async {
      final phone = FakePhone([item('a')])..marked = {'a', 'old'};
      expect(await send(['a'], phone), isNull);
      expect(uploaded, ['a.jpg']);
      expect(phone.marked, {'a', 'old'});
      phone.marked = {'a', 'b', 'old'};
      expect(await send(['a', 'b'], phone), isNotNull, reason: 'b is not on the phone now');
      expect(phone.marked, {'a', 'b', 'old'});
    });

    test('a server that goes away in the middle: it waits, and goes on with those left', () async {
      final before = untilOnline, phone = FakePhone([item('a'), item('b'), item('c')]);
      var waited = 0;
      untilOnline = ({stop, most = Duration.zero}) async {
        expect(Transfers.instance.items.single.waiting, true);
        waited++;
        offlineAfter = 1 << 30;
      };
      addTearDown(() => untilOnline = before);
      offlineAfter = 1;
      expect(await send(['a', 'b', 'c'], phone), isNull);
      expect(waited, 1);
      expect([...uploaded]..sort(), ['a.jpg', 'b.jpg', 'c.jpg'], reason: 'none twice');
    });

    test('one that is not on the phone any more is not said to be backed up', () async {
      final phone = FakePhone([item('a')]);
      expect(await send(['a', 'gone'], phone), '1 could not be uploaded. Try again later.');
      expect(uploaded, ['a.jpg']);
      expect((GoingUp.instance.isThrough('a'), GoingUp.instance.isThrough('gone'), GoingUp.instance.waits('gone')), (true, false, false));
    });

    test('a refused upload is said, not shown as backed up', () async {
      refuse = http.Response(jsonEncode({'error': {'code': 'internal', 'message': 'no'}}), 500);
      final phone = FakePhone([item('a')]);
      expect(await sendByHand(api(), 'root', [(asset: 'a', album: 'camera')], phone: phone), 'Could not upload it. Try again later.');
      expect(uploaded, isEmpty);
      expect(await PhoneCopies.instance.receipts({}), isEmpty);
    });

    test('without permission to read photos it says that', () async {
      final phone = FakePhone([item('a')])..permission = false;
      expect(await sendByHand(api(), 'root', [(asset: 'a', album: 'camera')], phone: phone), 'Cannot read photos on this phone');
      expect(uploaded, isEmpty);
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
