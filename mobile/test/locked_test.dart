import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:cryptography/dart.dart' show DartSha256;
import 'package:flutter/material.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/audio.dart';
import 'package:just_audio/just_audio.dart' show LoopMode;
import 'package:keptbox/backup_monitor.dart' show BackupMonitor, LiveBackup, SentFile, lockFile;
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/local_copy.dart';
import 'package:keptbox/locked.dart';
import 'package:keptbox/locked_phone.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/photo_layout.dart';
import 'package:keptbox/phone.dart' show RealPhone;
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/phone_question.dart';
import 'package:keptbox/phone_delete.dart';
import 'package:keptbox/phone_media.dart';
import 'package:keptbox/pictures.dart';
import 'package:keptbox/run_lock.dart';
import 'package:keptbox/screens/gallery.dart';
import 'package:keptbox/screens/locked.dart';
import 'package:keptbox/screens/photos.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/screens/viewer.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

// The locked folder on the phone (ADR 0064).

String sumOf(List<int> bytes) => [for (final b in const DartSha256().hashSync(bytes).bytes) b.toRadixString(16).padLeft(2, '0')].join();

/// A server with a locked folder, as server/internal/api/locked.go has it, and what was asked of it in order.
class _Playing extends Music {
  bool on = true;
  @override
  bool get playing => on;
}

class Server {
  bool old = false, away = false, open = false;
  String? key;
  int keys = 0;
  Completer<void>? slow; // it takes its time to open
  void Function()? opening; // while the server opens it
  final log = <String>[];
  final outside = <String, List<int>>{}, inside = <String, List<int>>{}; // files by their id
  final refuse = <String>{}; // these cannot be locked
  final folderOf = <String, String>{}; // of an upload straight in
  bool rots = false; // what arrives is not what was sent
  int failUploads = 0;
  bool deafHeld = false;
  Completer<void>? holdUpload; // an upload on its way
  Completer<void>? holdLock; // a move on its way
  String uploadLength = '';
  final purgedElsewhere = <String>{};
  bool deafAfterLock = false; // the answer to a move does not arrive
  Map<String, String> meta = {};

  static Map<String, dynamic> json(String id, int size) => {'id': id, 'parent_id': 'root', 'name': '$id.jpg', 'kind': 'file', 'size': size, 'mime': id.startsWith('film') ? 'video/mp4' : 'image/jpeg', 'rev': 3, 'mtime': 1700000000000 + id.codeUnits.last};

  http.Response _say(Object? body, [int status = 200, Map<String, String> headers = const {}]) => http.Response(body == null ? '' : jsonEncode(body), status, headers: {'content-type': 'application/json', ...headers});
  http.Response _no(int status, String code) => _say({'error': {'code': code, 'message': code}}, status);

  late final api = Api('https://k', token: 't', client: MockClient(answer))..wait = (_) async {};

  Completer<void>? purgeWaits;
  bool purgeKeeps = false;

  Future<http.Response> answer(http.Request r) async {
    if (away) throw const SocketException('no route');
    final path = r.url.path.replaceFirst('/api/v1', '');
    log.add('${r.method} $path');
    Map<String, dynamic> body() => jsonDecode(r.body) as Map<String, dynamic>;
    if (path.startsWith('/locked') && old) return _no(404, 'not_found');
    if (path == '/files/compare') {
      expect(body()['known'], isNot(true), reason: 'a sum from earlier is no reason to delete for good');
      return _say({'items': [for (final i in body()['items'] as List) {'id': i['id'], 'state': switch (outside[i['id']]) { null => 'gone', final had => sumOf(had) == i['sha256'] && had.length == i['size'] ? 'same' : 'other' }}]});
    }
    if (path == '/files/verify') {
      final have = {for (final e in outside.entries) sumOf(e.value): e.key};
      expect(body()['known'], isNot(true), reason: 'a sum from earlier is no reason to delete for good');
      return _say({'items': [for (final i in body()['items'] as List) if (have[i['sha256']] case final id?) {...i as Map, 'id': id}]});
    }
    if (path == '/uploads') {
      if (failUploads > 0) {
        failUploads--;
        return _no(507, 'no_space');
      }
      meta = {for (final p in r.headers['Upload-Metadata']!.split(',')) p.split(' ').first: utf8.decode(base64.decode(p.split(' ').last))};
      uploadLength = r.headers['Upload-Length']!;
      return _say(null, 201, {'location': '/api/v1/uploads/u'});
    }
    if (path == '/uploads/u') {
      if (r.method == 'HEAD') return _say(null, 200, {'upload-offset': '0', 'upload-length': uploadLength});
      if (r.method == 'DELETE') return _say(null, 204);
      await holdUpload?.future;
      if (away) throw const SocketException('cut off');
      final id = 'up-${meta['filename']}';
      inside[id] = rots ? [...r.bodyBytes.skip(1), 0] : r.bodyBytes;
      return _say(null, 204, {'upload-offset': '${r.bodyBytes.length}', 'kept-node-id': id});
    }
    if (path.endsWith('/folders') || path.contains('/nodes/root')) return _say({'id': 'camera', 'name': 'Camera', 'kind': 'dir', 'rev': 1});
    final one = path.split('/');
    if (one.length == 3 && one[1] == 'nodes' && r.method == 'GET' && outside.containsKey(one[2])) return _say(node(one[2]).toJson());
    if (path.startsWith('/nodes/')) return _no(404, 'not_found');
    if (path == '/files' && r.url.queryParameters['type'] == 'images') return _say({'items': [for (final id in outside.keys) node(id).toJson()]});
    if (path == '/albums') return _say({'items': [{'id': 'al', 'name': 'Summer', 'owner': {'id': 'u', 'username': 'ada'}, 'mine': true, 'count': 2}]});
    if (path == '/albums/al/items') {
      return _say({'items': [
        for (final id in outside.keys) {...json(id, 1), 'mine': true},
        {...json('of-bob', 1), 'mine': false},
      ]});
    }
    if (path == '/me/photo-places' || !path.startsWith('/locked')) return _say({'items': []});
    if (path == '/locked') return _say({'open': open, 'has_key': key != null, 'idle_seconds': 600});
    if (path == '/locked/key' && r.method == 'DELETE') {
      key = null;
      return _say(null, 204);
    }
    if (path == '/locked/key') {
      if (body()['password'] != 'right') return _no(403, 'wrong_password');
      open = true;
      return _say({'key': key = 'key-${++keys}'});
    }
    if (path == '/locked/open') {
      await slow?.future;
      if (key == null || body()['key'] != key) return _no(403, 'bad_key');
      opening?.call();
      open = true;
      return _say({'open': true, 'has_key': true});
    }
    if (path == '/locked/close') {
      open = false;
      return _say(null, 204);
    }
    if (path == '/locked/items' && r.method == 'POST') {
      await holdLock?.future;
      final ids = (body()['ids'] as List).cast<String>(), went = [for (final id in ids) if (outside.containsKey(id) && !refuse.contains(id)) id];
      for (final id in went) {
        inside[id] = outside.remove(id)!;
      }
      if (deafAfterLock) throw const SocketException('cut off');
      return _say({'locked': went, 'refused': [for (final id in ids) if (!went.contains(id)) {'id': id, 'code': 'lock_on_disk', 'message': 'it is on a disk'}]});
    }
    if (path == '/locked/held' && deafHeld) throw const SocketException('cut off');
    if (path == '/locked/held') inside.removeWhere((id, _) => purgedElsewhere.contains(id));
    if (path == '/locked/held') return _say({'held': [for (final id in body()['ids'] as List) if (inside.containsKey(id)) id]});
    if (path.endsWith('/verify')) {
      final had = inside[path.split('/')[3]];
      return had == null ? _no(404, 'not_found') : _say({'same': sumOf(had) == body()['sha256'] && had.length == body()['size']});
    }
    if (!open) return _no(403, 'locked');
    if (path == '/locked/items') {
      final from = int.parse(r.url.queryParameters['offset']!), all = inside.entries.toList();
      return _say({'items': [for (final e in all.skip(from).take(2)) json(e.key, e.value.length)], 'total': all.length});
    }
    if (path == '/locked/restore' || path == '/locked/purge') {
      final ids = (body()['ids'] as List).cast<String>();
      if (path == '/locked/purge') await purgeWaits?.future;
      if (path == '/locked/purge' && purgeKeeps) return _say({'purged': <String>[], 'refused': [for (final id in ids) {'id': id, 'code': 'io', 'message': 'The disk said no'}]});
      for (final id in ids) {
        final had = inside.remove(id)!;
        if (path == '/locked/restore') outside[id] = had;
      }
      return _say({path == '/locked/restore' ? 'restored' : 'purged': ids, 'refused': []});
    }
    return _no(404, 'not_found');
  }

  Node node(String id) => Node.fromJson(json(id, outside[id]?.length ?? inside[id]!.length));
}

Future<List<LockedCopy>> here() => LockedPhone.instance.of('ada');

Future<Map<String, String>> marks() async => {for (final e in (await LockedAssets.all()).entries) e.key: e.value.node};

const channel = MethodChannel('keptbox/platform');

/// The phone's side of the lock: what LockedLock.kt does, without the keystore.
class Lock {
  bool screenLock = true;
  bool? passes = true; // null: it fails
  bool gone = false;
  Completer<void>? thinking; // the question stands until then
  int asked = 0;
  bool broken = false; // Android itself cannot say
  final secure = <Object?>[];
  Future<Object?> call(MethodCall c) async {
    switch (c.method) {
      case 'hasScreenLock':
        if (broken) throw PlatformException(code: 'error', message: 'java.lang.IllegalStateException');
        return screenLock;
      case 'secureScreen':
        secure.add(c.arguments);
      case 'askIdentity':
        asked++;
        return passes;
      case 'lockedSeal':
        asked++;
        if (passes == null) throw PlatformException(code: 'lock', message: 'failed');
        return passes! ? {'iv': Uint8List.fromList([1]), 'sealed': Uint8List.fromList([for (final b in c.arguments['key'] as Uint8List) b ^ 1])} : null;
      case 'lockedOpen':
        asked++;
        if (thinking case final t?) {
          await t.future;
          throw PlatformException(code: 'lock', message: 'overtaken');
        }
        if (!screenLock) throw PlatformException(code: 'lock', message: 'no screen lock');
        if (gone) throw PlatformException(code: 'lock', message: 'gone');
        if (passes == null) throw PlatformException(code: 'lock', message: 'failed');
        return passes! ? Uint8List.fromList([for (final b in c.arguments['sealed'] as Uint8List) b ^ 1]) : null;
    }
    return null;
  }
}

class _Told extends LockedMoves {
  final told = <String>{};
  @override
  void back(Set<String> ids) => told.addAll(ids);
}

final _picture = base64.decode('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==');

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Server server;
  late Lock lock;
  late Directory dir;
  final messengerOf = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  final pictures = thumbnailOf, onDisk = galleryOnDisk;

  setUp(() {
    server = Server();
    lock = Lock();
    dir = Directory.systemTemp.createTempSync('locked');
    SharedPreferences.setMockInitialValues({});
    messengerOf.setMockMethodCallHandler(channel, lock.call);
    messengerOf.setMockMethodCallHandler(const MethodChannel('dev.fluttercommunity.plus/connectivity'), (_) async => ['wifi']);
    LockedFolder.now = DateTime.now;
    LockedPhone.instance = LockedPhone()..place = () async => dir;
    LockedBackup.instance = LockedBackup();
    LockedBackup.said = null;
    thumbnailOf = (_, _, _) => MemoryImage(_picture);
    galleryOnDisk = (_, {required video}) async => true; // no phone here: its own test says when it is not
  });
  tearDown(() {
    messengerOf.setMockMethodCallHandler(channel, null);
    messengerOf.setMockMethodCallHandler(const MethodChannel('dev.fluttercommunity.plus/connectivity'), null);
    PhoneDelete.instance = PhoneDelete();
    LockedFolder.current = null;
    thumbnailOf = pictures;
    galleryOnDisk = onDisk;
    dir.deleteSync(recursive: true);
  });

  group('what is in it', () {
    test('is asked for by its own routes only', () async {
      server
        ..open = true
        ..inside.addAll({for (var i = 0; i < 5; i++) 'p$i': [i]});
      final seen = await server.api.lockedItems();
      expect([for (final n in seen) n.id], ['p0', 'p1', 'p2', 'p3', 'p4'], reason: 'every part of the list');
      expect(seen.every((n) => n.locked), isTrue);
      final n = seen.first;
      expect(server.api.contentUrl(n), 'https://k/api/v1/locked/items/p0/content?v=3');
      expect(server.api.thumbnailUrl(n, size: 768), 'https://k/api/v1/locked/items/p0/thumbnail?size=768&v=3');
      server.log.clear();
      await expectLater(server.api.photoDetails(n), throwsA(isA<ApiError>()));
      await expectLater(server.api.putThumbnail(n.id, [1], locked: n), throwsA(isA<ApiError>()));
      expect(server.log, ['GET /locked/items/p0/details', 'PUT /locked/items/p0/thumbnail']);
    });

    test('is looked for nowhere on the phone, and nothing of it is written there', () async {
      final file = File('${dir.path}/x.jpg')..writeAsBytesSync([1, 2, 3]);
      var searched = 0;
      PhoneCopies.instance = PhoneCopies()
        ..place = (() async => dir)
        ..find = ((_, _) async {
          searched++;
          return 'asset';
        })
        ..open = ((_) async => file);
      addTearDown(() => PhoneCopies.instance = PhoneCopies());
      await Offline.instance.load(Directory('${dir.path}/offline'));
      server.outside['p1'] = [1, 2, 3];
      final plain = server.node('p1'), locked = server.node('p1')..locked = true;
      Offline.instance.noteSaved([Offline.savedKey('p1.jpg', 3)]);
      addTearDown(() => Offline.instance.noteSaved([]));
      expect(await localCopy(plain), isNotNull);
      searched = 0;
      expect(await localCopy(locked), isNull);
      expect(await PhoneCopies.instance.fileOf(locked), isNull);
      expect(searched, 0);
      expect(Offline.instance.onPhone(locked), isFalse);
      expect(Offline.instance.isKept(locked), isFalse);
      final picture = pictures(server.api, locked, 768) as ServerPicture;
      expect(identical(picture.line, lockedLine), isTrue);
      expect(await lockedLine.find('thumb-p1-3-768'), isNull);
      await lockedLine.keep('thumb-p1-3-768', 'u', Uint8List(1));
      expect(await lockedLine.find('thumb-p1-3-768'), isNull);
      final before = lockedLine;
      forgetLockedPictures();
      expect(identical(before, lockedLine), isFalse);
    });

    test('is not named in the notification, which anyone sees', () {
      server.inside['film1'] = [1];
      final n = server.node('film1')..locked = true;
      final said = Music.said(n);
      expect('${said.title} ${said.album} ${said.id}', isNot(contains('film1')));
      expect(Music.said(server.node('film1')).title, 'film1');
      final music = Music()..queue = [n];
      expect(music.current, n);
      expect(music.shown, isNull);
    });

    test('its sound repeats or goes on as was chosen for films, and songs get their own way back', () async {
      final music = Music();
      await music.player.setLoopMode(LoopMode.all);
      await music.player.setShuffleModeEnabled(true);
      await music.asFilm(true, repeat: false);
      expect((music.player.loopMode, music.player.shuffleModeEnabled), (LoopMode.off, false), reason: 'one after another, in order, and then an end');
      await music.asFilm(true, repeat: true);
      expect(music.player.loopMode, LoopMode.one);
      await music.asFilm(false);
      expect((music.player.loopMode, music.player.shuffleModeEnabled), (LoopMode.all, true));
    });

    test('has choices of its own for leaving a film', () async {
      SharedPreferences.setMockInitialValues({'video-pip': true, 'video-away': true});
      await loadVideoChoices();
      expect((videoPip.value, videoAway.value, lockedPip.value, lockedAway.value), (true, true, true, true));
      SharedPreferences.setMockInitialValues({});
      await loadVideoChoices();
      expect((videoPip.value, videoAway.value, lockedPip.value, lockedAway.value), (false, false, true, true), reason: 'on in here from the start');
      await chooseVideo(lockedAway, false);
      await loadVideoChoices();
      expect((lockedPip.value, lockedAway.value), (true, false));
      lockedAway.value = true;
    });
  });

  group('the door', () {
    late LockedFolder folder;
    setUp(() => folder = LockedFolder(server.api, 'ada'));

    test('the password once, and then the phone\'s own lock', () async {
      await folder.look();
      expect(folder.door, LockedDoor.password);
      await folder.usePassword('wrong');
      expect((folder.door, folder.error), (LockedDoor.password, 'wrong_password'));
      expect(server.open, isFalse);
      await folder.usePassword('right');
      expect((folder.door, folder.error), (LockedDoor.open, null));
      expect((await SharedPreferences.getInstance()).getString('locked-key-ada'), isNot(contains(server.key!)), reason: 'only as the phone sealed it');
      folder.leave();
      await pumpEventQueue();
      expect(server.open, isFalse);

      lock.asked = 0;
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect((again.door, lock.asked), (LockedDoor.open, 1));
    });

    test('whoever does not pass the phone\'s question stays outside', () async {
      await folder.usePassword('right');
      folder.lock();
      await pumpEventQueue();
      server.log.clear();
      lock.passes = false;
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect(again.door, LockedDoor.shut);
      await again.unlock();
      expect(again.door, LockedDoor.shut);
      expect(server.log, isNot(contains('POST /locked/open')));
      lock.passes = true;
      await again.unlock();
      expect(again.door, LockedDoor.open);
    });

    test('a question that went away without an answer keeps nobody out: said, and asked once more', () async {
      await folder.usePassword('right');
      folder.lock();
      await pumpEventQueue();
      questionPatience = const Duration(milliseconds: 30);
      addTearDown(() => questionPatience = const Duration(seconds: 2));
      final binding = TestWidgetsFlutterBinding.instance, first = lock.thinking = Completer();
      final again = LockedFolder(server.api, 'ada');
      final looked = again.look();
      await pumpEventQueue();
      expect(again.working, isTrue);
      binding.handleAppLifecycleStateChanged(AppLifecycleState.inactive);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(again.working, isTrue, reason: 'it is on the screen');
      binding.handleAppLifecycleStateChanged(AppLifecycleState.resumed);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect((again.working, again.door, again.error), (false, LockedDoor.shut, 'The phone did not answer. Try again.'));
      lock.thinking = null;
      final opened = again.unlock();
      first.complete();
      await looked;
      await opened;
      expect((again.door, again.error, again.working), (LockedDoor.open, null, false));
      again.leave();
    });

    test('a phone with no lock of its own opens nothing', () async {
      lock.screenLock = false;
      await folder.look();
      expect(folder.door, LockedDoor.noScreenLock, reason: 'said before the password is typed');
      lock.screenLock = true;
      await folder.usePassword('right');
      folder.lock();
      await pumpEventQueue();
      lock.screenLock = false;
      await folder.unlock();
      expect(folder.door, LockedDoor.noScreenLock);
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect(again.door, LockedDoor.noScreenLock);
      await again.usePassword('right');
      expect(again.door, LockedDoor.noScreenLock);
      expect(server.open, isFalse);
    });

    test('a phone that cannot say whether it has a lock: said, with a way to try again, not a door that looks for ever', () async {
      lock.broken = true;
      await folder.look();
      expect((folder.door, folder.error, folder.working), (LockedDoor.away, 'Something went wrong', false));
      lock.broken = false;
      await folder.look();
      expect((folder.door, folder.error), (LockedDoor.password, null));
      lock.broken = true;
      await folder.usePassword('right');
      expect((folder.door, folder.error, folder.working), (LockedDoor.password, 'Something went wrong', false));
    });

    test('a key the phone or the server no longer takes: the password again', () async {
      await folder.usePassword('right');
      folder.lock();
      lock.gone = true;
      await folder.unlock();
      expect(folder.door, LockedDoor.password);
      lock.gone = false;
      await folder.usePassword('right');
      folder.lock();
      server.key = 'another';
      await folder.unlock();
      expect(folder.door, LockedDoor.password);
      expect(await folder.keys.has(), isFalse);
    });

    test('a key that was kept but cannot be read: the password again, not a page that waits for ever', () async {
      await folder.usePassword('right');
      folder.lock();
      await (await SharedPreferences.getInstance()).setString('locked-key-ada', '{"iv":');
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect(again.door, LockedDoor.password);
      await again.usePassword('right');
      expect(again.door, LockedDoor.open);
    });

    test('the person who does not let the phone keep the key opens it this once', () async {
      lock.passes = false;
      await folder.usePassword('right');
      expect(folder.door, LockedDoor.open);
      expect(server.key, isNull, reason: 'a key nobody has is not left on the server');
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect(again.door, LockedDoor.password);
    });

    test('an older server and one that does not answer are said', () async {
      server.old = true;
      await folder.look();
      expect(folder.door, LockedDoor.old);
      server
        ..old = false
        ..away = true;
      lock.screenLock = false;
      await folder.look();
      expect(folder.door, LockedDoor.noScreenLock);
    });

    test('a server slow to answer does not keep the door shut: this phone\'s own show first', () async {
      await folder.usePassword('right');
      folder.leave();
      await pumpEventQueue();
      server.slow = Completer();
      final again = LockedFolder(server.api, 'ada');
      LockedFolder.patience = const Duration(milliseconds: 30);
      addTearDown(() => LockedFolder.patience = const Duration(seconds: 2));
      await again.look();
      expect((again.door, again.offline, again.stale), (LockedDoor.open, true, false));
      server.slow!.complete();
      server.slow = null;
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect((again.offline, again.stale, server.open), (false, true, true), reason: 'read again, with the server\'s');
    });

    for (final gone in [true, false]) {
      test('slow, and ${gone ? 'left' : 'locked'} before the server answers: it is not left open there', () async {
        await folder.usePassword('right');
        folder.leave();
        await pumpEventQueue();
        server.slow = Completer();
        final again = LockedFolder(server.api, 'ada');
        LockedFolder.patience = const Duration(milliseconds: 30);
        addTearDown(() => LockedFolder.patience = const Duration(seconds: 2));
        await again.look();
        gone ? again.leave() : again.lock();
        await pumpEventQueue();
        server.slow!.complete();
        server.slow = null;
        await Future<void>.delayed(const Duration(milliseconds: 60));
        expect((server.open, again.stale), (false, false));
      });
    }

    test('slow, and then the server no longer takes the key: the password', () async {
      await folder.usePassword('right');
      folder.leave();
      await pumpEventQueue();
      server
        ..key = 'another'
        ..slow = Completer();
      final again = LockedFolder(server.api, 'ada');
      LockedFolder.patience = const Duration(milliseconds: 30);
      addTearDown(() => LockedFolder.patience = const Duration(seconds: 2));
      await again.look();
      expect(again.door, LockedDoor.open);
      server.slow!.complete();
      server.slow = null;
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect((again.door, await again.keys.has()), (LockedDoor.password, false));
    });

    test('the key no longer good and the server away: the phone\'s lock still opens what is on the phone', () async {
      await folder.usePassword('right');
      folder.leave();
      await pumpEventQueue();
      lock.gone = true;
      server.away = true;
      final again = LockedFolder(server.api, 'ada');
      await again.look();
      expect((again.door, again.offline), (LockedDoor.open, true));
    });

    test('without the server it opens for what is on this phone, behind the same lock, and joins the server later', () async {
      await folder.look();
      await folder.usePassword('right');
      folder.leave();
      server.away = true;
      folder = LockedFolder(server.api, 'ada');
      await folder.look();
      expect((folder.door, folder.offline, lock.asked), (LockedDoor.open, true, 2), reason: 'also with nothing of it here: photos of this phone go in all the same');
      folder.lock();
      lock.asked = 1;
      await LockedPhone.instance.put('ada', File('${dir.path}/f')..writeAsBytesSync([1]), name: 'f.jpg', mime: 'image/jpeg', mtime: 1, asset: '1', dest: 'Camera', video: false);
      lock.passes = false;
      await folder.look();
      expect((folder.door, lock.asked), (LockedDoor.shut, 2));
      lock.passes = true;
      await folder.unlock();
      expect((folder.door, folder.offline), (LockedDoor.open, true));
      expect(await folder.reach(), isFalse);
      server.away = false;
      expect((await folder.reach(), folder.offline, server.open), (true, false, true));
      expect(lock.asked, 3);

      // Never opened on this phone before: the phone's own lock asks, and only this account's are shown.
      server.away = true;
      final other = LockedFolder(server.api, 'bob');
      lock.passes = false;
      await other.look();
      expect(other.door, LockedDoor.shut);
      lock.passes = true;
      await other.unlock();
      expect((other.door, other.offline), (LockedDoor.open, true));
      // With the server back it wants the password, once, before it opens its own part.
      server.away = false;
      expect((await other.reach(), other.offline, server.open), (false, true, true), reason: 'its password comes first');
    });

    test('closes after a minute away, not before, and after a while of nothing', () async {
      var now = DateTime(2026, 12, 21, 12);
      LockedFolder.now = () => now;
      folder = LockedFolder(server.api, 'ada');
      await folder.usePassword('right');
      void away(Duration d) {
        folder.wentAway();
        now = now.add(d);
      }

      away(const Duration(seconds: 50));
      expect((folder.cameBack(), folder.door), (false, LockedDoor.open));
      away(const Duration(seconds: 61));
      folder.checkIdle();
      expect(folder.door, LockedDoor.open, reason: 'coming back decides that');
      expect((folder.cameBack(), folder.door), (true, LockedDoor.shut));
      await pumpEventQueue();
      expect(server.open, isFalse, reason: 'closed on the server too');

      var on = false;
      unawaited(folder.passed().then((_) => on = true));
      await pumpEventQueue();
      expect(on, isFalse);
      await folder.unlock();
      await pumpEventQueue();
      expect(on, isTrue);

      now = now.add(const Duration(minutes: 8));
      folder.touch();
      now = now.add(const Duration(minutes: 8));
      folder.checkIdle();
      expect(folder.door, LockedDoor.open);
      now = now.add(const Duration(minutes: 1));
      folder.checkIdle();
      expect(folder.door, LockedDoor.shut);
    });

    test('stays open on the server while a film of it plays, this phone\'s own copy or its sound with the app away', () async {
      var now = DateTime(2026, 12, 23, 23);
      LockedFolder.now = () => now;
      folder = LockedFolder(server.api, 'ada');
      await folder.usePassword('right');
      int asked() => server.log.where((l) => l == 'GET /locked/items').length;
      final before = asked();
      folder.plays();
      expect(asked(), before, reason: 'only just opened');
      for (var i = 0; i < 12; i++) {
        now = now.add(const Duration(minutes: 1));
        folder.plays();
        await pumpEventQueue();
      }
      expect(asked() - before, inInclusiveRange(2, 4), reason: 'sooner than the ten minutes, not at every tick');
      folder.checkIdle();
      expect(folder.door, LockedDoor.open);

      server.inside['film1'] = [1];
      final music = _Playing()..queue = [server.node('film1')..locked = true];
      Music.instance = music;
      addTearDown(() => Music.instance = Music());
      folder.wentAway();
      final then = asked();
      for (var i = 0; i < 12; i++) {
        now = now.add(const Duration(minutes: 1));
        folder.checkIdle();
        await pumpEventQueue();
      }
      expect(asked() - then, inInclusiveRange(2, 4));
      music.on = false;
      final paused = asked();
      now = now.add(const Duration(minutes: 9));
      folder.checkIdle();
      await pumpEventQueue();
      expect(asked(), paused, reason: 'nothing plays: the server closes it');
      expect(folder.cameBack(), isTrue, reason: 'back in the app the lock asks all the same');
    });

    test('left while it was opening, it does not stay open', () async {
      final opening = folder.usePassword('right');
      folder.leave();
      await opening;
      await pumpEventQueue();
      expect(server.open, isFalse);
      await folder.passed(); // nobody waits for ever

      final again = LockedFolder(server.api, 'ada'); // the same with the phone's key
      server.opening = again.leave;
      await again.look();
      await pumpEventQueue();
      expect((server.log.contains('POST /locked/open'), server.open), (true, false));
    });
  });

  group('putting in', () {
    late Map<String, List<int>> gallery; // the phone's files
    late bool allows; // what is answered to Android's question
    late List<String> order; // the server's requests and the phone's deletes, as they came

    PhonePhoto phonePhoto(String asset) => PhonePhoto(asset, '$asset.jpg', gallery[asset]?.length ?? 1, 1700000000000, 'image/jpeg', 'cam', 1, false);

    setUp(() {
      gallery = {};
      allows = true;
      order = server.log;
      PhoneDelete.instance = PhoneDelete()
        ..originals = ((nodes) async => {for (final n in nodes) if (gallery.containsKey('a-${n.id}')) n.id: 'a-${n.id}'})
        ..read = ((asset) async => gallery[asset] == null ? null : (sha256: sumOf(gallery[asset]!), size: gallery[asset]!.length))
        ..release = (() async {})
        ..remove = ((assets, toTrash) async {
          expect(toTrash, isFalse, reason: 'the gallery\'s trash shows them for a month');
          order.add('delete ${assets.join(',')}');
          if (!allows) return 0;
          assets.forEach(gallery.remove);
          return assets.length;
        });
      LockedAssets.versionOf = (_) async => '7';
      LockedMover.pathOf = (_) async => null;
      LockedMover.fileOf = (p) async => gallery[p.asset] == null ? null : (File('${dir.path}/${p.asset}')..writeAsBytesSync(gallery[p.asset]!));
    });

    test('what is in KeptBox is locked there with nothing sent, and only then leaves the gallery', () async {
      server.outside.addAll({'p1': [1, 1], 'p2': [2, 2]});
      gallery['a-p1'] = [1, 1];
      final r = await LockedMover(server.api, 'ada').run([server.node('p1'), server.node('p2')], []);
      expect([r.moved, r.kept, r.unsure, r.failed], [{'p1', 'p2'}, 0, 0, 0]);
      expect(order, ['POST /files/compare', 'POST /locked/items', 'POST /locked/held', 'delete a-p1']);
      expect(gallery, isEmpty);
      expect(await marks(), isEmpty, reason: 'nothing is left there to keep out of a backup, and Android may give its number to another');
    });

    test('a gallery file that is not the same bytes stays, and is said', () async {
      server.outside['p1'] = [1, 1];
      gallery['a-p1'] = [1, 9]; // edited on the phone since
      final r = await LockedMover(server.api, 'ada').run([server.node('p1')], []);
      expect([r.moved, r.unsure, r.kept], [{'p1'}, 1, 0]);
      expect(gallery, hasLength(1));
      expect(await marks(), isEmpty, reason: 'it is another photo, and is backed up as such');
    });

    test('what the server does not take stays in the gallery', () async {
      server.outside.addAll({'p1': [1, 1], 'p2': [2, 2]});
      server.refuse.add('p1');
      gallery.addAll({'a-p1': [1, 1], 'a-p2': [2, 2]});
      final r = await LockedMover(server.api, 'ada').run([server.node('p1'), server.node('p2')], []);
      expect(r.moved, {'p2'});
      expect(r.refused.single.id, 'p1');
      expect(gallery.keys, ['a-p1']);
      expect(await marks(), isEmpty, reason: 'it is backed up as before');
    });

    test('a photo of this phone alone goes into the app\'s own storage, nothing is sent, and only then it is deleted', () async {
      gallery['x'] = [7, 7, 7];
      LockedMover.pathOf = (_) async => 'DCIM/Camera/';
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect([r.sent, r.failed, r.kept, r.unsure], [{'phone:x'}, 0, 0, 0]);
      final c = (await here()).single;
      expect(await c.file.readAsBytes(), [7, 7, 7]);
      expect((c.name, c.mtime, c.path, c.dest, c.asset, c.wanted, c.node), ('x.jpg', 1700000000000, 'DCIM/Camera/', 'Camera', 'x', false, null));
      expect(order, ['delete x'], reason: 'no server is asked for anything');
      expect(gallery, isEmpty);
    });

    test('with folders by date it is to lie in those of its month, should it leave the locked folder', () async {
      gallery['x'] = [7, 7, 7];
      LockedMover.pathOf = (_) async => 'DCIM/Camera/';
      await saveLayout(const PhotoLayout(dates: DateFolders.month));
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((await here()).single.dest, 'Camera/2023/11');
    });

    test('and into the main folder of all albums, with its own album in it', () async {
      gallery['x'] = [7, 7, 7];
      LockedMover.pathOf = (_) async => 'DCIM/Camera/';
      await saveLayout(const PhotoLayout(main: 'Photos', dates: DateFolders.year, dateFirst: true));
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((await here()).single.dest, 'Photos/2023/Camera');
    });

    test('without the server it goes in all the same', () async {
      gallery['x'] = [7];
      server.away = true;
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((r.went, r.kept, r.failed, gallery.length, (await here()).length), (1, 0, 0, 0, 1));
    });

    test('what came with some of the server\'s goes from the gallery also when that cannot be asked at the end', () async {
      gallery.addAll({'x': [7], 'a-p1': [1]});
      server.outside['p1'] = [1];
      server.deafHeld = true;
      final r = await LockedMover(server.api, 'ada').run([server.node('p1')], [phonePhoto('x')]);
      expect((r.went, r.kept, r.unsure, gallery.keys.single), (2, 1, 0, 'a-p1'));
    });

    test('one whose copy is not the same is never deleted from the gallery', () async {
      gallery['x'] = [7, 7, 8];
      LockedMover.fileOf = (p) async => File('${dir.path}/other')..writeAsBytesSync([7, 7, 7]);
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((r.unsure, r.kept), (1, 0));
      expect(gallery, hasLength(1));
      expect(order.where((l) => l.startsWith('delete')), isEmpty);
      expect(await marks(), isEmpty, reason: 'backed up as any other');
    });

    test('with its copy gone from the phone before the gallery is asked, it stays there', () async {
      gallery['x'] = [7];
      final out = LockedMove();
      final LockedOff off = {};
      final mover = LockedMover(server.api, 'ada');
      await mover.put([], [phonePhoto('x')], out, off);
      (await here()).single.file.deleteSync();
      await mover.takeOff(off, out);
      expect((out.unsure, gallery.length, (await marks()).length), (1, 1, 0));
    });

    test('one that could not be copied is an ordinary photo again', () async {
      gallery.addAll({'x': [1], 'y': [2]});
      final fileOf = LockedMover.fileOf;
      LockedMover.fileOf = (p) async => p.asset == 'x' ? File('${dir.path}/not there') : fileOf(p);
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x'), phonePhoto('y')]);
      expect([r.sent, r.failed, r.why], [{'phone:y'}, 1, 'Cannot read photos on this phone']);
      expect(gallery.keys, ['x']);
      expect(await LockedMoves.keeps('x'), isFalse, reason: 'the backup has it again');
    });

    test('refused by the person in Android\'s question: said, kept from the backup, and not in there twice', () async {
      gallery['x'] = [7, 7, 7];
      allows = false;
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect([r.sent, r.kept], [{'phone:x'}, 1]);
      final c = (await here()).single;
      expect(await marks(), {'x': c.id});
      expect(await RealPhone().isLocked('x'), isTrue);
      expect(await LockedAssets.still(server.api), {'x': '7'});
      expect(server.log.where((l) => l.contains('/locked/')), isEmpty, reason: 'no server has to say it');

      allows = true;
      final again = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect([again.sent, again.kept, (await here()).single.id], [{'phone:x'}, 0, c.id]);

      // Deleted in there meanwhile, it goes in again: the gallery's would be the only one. The backup has it until then.
      gallery['x'] = [7, 7, 7];
      await LockedAssets.add({'x': c.id});
      await LockedPhone.instance.remove(c);
      expect(await LockedAssets.still(server.api), isEmpty);
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect(((await here()).single.id == c.id, gallery.length), (false, 0));

      // Edited since, it is another photo.
      gallery['x'] = [8];
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect({for (final c in await here()) c.size}, {3, 1});
    });

    // Up to Android 10 one that would not go is taken off the phone's list, and listed again under another number.
    test('one that stayed under another number is kept from the backup under that one', () async {
      gallery['x'] = [7, 7, 7];
      PhoneDelete.instance.remove = (assets, _) async {
        PhoneDelete.instance.renumbered.addAll({'x': '72'});
        return 0;
      };
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect(r.kept, 1);
      final c = (await here()).single;
      expect(await marks(), {'x': c.id, '72': c.id});
      expect(await LockedAssets.still(server.api), containsPair('72', '7'));
    });

    test('a copy that has rotted here meanwhile is no reason to delete the gallery\'s', () async {
      gallery['x'] = [7, 7];
      allows = false;
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      final c = (await here()).single;
      c.file.writeAsBytesSync([7, 8]);
      allows = true;
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect([for (final x in await here()) if (x.id != c.id) await x.file.readAsBytes()], [[7, 7]], reason: 'copied anew');
      expect(gallery, isEmpty);
    });

    test('one that KeptBox\'s locked folder has already is not kept here too', () async {
      gallery['x'] = [7];
      server.inside['up'] = [7];
      await LockedAssets.add({'x': 'up'});
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((r.went, r.kept, gallery.length, (await here()).length), (1, 0, 0, 0));
    });

    test('looked at once more at the very end: edited since, or deleted from another device, it stays', () async {
      server.outside.addAll({'p1': [1, 1], 'p2': [2, 2], 'p3': [3, 3]});
      gallery.addAll({'a-p1': [1, 1], 'a-p2': [2, 2], 'a-p3': [3, 3], 'x': [7]});
      final read = PhoneDelete.instance.read;
      final seen = <String>{};
      PhoneDelete.instance.read = (asset) {
        if (!seen.add(asset) && asset == 'a-p1') gallery[asset] = [1, 9]; // cropped while the others went
        return read(asset);
      };
      server.purgedElsewhere.add('p2');
      final r = await LockedMover(server.api, 'ada').run([for (final id in ['p1', 'p2', 'p3']) server.node(id)], [phonePhoto('x')]);
      expect(gallery, {'a-p1': [1, 9], 'a-p2': [2, 2]});
      expect([r.unsure, r.kept], [2, 0]);
      expect(await marks(), isEmpty, reason: 'the two are backed up as any other');
    });

    test('with the server away at the end nothing is deleted, and moved again it goes', () async {
      gallery['a-p1'] = [7];
      server.outside['p1'] = [7];
      server.deafHeld = true;
      final r = await LockedMover(server.api, 'ada').run([server.node('p1')], []);
      expect([r.moved, r.kept, gallery.length], [{'p1'}, 1, 1]);
      expect(await marks(), {'a-p1': 'p1'});
      server.deafHeld = false;
      expect((await LockedMover(server.api, 'ada').run([], [phonePhoto('a-p1')])).kept, 0);
      expect(gallery, isEmpty);
    });

    test('the lists for when there is no connection have it no more', () async {
      final offline = Offline.instance;
      await offline.load(Directory('${dir.path}/lists'));
      server.outside.addAll({'p1': [1], 'p2': [2]});
      await offline.saveListing('list-photos', [server.node('p1'), server.node('p2')]);
      await offline.saveListing('folder', [server.node('p2')]);
      await offline.saveAnswer('home', {'about': 'p1'});
      await LockedMover(server.api, 'ada').run([server.node('p1')], []);
      expect([for (final n in (await offline.listing('list-photos'))!) n.id], ['p2']);
      expect(await offline.listing('folder'), hasLength(1));
      expect(await offline.answer('home'), {'about': 'p1'}, reason: 'no list');
    });

    test('a backup that is sending it at this moment lets go of it first, and goes on with the rest', () async {
      gallery['x'] = [7];
      final other = RunLock(await lockFile())..take();
      final skip = File('${(await lockFile()).path}.skip');
      LiveFile going(String key) => LiveFile(key, key, 9);
      final monitor = BackupMonitor.instance
        ..holdForLook = true
        ..live = LiveBackup(files: [going('x@8'), going('other@1')]);
      void drops() {
        if (skip.existsSync()) monitor.live = LiveBackup(files: [going('other@1')]);
      }

      monitor.addListener(drops);
      addTearDown(() {
        other.release();
        monitor
          ..removeListener(drops)
          ..holdForLook = false
          ..live = null;
        if (skip.existsSync()) skip.deleteSync();
      });
      final r = await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect(skip.readAsLinesSync(), ['x@8']);
      expect((r.sent.single, gallery.length), ('phone:x', 0));
    });

    test('one that a backup had only just finished with: that copy goes in too', () async {
      gallery['x'] = [7];
      server.outside['plain'] = [7];
      SharedPreferences.setMockInitialValues({'camera-recent': [jsonEncode(SentFile('x.jpg', 1, 1, id: 'x', node: 'plain'))]});
      await LockedMover(server.api, 'ada').run([], [phonePhoto('x')]);
      expect((server.outside.length, server.inside.keys.single), (0, 'plain'));
      expect(gallery, isEmpty);
      expect((await here()).single.node, 'plain', reason: 'in the folder once, and the one here goes');
    });

    group('nobody waits for it', () {
      late LockedMoves moves;
      late Completer<LockedMove> said;
      final online = untilOnline, onScreen = LockedMoves.onScreen;

      setUp(() {
        moves = LockedMoves();
        said = Completer();
        LockedMoves.said = (r) => said.complete(r);
        LockedMoves.onScreen = () async {};
        Transfers.instance.items.clear();
      });
      // The phone's file is not to be had until then.
      Completer<void> holdCopy() {
        final hold = Completer<void>(), fileOf = LockedMover.fileOf;
        LockedMover.fileOf = (p) async {
          await hold.future;
          return fileOf(p);
        };
        return hold;
      }

      tearDown(() {
        untilOnline = online;
        LockedMoves.onScreen = onScreen;
        LockedMoves.said = null;
      });

      test('it is off the page at once and copied behind it, kept from every backup, and named nowhere', () async {
        gallery['x'] = [7, 7];
        final hold = holdCopy();
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        expect(moves.hides(phonePhoto('x')), isTrue);
        expect(await RealPhone().isLocked('x'), isTrue);
        final item = Transfers.instance.items.single;
        expect((item.name, item.running), ('Moving to the locked folder…', true));
        expect(gallery, hasLength(1), reason: 'not before it is whole in there');
        hold.complete();
        final r = await said.future;
        expect((r.went, r.kept, gallery.length), (1, 0, 0));
        expect((moves.isEmpty, await RealPhone().isLocked('x')), (true, false));
        expect(moves.hides(phonePhoto('x')), isTrue, reason: 'the page still has its old list: it was back for ten seconds, and broken (the owner, 2026-12-24)');
        expect(Transfers.instance.items, isEmpty);
      });

      test('gone in, it stays off the page until the lists were read again, or it is taken out', () async {
        gallery['a-p1'] = [5];
        server.outside.addAll({'p1': [5], 'p2': [6]});
        var now = DateTime(2026, 12, 24, 22);
        LockedFolder.now = () => now;
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], [], pairs: {'p1': 'a-p1'});
        await said.future;
        expect((moves.isEmpty, moves.hides(server.node('p1')), moves.hides(phonePhoto('a-p1')), moves.hides(server.node('p2'))), (true, true, true, false));
        expect(moves.hides(server.node('p1')..locked = true), isFalse, reason: 'in the locked folder it shows');
        moves.back({'p1'});
        expect(moves.hides(server.node('p1')), isFalse, reason: 'taken out again');
        gallery['y'] = [7];
        said = Completer();
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('y')]);
        await said.future;
        expect(moves.hides(phonePhoto('y')), isTrue);
        now = now.add(const Duration(minutes: 11));
        expect(moves.hides(phonePhoto('y')), isFalse, reason: 'by then the list says what is there');
      });

      test('refused by Android, the phone\'s copy of one that went in shows', () async {
        gallery['a-p1'] = [5];
        server.outside['p1'] = [5];
        allows = false;
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], [], pairs: {'p1': 'a-p1'});
        await said.future;
        expect((moves.hides(server.node('p1')), moves.hides(phonePhoto('a-p1')), gallery.length), (true, false, 1));
      });

      test('with the server out of reach the phone\'s own go in at once, and the server\'s wait and go on by themselves', () async {
        gallery.addAll({'x': [1], 'a-p1': [2]});
        server.outside['p1'] = [2];
        server.away = true;
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        expect((await said.future).went, 1);
        said = Completer();
        var waits = 0;
        untilOnline = ({stop, most = Duration.zero}) async {
          expect(Transfers.instance.items.single.waiting, isTrue);
          if (++waits == 2) server.away = false;
        };
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], [], pairs: {'p1': 'a-p1'});
        final r = await said.future;
        expect((r.went, r.failed, waits, server.inside.keys.single), (1, 0, 2, 'p1'));
      });

      test('with the app gone before Android was asked, it goes on when it is open again', () async {
        gallery.addAll({'x': [1], 'a-p1': [5]});
        server.outside['p1'] = [5];
        LockedMoves.onScreen = () => Completer<void>().future; // never seen again
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], [phonePhoto('x')], pairs: {'p1': 'a-p1'});
        // Real files are copied: on a busy computer that takes a while, and the test after this one then met its rest.
        for (var i = 0; i < 1000 && (server.inside.length, (await here()).length) != (1, 1); i++) {
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }
        await Future<void>.delayed(const Duration(milliseconds: 200)); // and nothing more after that
        expect((server.inside.length, (await here()).length, gallery.length, said.isCompleted), (1, 1, 2, false));
        server.log.clear();
        LockedMoves.onScreen = () async {};
        final mine = LockedMoves();
        await mine.goOn(server.api, 'root', 'ada');
        expect((mine.hides(phonePhoto('x')), mine.hides(server.node('p1')), mine.hides(phonePhoto('a-p1'))), (true, true, true));
        final r = await said.future;
        expect((r.went, r.kept, r.unsure, r.failed, gallery.length), (2, 0, 0, 0, 0));
        expect((server.log.where((l) => l.contains('/uploads')).length, (await here()).length), (0, 1), reason: 'in there once');
      });

      test('whoever signs in next does not go on with it, and their backups leave nothing out for it', () async {
        gallery['x'] = [7];
        LockedMoves.onScreen = () => Completer<void>().future;
        final hold = holdCopy();
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        final next = LockedMoves();
        await next.goOn(server.api, 'somebody else', 'ada');
        expect((next.isEmpty, await RealPhone().isLocked('x')), (true, false));
        await moves.end();
        hold.complete();
      });

      test('off the phone just before the app was gone: nothing is said to have failed', () async {
        SharedPreferences.setMockInitialValues({'locked-moving': jsonEncode([{'root': 'root', 'server': [], 'alone': [['gone', 'x.jpg', 1, 1, 'image/jpeg', 'cam', 1, false]], 'pairs': {}}])});
        await moves.goOn(server.api, 'root', 'ada');
        expect(await said.future.then((r) => (r.went, r.failed, r.why)), (0, 0, null));
        expect(moves.isEmpty, isTrue);
      });

      test('the answer lost just as the server took them: it goes on to the gallery', () async {
        gallery['a-p1'] = [5];
        server.outside['p1'] = [5];
        server.deafAfterLock = true;
        untilOnline = ({stop, most = Duration.zero}) async => server.deafAfterLock = false;
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], []);
        final r = await said.future;
        expect((r.moved.single, r.failed, r.refused.length, gallery.length), ('p1', 0, 0, 0));
      });

      test('cancelled in Transfers it is back on the page, in the gallery and in the backups', () async {
        gallery['x'] = [7];
        final hold = holdCopy();
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        await pumpEventQueue(times: 100);
        Transfers.instance.cancel(Transfers.instance.items.single);
        hold.complete();
        final r = await said.future;
        expect((r.failed, r.went, moves.hides(phonePhoto('x'))), (0, 0, false));
        expect((gallery.length, await RealPhone().isLocked('x'), (await here()).length), (1, false, 0));
      });

      test('with the app gone after it was copied, the next start does not copy it again', () async {
        gallery['x'] = [7];
        await LockedMover(server.api, 'ada').put([], [phonePhoto('x')], LockedMove(), {});
        await LockedAssets.drop(['x']); // gone before that was written down
        final c = (await here()).single;
        LockedPhone.instance = LockedPhone()..place = () async => dir;
        SharedPreferences.setMockInitialValues({'locked-moving': jsonEncode([{'root': 'root', 'server': [], 'alone': [['x', 'x.jpg', 1, 1, 'image/jpeg', 'cam', 1, false]], 'pairs': {}}])});
        await moves.goOn(server.api, 'root', 'ada');
        expect((await said.future).went, 1);
        expect(((await here()).single.id, gallery.length), (c.id, 0));
      });

      test('one goes from the gallery while the next goes in: neither mark is lost', () async {
        await Future.wait([LockedAssets.add({'x': '1'}), LockedAssets.add({'y': '2'}), LockedAssets.drop(['z'])]);
        expect((await marks()).keys, unorderedEquals(['x', 'y']));
      });

      test('cancelled half way, what did not go is back at once, not after Android was answered', () async {
        gallery.addAll({'x': [1], 'y': [2]});
        LockedMoves.onScreen = () => Completer<void>().future;
        final fileOf = LockedMover.fileOf;
        LockedMover.fileOf = (p) async {
          if (p.asset == 'y') Transfers.instance.cancel(Transfers.instance.items.single);
          return fileOf(p);
        };
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x'), phonePhoto('y')]);
        for (var i = 0; i < 100 && Transfers.instance.items.isNotEmpty; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 5));
        }
        await pumpEventQueue();
        expect((moves.hides(phonePhoto('x')), moves.hides(phonePhoto('y')), await RealPhone().isLocked('y')), (true, false, false));
      });

      test('cancelled while it waits for the network, that is no failure either', () async {
        server.outside['p1'] = [7];
        server.away = true;
        untilOnline = ({stop, most = Duration.zero}) async => Transfers.instance.cancel(Transfers.instance.items.single);
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], []);
        final r = await said.future;
        expect((r.went, r.failed, r.why, moves.isEmpty), (0, 0, null, true));
      });

      test('refused in Android\'s question: said, and it shows again', () async {
        gallery['x'] = [7];
        allows = false;
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        expect((await said.future).kept, 1);
        expect((moves.hides(phonePhoto('x')), gallery.length), (false, 1));
      });

      test('signed out just before the server is asked to lock: it is not', () async {
        gallery['a-p1'] = [5];
        server.outside['p1'] = [5];
        final version = LockedAssets.versionOf;
        addTearDown(() => LockedAssets.versionOf = version);
        LockedAssets.versionOf = (asset) async {
          await moves.end();
          return '7';
        };
        await moves.add(server.api, 'root', 'ada', [server.node('p1')], []);
        await pumpEventQueue(times: 200);
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect((server.outside.keys.single, server.inside.length, gallery.length, (await marks()).length), ('p1', 0, 1, 0));
      });

      test('signed out, nothing goes on for whoever signs in next', () async {
        gallery['x'] = [7];
        final hold = holdCopy();
        await moves.add(server.api, 'root', 'ada', [], [phonePhoto('x')]);
        await moves.end();
        hold.complete();
        await pumpEventQueue(times: 100);
        expect((moves.isEmpty, await RealPhone().isLocked('x'), gallery.length, said.isCompleted), (true, false, 1, false));
      });
    });

    group('backed up later', () {
      late Completer<LockedSaved> said;
      final online = untilOnline;
      LockedBackup backup() => LockedBackup.instance;
      setUp(() async {
        said = Completer();
        LockedBackup.said = (r) => said.complete(r);
        Transfers.instance.items.clear();
        gallery.addAll({'x': [1, 1], 'y': [2]});
        await LockedMover(server.api, 'ada').run([], [phonePhoto('x'), phonePhoto('y')]);
        server.log.clear();
        await backup().goOn(server.api, 'root', 'ada');
        await pumpEventQueue();
        expect(server.log, isEmpty, reason: 'nothing goes up unasked');
      });
      tearDown(() => untilOnline = online);
      Future<LockedCopy> copy(String asset) async => (await here()).firstWhere((c) => c.asset == asset);
      Future<void> until(bool Function() what) async {
        for (var i = 0; i < 400 && !what(); i++) {
          await Future<void>.delayed(const Duration(milliseconds: 2));
        }
        expect(what(), isTrue);
      }

      test('only those asked for, straight into KeptBox\'s locked folder, and gone from here once that has read them back', () async {
        server.holdUpload = Completer();
        await backup().add([await copy('x')]);
        expect(((await copy('x')).wanted, Transfers.instance.items.single.name), (true, 'Backing up the locked folder…'));
        server.holdUpload!.complete();
        expect(await said.future, (went: 1, failed: 0, why: null));
        expect([server.meta['locked'], server.meta['parent_id'], server.inside['up-x.jpg']], ['1', 'camera', [1, 1]]);
        await until(() => server.log.where((l) => l.endsWith('/verify')).length == 2);
        // It goes from here after that, in its own time: waited for, not counted on (a full run is slower).
        var left = <String>[];
        for (var i = 0; i < 200 && (left = [for (final c in await here()) c.asset]).join(',') != 'y'; i++) {
          await Future<void>.delayed(const Duration(milliseconds: 10));
        }
        expect(left, ['y']);
        expect(Transfers.instance.items, isEmpty);
      });

      test('while the folder is open the file here stays, and goes as one leaves it', () async {
        final folder = LockedFolder.current = LockedFolder(server.api, 'ada');
        await LockedAssets.add({'x': (await copy('x')).id}); // still in the gallery
        await backup().add([await copy('x')]);
        await said.future;
        await pumpEventQueue();
        final c = await copy('x');
        expect((c.node, c.wanted, c.file.existsSync()), ('up-x.jpg', false, true));
        expect(await marks(), {'x': 'up-x.jpg'}, reason: 'no backup shows it meanwhile');
        folder.leave();
        await until(() => !c.file.existsSync());
        await backup().sweep(); // the one going on is through
        expect((await here()).length, 1);
      });

      test('deleted from another device before the one here went: it is only here again', () async {
        LockedFolder.current = LockedFolder(server.api, 'ada');
        await backup().add([await copy('x')]);
        await said.future;
        server.inside.clear();
        LockedFolder.current = null;
        await backup().sweep();
        final c = await copy('x');
        expect((c.node, c.file.existsSync()), (null, true));
      });

      test('what did not arrive whole stays here, and that is said', () async {
        server.rots = true;
        await backup().add([await copy('x')]);
        final r = await said.future;
        expect([r.went, r.failed, r.why], [0, 1, startsWith('KeptBox could not make sure')]);
        final c = await copy('x');
        expect((c.node, c.wanted, c.file.existsSync()), (null, false, true));
      });

      test('a server with no room: said once, and nothing more is tried', () async {
        server.failUploads = 9;
        await backup().add(await here());
        expect(await said.future, (went: 0, failed: 1, why: 'no_space'));
        expect(server.log.where((l) => l == 'POST /uploads'), hasLength(1));
        expect([for (final c in await here()) c.wanted], [false, false]);
      });

      test('with the network gone it waits and goes on by itself', () async {
        server.away = true;
        var waits = 0;
        untilOnline = ({stop, most = Duration.zero}) async {
          expect(Transfers.instance.items.single.waiting, isTrue);
          if (++waits == 2) server.away = false;
        };
        await backup().add(await here());
        expect(await said.future, (went: 2, failed: 0, why: null));
        expect((waits, server.inside.length), (2, 2));
      });

      test('with the app gone in the middle of a film, the next start goes on where it was', () async {
        server.holdUpload = Completer();
        await backup().add([await copy('x')]);
        await until(() => server.log.contains('PATCH /uploads/u'));
        LockedPhone.instance = LockedPhone()..place = () async => dir;
        expect((await copy('x')).place, '/api/v1/uploads/u');
        server.log.clear();
        final next = LockedBackup();
        await next.goOn(server.api, 'root', 'ada');
        await until(() => server.log.contains('PATCH /uploads/u'));
        expect(server.log, isNot(contains('POST /uploads')));
        expect(server.log, contains('HEAD /uploads/u'));
        LockedBackup.said = null;
        server.holdUpload!.complete();
        // Both to their end here: the one cut off spoke up in the middle of the next test.
        await until(() => Transfers.instance.items.isEmpty);
        await pumpEventQueue(times: 200);
      });

      test('what was asked for on one server is not sent to another', () async {
        await LockedPhone.instance.note(await copy('x'), wanted: ('the root of another',));
        LockedBackup.instance = LockedBackup();
        await backup().goOn(server.api, 'root', 'ada');
        await pumpEventQueue();
        expect((server.log.where((l) => l.contains('/uploads')).length, (await copy('x')).wanted), (0, false));
        // The same person on the same server.
        await LockedPhone.instance.note(await copy('x'), wanted: ('root',));
        LockedBackup.instance = LockedBackup();
        await backup().goOn(server.api, 'root', 'ada');
        expect((await said.future).went, 1);
      });

      test('gone from here only with the gallery\'s copy known as KeptBox\'s, or a backup would show it', () async {
        final c = await copy('x');
        await LockedAssets.add({'x': c.id}); // Android had been refused
        server.inside['there'] = [1, 1];
        await LockedPhone.instance.note(c, node: ('there',)); // and the app gone right after this
        await backup().sweep();
        expect(c.file.existsSync(), isFalse);
        expect(await marks(), {'x': 'there'});
      });

      test('taken out or deleted with the app gone in the middle, it does not come back', () async {
        server.inside['there'] = [1, 1];
        final c = await copy('x');
        await LockedPhone.instance.note(c, node: ('there',), leaving: true);
        server.inside.clear();
        LockedPhone.instance = LockedPhone()..place = () async => dir;
        await backup().sweep();
        expect([for (final x in await here()) x.asset], ['y']);
      });

      test('cancelled in Transfers, all of it stays here and nobody goes on with it', () async {
        server.holdUpload = Completer();
        await backup().add(await here());
        await until(() => server.log.contains('PATCH /uploads/u'));
        Transfers.instance.cancel(Transfers.instance.items.single);
        await until(() => Transfers.instance.items.isEmpty); // let go of before the server has answered
        server.holdUpload!.complete();
        await pumpEventQueue();
        expect([for (final c in await here()) if (c.wanted) c.asset], isEmpty);
        expect([for (final c in await here()) (c.asset, c.node, c.file.existsSync())], unorderedEquals([('x', null, true), ('y', null, true)]));
        expect(server.log.where((l) => l == 'POST /uploads'), hasLength(1));
      });

      test('cancelled as the last of one lands, that one is in KeptBox and the rest stays here', () async {
        server.holdUpload = Completer();
        await backup().add(await here());
        await until(() => server.log.contains('PATCH /uploads/u'));
        server.holdUpload!.complete();
        Transfers.instance.cancel(Transfers.instance.items.single);
        expect((await said.future).went, 1);
        await backup().sweep();
        final left = (await here()).single;
        expect((left.wanted, left.node, left.file.existsSync()), (false, null, true));
        expect(server.inside, hasLength(1));
        expect(server.log.where((l) => l == 'POST /uploads'), hasLength(1));
      });

      test('written down from two sides at once, both are there afterwards', () async {
        final c = await copy('x');
        for (var i = 0; i < 40; i++) {
          await Future.wait([
            LockedPhone.instance.note(c, wanted: (i.isEven ? 'root' : null,)),
            LockedPhone.instance.note(c, node: ('n$i',)),
            LockedPhone.instance.note(c, place: ('p$i',)),
          ]);
          LockedPhone.instance = LockedPhone()..place = () async => dir; // as the app begun again reads it
          final again = await copy('x');
          expect([again.node, again.wanted], ['n$i', i.isEven]);
        }
      });

      test('signed out: it stays on the phone, and whoever is next does not send it', () async {
        server.holdUpload = Completer();
        await backup().add(await here());
        await until(() => server.log.contains('PATCH /uploads/u'));
        final ended = backup().end();
        server.holdUpload!.complete();
        await ended;
        await pumpEventQueue();
        expect(await LockedPhone.instance.of('bob'), isEmpty);
        server.log.clear();
        await backup().goOn(server.api, 'root', 'bob');
        await pumpEventQueue();
        expect(server.log, isEmpty);
        expect([for (final c in await here()) if (c.file.existsSync()) c.asset], contains('y'));
      });
    });

    test('stopped, nothing more happens', () async {
      server.outside['p1'] = [1, 1];
      gallery.addAll({'a-p1': [1, 1], 'x': [7]});
      await expectLater(LockedMover(server.api, 'ada', stop: () => true).run([server.node('p1')], [phonePhoto('x')]), throwsA(isA<Cancelled>()));
      expect(server.inside, isEmpty);
      expect(gallery, hasLength(2));
    });

    test('a backup passes over what is in the locked folder and still in the gallery', () async {
      final phone = FakePhone([for (final id in ['x', 'y', 'edited', 'later']) MediaItem(id, '$id.jpg', version: '8', () async => File('${dir.path}/$id')..writeAsBytesSync([1]))])
        ..hidden = {'x': '8', 'edited': '7'}
        ..hiddenSince = {'later'}; // moved while the run was going
      final names = <String>[];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        if (r.url.path.endsWith('/uploads')) {
          names.add(utf8.decode(base64.decode(r.headers['Upload-Metadata']!.split(',').first.split(' ').last)));
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/u'});
        }
        if (r.url.path.endsWith('/uploads/u')) return http.Response('', 204, headers: {'upload-offset': '1', 'kept-node-id': 'n'});
        return http.Response(jsonEncode({'id': 'camera', 'name': 'Camera', 'kind': 'dir', 'items': []}), 200);
      }));
      final r = await runCameraBackup(api, phone, 'root', rules: const MediaRules(photosOnData: true, videosOnData: true), sum: (f) async => '0' * 64);
      expect([r.sent, names], [2, ['y.jpg', 'edited.jpg']]);
    });

    test('moved in while a backup was just opening it, it is not sent; while it was being sent, that copy goes in too', () async {
      final log = <String>[], phone = FakePhone([]);
      phone.shelves['camera'] = [
        for (final id in ['opening', 'sending', 'y'])
          MediaItem(id, '$id.jpg', version: '8', () async {
            if (id == 'opening') phone.hiddenSince.add(id);
            return File('${dir.path}/$id')..writeAsBytesSync([1]);
          }),
      ];
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        if (r.url.path.endsWith('/uploads')) {
          log.add(utf8.decode(base64.decode(r.headers['Upload-Metadata']!.split(',').first.split(' ').last)));
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/u'});
        }
        if (r.url.path.endsWith('/uploads/u')) {
          if (log.last == 'sending.jpg') phone.hiddenSince.add('sending');
          return http.Response('', 204, headers: {'upload-offset': '1', 'kept-node-id': 'n-${log.last}'});
        }
        if (r.url.path.contains('/nodes/n-')) return http.Response(jsonEncode({'id': r.url.pathSegments.last, 'name': 'x.jpg', 'kind': 'file', 'size': 1, 'mime': 'image/jpeg', 'rev': 1}), 200);
        if (r.url.path.contains('/locked')) {
          log.add('${r.url.path} ${r.body}');
          return http.Response(jsonEncode({'locked': ['n-sending.jpg'], 'refused': []}), 200);
        }
        return http.Response(jsonEncode({'id': 'camera', 'name': 'Camera', 'kind': 'dir', 'items': []}), 200);
      }));
      final told = <String>[];
      await runCameraBackup(api, phone, 'root', rules: const MediaRules(photosOnData: true, videosOnData: true), sum: (f) async => '0' * 64, onSent: (name, _, _, _) => told.add(name));
      expect(log.where((l) => l.endsWith('.jpg')), ['sending.jpg', 'y.jpg']);
      expect(log.where((l) => l.contains('/locked')).single, contains('n-sending.jpg'));
      expect(told, ['y.jpg'], reason: 'it is named nowhere');
    });

    test('one deleted or taken out from another device meanwhile is backed up again; unheard, it is not', () async {
      server.inside['p1'] = [1];
      await LockedAssets.add({'a': 'p1', 'b': 'gone'});
      server.away = true;
      expect((await RealPhone().locked(server.api)).keys, {'a', 'b'});
      server.away = false;
      expect(await RealPhone().locked(server.api), {'a': '7'});
      expect(await marks(), {'a': 'p1'});
    });

    test('cut off just as the server takes them, no backup shows them again', () async {
      server.outside['p1'] = [1, 1];
      gallery['a-p1'] = [1, 1];
      server.deafAfterLock = true;
      await expectLater(LockedMover(server.api, 'ada').run([server.node('p1')], []), throwsA(isA<ApiError>()));
      expect(gallery, hasLength(1));
      expect(await RealPhone().locked(server.api), {'a-p1': '7'});
    });

    test('only photos and videos of one\'s own can go in', () {
      server.outside.addAll({'p1': [1], 'film1': [1]});
      expect(canLock([server.node('p1'), server.node('film1')]), isTrue);
      expect(canLock([]), isFalse);
      for (final (why, n) in [
        ('a folder', Node('d', 'd', true, 0, null, 1, 1)),
        ('a document', Node('d', 'd.pdf', false, 1, 'application/pdf', 1, 1)),
        ('someone else\'s', server.node('p1')..ofOthers = true),
        ('in an album', server.node('p1')..album = 'a'),
        ('locked already', server.node('p1')..locked = true),
      ]) {
        expect(canLock([server.node('p1'), n]), isFalse, reason: why);
      }
    });
  });

  group('on screen', () {
    late App app;
    final nav = GlobalKey<NavigatorState>();

    Future<void> settle(WidgetTester tester) async {
      for (var i = 0; i < 12; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 5)));
        await tester.pump(const Duration(milliseconds: 60));
      }
    }

    // What waits for the phone's disk takes as long as it takes.
    Future<void> until(WidgetTester tester, bool Function() there) async {
      await settle(tester);
      for (var i = 0; i < 20 && !there(); i++) {
        await settle(tester);
      }
    }

    Future<void> page(WidgetTester tester) async {
      app = App(api: server.api, me: Me('ada', 'root'), connection: Connection(server.api, remote: 'https://k'), signOut: () async {});
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.light, Brightness.light),
        navigatorKey: nav,
        scaffoldMessengerKey: messenger,
        home: Builder(builder: (c) => Scaffold(body: Center(child: TextButton(onPressed: () => openLocked(c, app), child: const Text('go'))))),
      ));
    }

    Future<void> enter(WidgetTester tester) async {
      await page(tester);
      await tester.tap(find.text('go'));
      await settle(tester);
      await tester.enterText(find.byKey(const ValueKey('locked-password')), 'right');
      await tester.pump();
      await tester.tap(find.byKey(const ValueKey('locked-open')));
      await settle(tester);
    }

    testWidgets('the password, then the photos; gone from screenshots while there, and closed on leaving', (tester) async {
      server.inside.addAll({'p1': [1], 'p2': [2], 'p3': [3]});
      await enter(tester);
      expect(find.byType(PhotosScreen), findsOneWidget);
      expect(find.byType(Preview), findsNWidgets(3));
      expect(lock.secure, [true]);
      nav.currentState!.pop();
      await settle(tester);
      expect(find.text('go'), findsOneWidget);
      expect(lock.secure, [true, false]);
      expect(server.open, isFalse);
      expect(LockedFolder.current, isNull);
    });

    testWidgets('choosing offers taking out and deleting for good, and nothing that would show them elsewhere', (tester) async {
      server.inside.addAll({'p1': [1], 'p2': [2]});
      await enter(tester);
      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      expect(find.byKey(const ValueKey('locked-out')), findsOneWidget);
      for (final key in ['photos-share', 'photos-trash', 'photos-more', 'photos-add-to-album']) {
        expect(find.byKey(ValueKey(key)), findsNothing, reason: key);
      }
      await tester.tap(find.byKey(const ValueKey('locked-out')));
      await settle(tester);
      expect((server.inside.length, server.outside.length), (1, 1));
      expect(find.byType(Preview), findsOneWidget);

      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-purge')));
      await settle(tester);
      expect(server.inside, hasLength(1), reason: 'asked first');
      await tester.tap(find.widgetWithText(TextButton, 'Delete for good'));
      await settle(tester);
      expect((server.inside.length, server.outside.length), (0, 1));
      expect(find.text('Nothing in the locked folder'), findsOneWidget);
    });

    testWidgets('deleted for good, it is gone before the server has answered; what stays comes back', (tester) async {
      server.inside.addAll({'p1': [1], 'p2': [2]});
      await enter(tester);
      expect(find.byType(Preview), findsNWidgets(2));
      server.purgeWaits = Completer();
      server.purgeKeeps = true;
      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-purge')));
      await settle(tester);
      await tester.tap(find.widgetWithText(TextButton, 'Delete for good'));
      await settle(tester);
      expect(find.byType(Preview), findsOneWidget);
      expect(server.inside, hasLength(2));
      server.purgeWaits!.complete();
      await settle(tester);
      expect(find.byType(Preview), findsNWidgets(2));
      expect(find.text('The disk said no'), findsOneWidget);
    });

    testWidgets('a photo open in it has nothing that would show it elsewhere, and is behind the lock after a minute away', (tester) async {
      var now = DateTime(2026, 12, 21, 12);
      LockedFolder.now = () => now;
      server.inside.addAll({'p1': [1], 'p2': [2]});
      await enter(tester);
      await tester.tap(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      expect(find.byType(ImageScreen), findsOneWidget);
      expect(find.byType(LockedBar), findsOneWidget);
      expect(find.byType(ViewerBar), findsNothing);
      final bin = tester.widget<Icon>(find.descendant(of: find.byTooltip('Delete for good'), matching: find.byIcon(LucideIcons.trash2)));
      expect(bin.color, isNot(Colors.white), reason: 'red, as everywhere');
      expect(find.byType(MoreFileActions), findsNothing);
      expect(find.byType(NameTitle), findsNothing, reason: 'it cannot be renamed there');

      lock.passes = false;
      void go(List<AppLifecycleState> states) => states.forEach(tester.binding.handleAppLifecycleStateChanged);
      const out = [AppLifecycleState.inactive, AppLifecycleState.hidden, AppLifecycleState.paused], back = [AppLifecycleState.hidden, AppLifecycleState.inactive, AppLifecycleState.resumed];
      go(out);
      now = now.add(const Duration(seconds: 30));
      go(back);
      await tester.pump();
      expect(find.byType(LockedGate), findsNothing);

      // Closed while a transfer keeps the app going: locked at once.
      go([...out, AppLifecycleState.detached]);
      go([AppLifecycleState.resumed]);
      await tester.pump();
      expect(find.byType(LockedGate), findsOneWidget);
      lock.passes = true;
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-unlock')));
      await settle(tester);
      expect(find.byType(LockedGate), findsNothing);
      lock.passes = false;

      go(out);
      now = now.add(const Duration(minutes: 2));
      go(back);
      await tester.pump(); // the very first frame
      expect(find.byType(LockedGate), findsOneWidget);
      expect(find.byType(ImageScreen), findsNothing);
      await settle(tester);
      expect(find.byKey(const ValueKey('locked-unlock')), findsOneWidget);

      lock.passes = true;
      await tester.tap(find.byKey(const ValueKey('locked-unlock')));
      await settle(tester);
      expect(find.byType(ImageScreen), findsOneWidget, reason: 'as it was');
      expect(find.byType(LockedGate), findsNothing);

      // Going back from the lock leaves the folder, the photo in it too.
      lock.passes = false;
      go(out);
      now = now.add(const Duration(minutes: 2));
      go(back);
      await settle(tester);
      await tester.binding.handlePopRoute();
      await settle(tester);
      expect(find.text('go'), findsOneWidget);
      expect(find.byType(ImageScreen, skipOffstage: false), findsNothing);
      expect(server.open, isFalse);
    });

    testWidgets('taken out from the viewer, the next one is there', (tester) async {
      final moves = LockedMoves.instance = _Told();
      addTearDown(() => LockedMoves.instance = LockedMoves());
      server.inside.addAll({'p1': [1], 'p2': [2]});
      await enter(tester);
      await tester.tap(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byTooltip('Take out of the locked folder'));
      await settle(tester);
      expect(server.outside, hasLength(1));
      expect(find.byType(ImageScreen), findsOneWidget);
      await tester.tap(find.byTooltip('Take out of the locked folder'));
      await settle(tester);
      expect(server.outside, hasLength(2));
      expect(find.byType(ImageScreen), findsNothing);
      expect(find.text('Nothing in the locked folder'), findsOneWidget);
      expect(moves.told, {'p1', 'p2'}, reason: 'they show again where they are now');
    });

    testWidgets('closed on the server meanwhile, it is behind the lock and read again after it', (tester) async {
      server.inside.addAll({'p1': [1]});
      await enter(tester);
      server
        ..open = false
        ..inside['p2'] = [2];
      lock.passes = false;
      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-out')));
      await settle(tester);
      expect(find.byType(LockedGate), findsOneWidget);
      lock.passes = true;
      await tester.tap(find.byKey(const ValueKey('locked-unlock')));
      await settle(tester);
      expect(find.byType(Preview), findsNWidgets(2));
    });

    // Of the locked folder, on this phone alone.
    Future<LockedCopy> alone(WidgetTester tester, String name, List<int> bytes, {String asset = 'gone', int mtime = 1800000000000}) async => (await tester.runAsync(() => LockedPhone.instance.put('ada', File('${dir.path}/from')..writeAsBytesSync(bytes),
        name: name, mime: 'image/jpeg', mtime: mtime, asset: asset, dest: 'Camera', video: false, path: 'DCIM/Camera/', picture: Uint8List.fromList(_picture))))!;
    Finder badge(PhotoBadge b) => find.byKey(ValueKey(b));

    testWidgets('each says where it is, and goes into KeptBox when it is asked for', (tester) async {
      server.inside['p1'] = [1];
      await alone(tester, 'x.jpg', [7]);
      await alone(tester, 'y.jpg', [8]);
      await enter(tester);
      await until(tester, () => find.byType(Preview).evaluate().length == 3);
      expect(find.byType(Preview), findsNWidgets(3));
      expect((badge(PhotoBadge.server).evaluate().length, badge(PhotoBadge.notBackedUp).evaluate().length), (1, 2));
      expect(find.text('2 are only on this phone'), findsOneWidget);
      expect(server.log.where((l) => l.contains('/uploads')), isEmpty);

      server.holdUpload = Completer();
      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-backup')));
      await until(tester, () => badge(PhotoBadge.uploading).evaluate().isNotEmpty);
      expect((badge(PhotoBadge.uploading).evaluate().length, badge(PhotoBadge.notBackedUp).evaluate().length), (1, 1));
      await until(tester, () => find.text('One is only on this phone').evaluate().isNotEmpty);
      expect(find.text('One is only on this phone'), findsOneWidget);
      server.holdUpload!.complete();
      await until(tester, () => badge(PhotoBadge.backedUp).evaluate().isNotEmpty);
      expect((badge(PhotoBadge.backedUp).evaluate().length, badge(PhotoBadge.uploading).evaluate().length), (1, 0));
      await until(tester, () => find.text('One item of the locked folder is backed up').evaluate().isNotEmpty);
      expect(find.text('One item of the locked folder is backed up'), findsOneWidget);

      messenger.currentState!.clearSnackBars();
      await settle(tester);
      await tester.tap(find.byKey(const ValueKey('locked-backup-all')));
      await until(tester, () => badge(PhotoBadge.backedUp).evaluate().length == 2);
      // Seen once in some hundred runs with one still on its way, and not understood: it says where it was then.
      final now = await tester.runAsync(here);
      expect(badge(PhotoBadge.backedUp), findsNWidgets(2), reason: '${[for (final c in now!) (c.name, c.wantedFor, c.place, c.node)]} ${[for (final i in Transfers.instance.items) (i.name, i.waiting, i.cancelled, i.sent)]} ${server.log.reversed.take(10).toList()}');
      expect(find.byKey(const ValueKey('locked-backup-all')), findsNothing);
      expect(server.inside, hasLength(3));

      // One that is in both is there once, and goes from both.
      await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      expect(find.byKey(const ValueKey('locked-backup')), findsNothing);
      await tester.tap(find.byKey(const ValueKey('locked-purge')));
      await settle(tester);
      await tester.tap(find.widgetWithText(TextButton, 'Delete for good'));
      await until(tester, () => find.byType(Preview).evaluate().length == 2);
      await until(tester, () => server.inside.length == 2 && find.text('Deleted for good').evaluate().isNotEmpty);
      expect(((await tester.runAsync(here))!.length, find.byType(Preview).evaluate().length), (1, 2));
    });

    testWidgets('one of this phone has its small picture on its tile, and itself once it is open', (tester) async {
      thumbnailOf = pictures;
      final c = await alone(tester, 'x.jpg', _picture);
      await enter(tester);
      await until(tester, () => find.byWidgetPredicate((w) => w is RawImage && w.image != null).evaluate().isNotEmpty);
      expect(tester.takeException(), isNull);
      expect(find.byWidgetPredicate((w) => w is RawImage && w.image != null), findsWidgets);
      FileImage of(ImageProvider p) => (p as ResizeImage).imageProvider as FileImage;
      final at = tester.element(find.byType(Preview));
      expect(of(gridImage(server.api, c, at, 120)).file.path, c.picture!.path);
      expect(of(thumbnailOf(server.api, c, 2048)).file.path, c.file.path);
    });

    testWidgets('without the server it shows what is on this phone, and the rest once it answers', (tester) async {
      server.inside['p1'] = [1];
      await alone(tester, 'x.jpg', [7]);
      await enter(tester);
      nav.currentState!.pop();
      await settle(tester);
      server.away = true;
      await tester.tap(find.text('go'));
      await settle(tester);
      expect(find.byType(Preview), findsOneWidget);
      expect(find.text('What is on this phone'), findsOneWidget);
      // One of them open: it is on the phone, and is not asked for anywhere.
      await tester.tap(find.byType(Preview), warnIfMissed: false);
      await settle(tester);
      await tester.tap(find.byTooltip('Details'));
      await settle(tester);
      expect(find.text('Only on this phone'), findsOneWidget);
      nav.currentState!.pop();
      await settle(tester);
      nav.currentState!.pop();
      await settle(tester);
      server.away = false;
      unawaited(tester.state<RefreshIndicatorState>(find.byType(RefreshIndicator)).show());
      await settle(tester);
      await until(tester, () => find.byType(Preview).evaluate().length == 2);
      expect(find.byType(Preview), findsNWidgets(2));
      expect(find.text('What is on this phone'), findsNothing);
    });

    testWidgets('taken out, one of this phone is back in its gallery before it goes from here', (tester) async {
      final other = intoGallery;
      addTearDown(() => intoGallery = other);
      final gallery = <String, List<int>>{};
      var written = true;
      galleryOnDisk = (_, {required video}) async => written;
      PhoneDelete.instance = PhoneDelete()..read = (asset) async => gallery[asset] == null ? null : (sha256: sumOf(gallery[asset]!), size: gallery[asset]!.length);
      await alone(tester, 'x.jpg', [7]);
      await enter(tester);
      Future<void> out() async {
        messenger.currentState!.clearSnackBars();
        await tester.longPress(find.byType(Preview).first, warnIfMissed: false);
        await settle(tester);
        await tester.tap(find.byKey(const ValueKey('locked-out')));
        await settle(tester);
      }

      // The gallery does not take it, or not whole: it stays.
      intoGallery = (_) async => throw PlatformException(code: 'no');
      await out();
      expect(find.textContaining('could not be put into this phone'), findsOneWidget);
      intoGallery = (c) async {
        gallery['new'] = [7, 7];
        return 'new';
      };
      await out();
      expect(find.textContaining('It stays in the locked folder too'), findsOneWidget);
      expect((await tester.runAsync(here))!.single.file.existsSync(), isTrue);

      intoGallery = (c) async {
        gallery['new'] = c.file.readAsBytesSync();
        return 'new';
      };
      // Whole, but in the phone's memory only: a power cut would leave an empty file there (2026-12-21).
      written = false;
      await out();
      expect(find.textContaining('It stays in the locked folder too'), findsOneWidget);
      expect((await tester.runAsync(here))!.single.file.existsSync(), isTrue);
      written = true;
      await tester.tap(find.byType(Preview).first, warnIfMissed: false); // chosen still? then this lets go of it
      await settle(tester);
      if (find.byType(ImageScreen).evaluate().isNotEmpty) {
        await tester.tap(find.byTooltip('Take out of the locked folder'));
        await settle(tester);
      } else {
        await out();
      }
      await until(tester, () => find.text('Nothing in the locked folder').evaluate().isNotEmpty);
      expect((await tester.runAsync(here)), isEmpty);
      expect(gallery['new'], [7]);
      expect(find.text('Nothing in the locked folder'), findsOneWidget);
    });

    testWidgets('asked twice at once, it goes out once', (tester) async {
      final other = intoGallery;
      addTearDown(() => intoGallery = other);
      var times = 0;
      final slow = Completer<void>();
      intoGallery = (_) async {
        times++;
        await slow.future;
        return 'new';
      };
      PhoneDelete.instance = PhoneDelete()..read = (asset) async => asset == 'new' ? (sha256: sumOf([7]), size: 1) : null;
      final c = await alone(tester, 'x.jpg', [7]);
      await page(tester);
      final at = tester.element(find.text('go'));
      final first = takeOut(at, server.api, [c], () async {});
      await settle(tester);
      final second = takeOut(at, server.api, [c], () async {});
      await settle(tester);
      slow.complete();
      await settle(tester);
      expect(await tester.runAsync(() => Future.wait([first, second])), [true, false]);
      expect(times, 1);
      expect(await tester.runAsync(here), isEmpty);
    });

    testWidgets('one that never left the gallery is not put there twice', (tester) async {
      final other = intoGallery;
      addTearDown(() => intoGallery = other);
      intoGallery = (_) async => fail('it is there');
      PhoneDelete.instance = PhoneDelete()..read = (asset) async => (sha256: sumOf([7]), size: 1);
      final c = await alone(tester, 'x.jpg', [7], asset: 'x');
      await tester.runAsync(() => LockedAssets.add({'x': c.id}));
      await enter(tester);
      await tester.tap(find.byType(Preview).first, warnIfMissed: false);
      await settle(tester);
      expect(find.byKey(const ValueKey('locked-backup')), findsOneWidget);
      await tester.tap(find.byTooltip('Take out of the locked folder'));
      await until(tester, () => find.byType(ImageScreen).evaluate().isEmpty);
      expect(await tester.runAsync(here), isEmpty);
      expect(await tester.runAsync(marks), isEmpty, reason: 'an ordinary photo again');
    });

    testWidgets('moving in what is only on this phone needs no server, and says that it stays here alone', (tester) async {
      await page(tester);
      final at = tester.element(find.text('go'));
      server.away = true;
      final photo = PhonePhoto('x', 'x.jpg', 1, 1, 'image/jpeg', 'cam', 1, false);
      unawaited(lockNodes(at, app, [], () async {}, alone: [photo]));
      await settle(tester);
      expect(find.textContaining('Removing KeptBox from the phone before that deletes it'), findsOneWidget);
      expect(find.textContaining('synced devices'), findsNothing);
      await tester.tap(find.text('Cancel'));
      await settle(tester);
      unawaited(lockNodes(at, app, [Server.json('p1', 1)].map(Node.fromJson).toList(), () async {}, alone: [photo]));
      await settle(tester);
      expect(find.byType(AlertDialog), findsNothing, reason: 'the server\'s own need it');
    });

    testWidgets('moving in asks first, and says when an older server cannot', (tester) async {
      server.outside['p1'] = [1];
      PhoneDelete.instance = PhoneDelete()..originals = (_) async => {};
      await page(tester);
      final at = tester.element(find.text('go'));
      server.old = true;
      unawaited(lockNodes(at, app, [server.node('p1')], () async {}));
      await settle(tester);
      expect(find.textContaining('Update KeptBox on the server first'), findsOneWidget);

      server.old = false;
      bool? went;
      unawaited(lockNodes(at, app, [server.node('p1')], () async {}).then((r) => went = r));
      await settle(tester);
      await tester.tap(find.text('Cancel'));
      await settle(tester);
      expect((went, server.outside.length), (false, 1));
      unawaited(lockNodes(at, app, [server.node('p1')], () async {}).then((r) => went = r));
      await settle(tester);
      await tester.tap(find.widgetWithText(TextButton, 'Move'));
      await settle(tester);
      expect((went, server.inside.keys.single), (true, 'p1'));
      expect(find.byType(AlertDialog), findsNothing);
      expect(find.text('Moved to the locked folder'), findsOneWidget);
      expect(find.text('Moving to the locked folder…'), findsNothing);
    });

    group('+ takes', () {
      final file = LockedMover.fileOf, library = PhoneLibrary.instance;
      late _Gallery phone;
      setUp(() {
        PhoneLibrary.instance = phone = _Gallery([
          PhonePhoto('x', 'x.jpg', 2, 1700000000000, 'image/jpeg', 'cam', 1, false),
          PhonePhoto('y', 'y.jpg', 2, 1700000000000, 'image/jpeg', 'chat', 1, false),
        ]);
        LockedMoves.instance = LockedMoves();
        LockedMoves.onScreen = () async {};
        LockedMover.fileOf = (p) async => File('${dir.path}/${p.asset}')..writeAsBytesSync([1, 2]);
        PhoneDelete.instance = PhoneDelete()
          ..originals = ((_) async => {})
          ..read = ((asset) async => (sha256: sumOf([1, 2]), size: 2))
          ..release = (() async {})
          ..remove = ((assets, toTrash) async => assets.length);
        Transfers.instance.items.clear();
      });
      tearDown(() {
        PhoneLibrary.instance = library;
        LockedMover.fileOf = file;
        LockedMoves.instance = LockedMoves();
        Transfers.instance.items.clear();
      });

      Future<void> from(WidgetTester tester, String where) async {
        server.outside.addAll({'p1': [1], 'p2': [2]});
        await enter(tester);
        await tester.tap(find.byKey(const ValueKey('locked-add')));
        await settle(tester);
        await tester.tap(find.text(where));
        await settle(tester);
      }

      final onPhone = find.byType(PhoneThumb), onServer = find.byType(Preview);

      // The first of what is shown, and what is there at the end: the locked folder, with it in there.
      Future<void> takeOne(WidgetTester tester, Finder tile) async {
        await tester.tap(tile.first, warnIfMissed: false);
        await settle(tester);
        await tester.tap(find.byKey(const ValueKey('pick-done')));
        await settle(tester);
        expect(find.byType(AlertDialog), findsOneWidget, reason: 'asked first, as everywhere');
        await tester.tap(find.widgetWithText(TextButton, 'Move'));
        await until(tester, () => LockedMoves.instance.isEmpty);
        await settle(tester);
        expect(find.byKey(const ValueKey('pick-done')), findsNothing);
        expect(find.byKey(const ValueKey('locked-add')), findsOneWidget);
      }

      testWidgets('from this phone: only what is on it, and it is here once it is in', (tester) async {
        await from(tester, 'From this phone');
        expect((onPhone.evaluate().length, onServer.evaluate().length), (2, 0));
        await takeOne(tester, onPhone);
        expect(await tester.runAsync(() => LockedPhone.instance.of('ada')), hasLength(1));
        expect(find.byKey(const ValueKey('locked-backup-all')), findsOneWidget);
        expect(find.text('Nothing in the locked folder'), findsNothing, reason: 'read again');
      });

      testWidgets('from KeptBox', (tester) async {
        await from(tester, 'From KeptBox');
        expect(onServer, findsNWidgets(2));
        await takeOne(tester, onServer);
        expect(server.inside, hasLength(1));
        expect(find.text('Nothing in the locked folder'), findsNothing, reason: 'read again');
      });

      testWidgets('one that takes a while says so, and shows up once it is in', (tester) async {
        await from(tester, 'From KeptBox');
        server.holdLock = Completer();
        await tester.tap(onServer.first, warnIfMissed: false);
        await settle(tester);
        await tester.tap(find.byKey(const ValueKey('pick-done')));
        await settle(tester);
        await tester.tap(find.widgetWithText(TextButton, 'Move'));
        await settle(tester);
        expect(find.text('Moving to the locked folder…'), findsOneWidget);
        expect(find.text('Nothing in the locked folder'), findsOneWidget);
        server.holdLock!.complete();
        await until(tester, () => LockedMoves.instance.isEmpty);
        await settle(tester);
        expect(find.text('Moving to the locked folder…'), findsNothing);
        expect(find.text('Nothing in the locked folder'), findsNothing);
      });

      testWidgets('from an album of KeptBox, one\'s own photos of it', (tester) async {
        await from(tester, 'Albums');
        expect(find.byKey(const ValueKey('new-album')), findsNothing);
        await tester.tap(find.text('Summer'));
        await settle(tester);
        expect(onServer, findsNWidgets(2), reason: 'not the one of somebody else');
        await takeOne(tester, onServer);
        expect(server.inside, hasLength(1));
      });

      testWidgets('from an album of this phone', (tester) async {
        await from(tester, 'Albums');
        await tester.tap(find.text('Phone'));
        await settle(tester);
        await tester.tap(find.text('Chat'));
        await settle(tester);
        expect(onPhone, findsOneWidget);
        await takeOne(tester, onPhone);
        expect((await tester.runAsync(() => LockedPhone.instance.of('ada')))!.single.name, 'y.jpg');
      });

      testWidgets('with Cancel nothing goes, and what was chosen still is', (tester) async {
        await from(tester, 'From KeptBox');
        await tester.tap(onServer.first, warnIfMissed: false);
        await settle(tester);
        await tester.tap(find.byKey(const ValueKey('pick-done')));
        await settle(tester);
        await tester.tap(find.text('Cancel'));
        await settle(tester);
        expect(server.inside, isEmpty);
        expect(find.text('Add 1'), findsOneWidget);
      });

      testWidgets('without the phone\'s yes it says where that is given', (tester) async {
        phone.allowed = false;
        await from(tester, 'From this phone');
        expect(find.text('Allow access to photos in the phone settings.'), findsOneWidget);
      });
    });

    testWidgets('no window stands in the way while a film is copied', (tester) async {
      final other = LockedMover.fileOf;
      final file = Completer<File?>();
      LockedMover.fileOf = (_) => file.future;
      PhoneDelete.instance = PhoneDelete()..originals = (_) async => {};
      addTearDown(() {
        LockedMover.fileOf = other;
        LockedMoves.instance = LockedMoves();
        Transfers.instance.items.clear();
      });
      await page(tester);
      final at = tester.element(find.text('go'));
      bool? went;
      unawaited(lockNodes(at, app, [], () async {}, alone: [PhonePhoto('x', 'film.mp4', 9, 1, 'video/mp4', 'cam', 1, true)]).then((r) => went = r));
      await settle(tester);
      await tester.tap(find.widgetWithText(TextButton, 'Move'));
      await settle(tester);
      expect(went, isTrue, reason: 'the page goes on');
      expect(find.byType(AlertDialog), findsNothing);
      expect(ModalRoute.of(tester.element(find.text('go')))!.isCurrent, isTrue);
      expect(Transfers.instance.items, hasLength(1));
      file.complete(null);
      await until(tester, () => Transfers.instance.items.isEmpty);
      expect(Transfers.instance.items, isEmpty);
    });
  });
}

class _Gallery extends PhoneLibrary {
  _Gallery(this.items);
  final List<PhonePhoto> items;
  bool allowed = true;
  @override
  Future<bool> access({bool ask = false}) async => allowed;
  @override
  Future<List<PhoneFolder>> folders() async => const [PhoneFolder('cam', 'Camera', 1, []), PhoneFolder('chat', 'Chat', 1, [])];
  @override
  Future<Map<String, FolderCounts>> folderCounts(PhotoStatus status, {PhotoStatus? previous, Map<String, FolderCounts> counts = const {}}) async => {};
  @override
  Future<List<PhonePhoto>> page(bool video, String? album, PhonePhoto? last, int limit) async => last != null ? [] : [for (final p in items) if (p.video == video && (album == null || p.bucket == album)) p];
  @override
  Future<Map<String, int>> present(List<String> ids) async => {for (final p in items) if (ids.contains(p.asset)) p.asset: p.size};
  @override
  Future<Uint8List?> thumbnail(String asset, bool video) async => null;
}
