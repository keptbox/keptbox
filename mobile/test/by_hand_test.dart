import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/by_hand.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/going_up.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/transfers.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

/// A server that keeps the beginning of a file, as the real one does.
class _Server {
  final uploads = <String, List<int>>{}, length = <String, int>{}, folder = <String, String>{};
  final files = <({String id, String parent, List<int> bytes})>[];
  final begun = <String>[], dropped = <String>[];
  int takes = 1 << 30; // so much of each part
  int? away; // out of reach after so many parts
  bool down = false, noAlbum = false, albumAway = false;
  final album = <String>[];

  late final api = Api('https://k', token: 't', client: MockClient(_answer))..wait = ((_) async {});

  Future<http.Response> _answer(http.Request r) async {
    if (down) throw const SocketException('no route');
    final at = r.url.path;
    http.Response say(Object? j, [int status = 200, Map<String, String> h = const {}]) => http.Response(j == null ? '' : jsonEncode(j), status, headers: h);
    if (at.endsWith('/files/sizes')) return say({'sizes': [for (final f in files) f.bytes.length]});
    if (at.endsWith('/files/verify')) {
      return say({'items': [for (final w in jsonDecode(r.body)['items']) for (final f in files) if (utf8.decode(f.bytes) == w['sha256']) {...w as Map, 'id': f.id}]});
    }
    if (at.contains('/nodes/file')) {
      final f = files.firstWhere((f) => at.endsWith(f.id));
      return say({'id': f.id, 'name': 'x', 'kind': 'file', 'parent_id': f.parent});
    }
    if (at.contains('/albums/')) {
      if (noAlbum) return say({'error': {'code': 'not_found', 'message': 'not found'}}, 404);
      if (albumAway) {
        down = true;
        throw const SocketException('the line went');
      }
      album.addAll((jsonDecode(r.body)['items'] as List).cast<String>());
      return say({'added': 1, 'skipped': 0});
    }
    if (at.endsWith('/children')) return say(r.method == 'GET' ? {'items': []} : {'id': 'cam', 'name': 'Camera', 'kind': 'dir'}, r.method == 'GET' ? 200 : 201);
    if (at.contains('/nodes/')) return say({'id': 'cam', 'name': 'Camera', 'kind': 'dir'});
    switch (r.method) {
      case 'POST':
        final id = '/api/v1/uploads/u${begun.length}';
        final meta = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
        begun.add(meta['filename']!);
        folder[id] = meta['parent_id']!;
        uploads[id] = [];
        length[id] = int.parse(r.headers['Upload-Length']!);
        return say(null, 201, {'location': id});
      case 'HEAD':
        final have = uploads[at];
        return have == null ? say(null, 404) : say(null, 200, {'upload-length': '${length[at]}', 'upload-offset': '${have.length}'});
      case 'DELETE':
        dropped.add(at);
        return say(null, uploads.remove(at) == null ? 404 : 204);
      case 'PATCH':
        final have = uploads[at]!;
        if (away == 0) {
          down = true;
          throw const SocketException('the line went');
        }
        if (away case final n?) away = n - 1;
        have.addAll(r.bodyBytes.take(takes));
        if (have.length < length[at]!) return say(null, 204, {'upload-offset': '${have.length}'});
        files.add((id: 'file${files.length}', parent: folder[at]!, bytes: have));
        uploads.remove(at);
        return say(null, 204, {'upload-offset': '${have.length}', 'kept-node-id': files.last.id});
    }
    return say(null, 500);
  }

  List<String> get arrived => [for (final f in files) utf8.decode(f.bytes)];
}

Future<void> _until(bool Function() done) async {
  for (var i = 0; i < 300 && !done(); i++) {
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
  expect(done(), true, reason: 'it did not come to that');
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late _Server server;
  late Transfers app;
  final placeBefore = listsPlace, waitBefore = untilOnline;

  // Another process: nothing of the one before is left but its files.
  Transfers startAgain() {
    ByHand.instance = ByHand();
    return app = Transfers()..sum = ((f) => f.readAsString());
  }

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('hand');
    listsPlace = () async => dir;
    server = _Server();
    untilOnline = ({stop, most = Duration.zero}) => Completer<void>().future; // the app ends while it waits
    startAgain();
  });
  tearDown(() async {
    listsPlace = placeBefore;
    untilOnline = waitBefore;
    ByHand.instance = ByHand();
    await dir.delete(recursive: true);
  });

  File file(String name, String text) => File('${dir.path}/$name')..writeAsStringSync(text);
  Future<HandFile> chosen(File f, {bool removeAfter = false}) async => (await HandFile.of(f, 'folder', f.uri.pathSegments.last, removeAfter: removeAfter))!;

  // The owner, 2026-12-22: outside, the line went, then the app was swiped away, and 3 GB had to go again.
  Future<File> cutOff({int waiting = 0}) async {
    final film = file('film.mp4', 'abcdefghij');
    server
      ..takes = 4
      ..away = 1;
    unawaited(app.uploadAll(server.api, [await chosen(film, removeAfter: true), for (var i = 0; i < waiting; i++) await chosen(file('w$i', 'waits $i'))], 1));
    await _until(() => app.items.any((x) => x.waiting));
    expect(server.uploads.values.single, utf8.encode('abcd'));
    server
      ..down = false
      ..away = null;
    return film;
  }

  group('files', () {
    test('the app ended in the middle: opened again it goes on from there, and those that waited go too', () async {
      final film = await cutOff(waiting: 2);
      await startAgain().goOn(server.api);
      expect(server.arrived, unorderedEquals(['abcdefghij', 'waits 0', 'waits 1']));
      expect(server.begun.where((n) => n == 'film.mp4'), hasLength(1), reason: 'not begun again');
      expect(film.existsSync(), false, reason: 'the copy the picker made goes when it has arrived');
      expect(await ByHand.instance.files(), isEmpty);
      await startAgain().goOn(server.api);
      expect(server.files, hasLength(3), reason: 'and that is all');
    });

    test('one taken for an album is in it once it has arrived, also when the app ended in between', () async {
      final shot = file('shot.jpg', 'a picture');
      Future<HandFile> forAlbum() async => (await HandFile.of(shot, 'folder', 'shot.jpg', album: 'al', removeAfter: true))!;
      server.albumAway = true; // it arrived, and the line went before the album had heard of it
      unawaited(app.uploadAll(server.api, [await forAlbum()], 1));
      await _until(() => app.items.any((x) => x.waiting));
      expect(server.album, isEmpty);
      server
        ..down = false
        ..albumAway = false;
      await startAgain().goOn(server.api);
      expect(server.arrived, ['a picture'], reason: 'not sent again');
      expect(server.album, ['file0']);
      expect(shot.existsSync(), false);
      expect(await ByHand.instance.files(), isEmpty);
    });

    test('cut off in the middle of going up, it still ends in its album', () async {
      final shot = file('shot.jpg', 'abcdefghij');
      server
        ..takes = 4
        ..away = 1;
      unawaited(app.uploadAll(server.api, [(await HandFile.of(shot, 'folder', 'shot.jpg', album: 'al'))!], 1));
      await _until(() => app.items.any((x) => x.waiting));
      server
        ..down = false
        ..away = null;
      await startAgain().goOn(server.api);
      expect(server.arrived, ['abcdefghij']);
      expect(server.album, ['file0']);
    });

    test('an album that is gone is said, and the picture stays among my own', () async {
      server.noAlbum = true;
      final shot = file('shot.jpg', 'a picture');
      await expectLater(app.uploadAll(server.api, [(await HandFile.of(shot, 'folder', 'shot.jpg', album: 'al'))!], 1), throwsA(isA<ApiError>()));
      expect(server.arrived, ['a picture']);
      expect(app.items.single.error, isNotNull);
      // Tried again once it is there: only the album is asked for, the picture is not sent anew.
      server.noAlbum = false;
      app.retry(app.items.single);
      await _until(() => app.items.isEmpty);
      expect((server.begun.length, server.arrived.length, server.album.join()), (1, 1, 'file0'));
    });

    test('it goes on once, however often the app comes back to the screen', () async {
      await cutOff();
      startAgain();
      var most = 0;
      app.addListener(() => most = app.items.length > most ? app.items.length : most);
      await Future.wait([app.goOn(server.api), app.goOn(server.api)]);
      expect(most, 1);
      await app.goOn(server.api);
      expect(server.arrived, ['abcdefghij']);
    });

    test('a file that is another one by now is not joined to the beginning of the first', () async {
      final film = await cutOff();
      film.writeAsStringSync('ABCDEFGHIJ');
      film.setLastModifiedSync(DateTime(2020));
      await startAgain().goOn(server.api);
      expect(server.files, isEmpty);
      expect(await ByHand.instance.files(), isEmpty);
    });

    test('one the phone has let go of is given up, and the rest go', () async {
      (await cutOff(waiting: 1)).deleteSync();
      await startAgain().goOn(server.api);
      expect(server.arrived, ['waits 0']);
      expect(await ByHand.instance.files(), isEmpty);
    });

    for (final (what, parent, times) in [('it arrived just before the app ended: not twice', 'folder', 1), ('its contents are elsewhere only: it still goes where it was sent', 'other', 2)]) {
      test(what, () async {
        final film = await cutOff();
        server.uploads.clear(); // over, on the server
        server.files.add((id: 'file0', parent: parent, bytes: utf8.encode('abcdefghij')));
        await startAgain().goOn(server.api);
        expect(server.files, hasLength(times));
        expect(film.existsSync(), false);
      });
    }

    test('cancelled, it does not come back, and the server keeps nothing of it', () async {
      untilOnline = ({stop, most = Duration.zero}) => _until(stop!);
      await cutOff();
      app.cancelAll();
      await _until(() => app.items.isEmpty);
      await _until(() => server.dropped.isNotEmpty);
      await startAgain().goOn(server.api);
      expect(server.files, isEmpty);
      expect(server.uploads, isEmpty);
    });

    test('those that had not begun are taken back with the rest', () async {
      untilOnline = ({stop, most = Duration.zero}) => _until(stop!);
      await cutOff(waiting: 3);
      app.cancelAll();
      await _until(() => app.items.isEmpty && server.dropped.isNotEmpty);
      await Future<void>.delayed(const Duration(milliseconds: 50));
      await startAgain().goOn(server.api);
      expect(server.files, isEmpty);
    });

    test('signed out, nothing of it is left for the next person', () async {
      await cutOff(waiting: 1);
      await forgetLongLists();
      await startAgain().goOn(server.api);
      expect(server.files, isEmpty);
    });
  });

  group('shared from another app', () {
    var ended = 0;
    setUp(() => ended = 0);
    Future<void> share(String text, {int? mtime = 5}) => app.uploadData(server.api, BytesData(utf8.encode(text)), 'folder', name: 'v.mp4', mtime: mtime, after: () async => ended++);

    test('the line went: it goes on from there, not from the beginning', () async {
      final back = Completer<void>();
      untilOnline = ({stop, most = Duration.zero}) => back.future;
      server
        ..takes = 4
        ..away = 1;
      final going = share('abcdefghij');
      await _until(() => app.items.any((x) => x.waiting));
      expect(ended, 0);
      server
        ..down = false
        ..away = null;
      back.complete();
      await going;
      expect(ended, 1);
      expect(server.arrived, ['abcdefghij']);
      expect(server.begun, hasLength(1));
    });

    for (final (what, mtime, begun) in <(String, int?, int)>[('the same file goes on', 5, 1), ('one of another date is another file', 6, 2)]) {
      test('the app ended, and it is shared again: $what', () async {
        server
          ..takes = 4
          ..away = 1;
        unawaited(share('abcdefghij'));
        await _until(() => app.items.any((x) => x.waiting));
        server
          ..down = false
          ..away = null;
        startAgain();
        await share('abcdefghij', mtime: mtime);
        expect(server.arrived, ['abcdefghij']);
        expect(server.begun, hasLength(begun));
      });
    }

    test('with no date nothing says it is the same file: it goes whole', () async {
      server
        ..takes = 4
        ..away = 1;
      unawaited(share('abcdefghij', mtime: null));
      await _until(() => app.items.any((x) => x.waiting));
      server
        ..down = false
        ..away = null;
      startAgain();
      await share('ABCDEFGHIJ', mtime: null);
      expect(server.arrived, ['ABCDEFGHIJ']);
    });
  });

  group('photos of the phone', () {
    late PhoneCopies copies;
    late Future<File> Function() lockBefore;
    late FakePhone phone;
    final told = <MethodCall>[];
    const folders = MethodChannel('keptbox/folders');

    setUp(() {
      copies = PhoneCopies.instance;
      PhoneCopies.instance = PhoneCopies()..place = (() async => dir);
      lockBefore = lockFile;
      lockFile = () async => File('${dir.path}/backup.lock');
      phone = FakePhone([for (final id in ['a', 'b']) MediaItem(id, '$id.mp4', () async => file(id, 'video of $id'))]);
      told.clear();
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(folders, (c) async {
        told.add(c);
        return null;
      });
    });
    tearDown(() {
      TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(folders, null);
      GoingUp.instance.forget(['a', 'b']);
      for (final x in [...Transfers.instance.items]) {
        Transfers.instance.done(x);
      }
      PhoneCopies.instance = copies;
      lockFile = lockBefore;
    });

    Future<String> sum(File f) => f.readAsString();
    const both = [(asset: 'a', album: 'camera'), (asset: 'b', album: 'camera')];
    List<bool?> ends() => [for (final c in told) if (c.method == 'runEnds') c.arguments['soon'] as bool?];

    Future<void> ended() async {
      server
        ..takes = 4
        ..away = 1;
      unawaited(sendByHand(server.api, 'root', both, phone: phone, sum: sum));
      await _until(() => Transfers.instance.items.any((x) => x.waiting));
      server
        ..down = false
        ..away = null;
      // The process is gone: its lock is nobody's, its list of what goes with it.
      RunLock.takeAway(await lockFile());
      GoingUp.instance.forget(['a', 'b']);
      startAgain();
    }

    test('Android is told while they go, and told when it is over; nothing stays written down', () async {
      expect(await sendByHand(server.api, 'root', both, phone: phone, sum: sum), isNull);
      expect([for (final c in told) c.method].where((m) => m.startsWith('run')), ['runBegins', 'runEnds']);
      expect(told.firstWhere((c) => c.method == 'runBegins').arguments, containsPair('byHand', true));
      expect(ends(), [false]);
      expect(await ByHand.instance.photos(), isEmpty);
      // A photo taken while they went asked for a run of its own in vain (2026-12-27).
      expect(told.last.method, 'meanwhile', reason: 'and only once Android knows what is left');
    });

    test('the app was swiped away: they go on, each from where it was', () async {
      await ended();
      await goOnByHand(server.api, 'root', phone: phone, sum: sum);
      expect(server.arrived, unorderedEquals(['video of a', 'video of b']));
      expect(server.begun.toSet(), hasLength(server.begun.length), reason: 'none was begun twice');
      expect(await ByHand.instance.photos(), isEmpty);
    });

    test('in the background a server that is away is not waited for: they stay written down, and Android tries again', () async {
      await ended();
      server.down = true;
      await goOnByHand(server.api, 'root', phone: phone, sum: sum, waits: false);
      expect(await ByHand.instance.photos(), unorderedEquals(both));
      expect(ends().last, true);
      server.down = false;
      await goOnByHand(server.api, 'root', phone: phone, sum: sum, waits: false);
      expect(server.arrived, unorderedEquals(['video of a', 'video of b']));
      expect(ends().last, false);
    });

    // The owner, 2026-12-23: chosen from the phone, in the album's plus menu.
    test('chosen for an album: the one backed up already goes in at once, the other once it has arrived', () async {
      await PhoneCopies.instance.writeReceipts({'known': (asset: 'a', size: 10)});
      expect(await phoneToAlbum(server.api, 'root', 'al1', [both.last], known: {'a'}, phone: phone, sum: sum), (added: 2, skipped: 0, why: null));
      expect(server.album, ['known', 'file0']);
      expect(server.arrived, ['video of b']);
      expect(await ByHand.instance.forAlbums(), isEmpty);
    });

    test('for an album, and the app was swiped away: it is in the album all the same', () async {
      server
        ..takes = 4
        ..away = 1;
      unawaited(phoneToAlbum(server.api, 'root', 'al1', both, phone: phone, sum: sum));
      await _until(() => Transfers.instance.items.any((x) => x.waiting));
      server
        ..down = false
        ..away = null;
      RunLock.takeAway(await lockFile());
      GoingUp.instance.forget(['a', 'b']);
      startAgain();
      await goOnByHand(server.api, 'root', phone: phone, sum: sum);
      expect(server.album, unorderedEquals([for (final f in server.files) f.id]));
      expect(server.files, hasLength(2));
      expect(await ByHand.instance.forAlbums(), isEmpty);
    });

    test('for an album, the last word of it lost: said again the next time, and nothing is sent twice', () async {
      server.albumAway = true;
      await phoneToAlbum(server.api, 'root', 'al1', both, phone: phone, sum: sum);
      expect(server.album, isEmpty);
      expect(await ByHand.instance.forAlbums(), {'al1': {'a', 'b'}});
      server
        ..down = false
        ..albumAway = false;
      startAgain();
      await goOnByHand(server.api, 'root', phone: phone, sum: sum);
      expect((server.album.length, server.files.length), (2, 2));
      expect(await ByHand.instance.forAlbums(), isEmpty);
    });

    test('for an album that is gone meanwhile, or cancelled: nothing of it stays to come back later', () async {
      server.noAlbum = true;
      await phoneToAlbum(server.api, 'root', 'al1', [both.first], phone: phone, sum: sum);
      expect(await ByHand.instance.forAlbums(), isEmpty);
      server.noAlbum = false;
      untilOnline = ({stop, most = Duration.zero}) => _until(stop!);
      server.away = 0;
      final how = phoneToAlbum(server.api, 'root', 'al1', [both.last], phone: phone, sum: sum);
      await _until(() => Transfers.instance.items.any((x) => x.waiting));
      Transfers.instance.cancelAll();
      expect((await how).why, 'Stopped');
      expect(await ByHand.instance.forAlbums(), isEmpty);
    });

    test('one put in the locked folder since does not go into the library', () async {
      await ended();
      phone.hiddenSince = {'a'};
      await goOnByHand(server.api, 'root', phone: phone, sum: sum);
      expect(server.arrived, ['video of b']);
      expect(await ByHand.instance.photos(), isEmpty);
    });

    test('cancelled, they do not come back', () async {
      untilOnline = ({stop, most = Duration.zero}) => _until(stop!);
      server.away = 0;
      final how = sendByHand(server.api, 'root', both, phone: phone, sum: sum);
      await _until(() => Transfers.instance.items.any((x) => x.waiting));
      Transfers.instance.cancelAll();
      expect(await how, 'Stopped');
      server
        ..down = false
        ..away = null;
      startAgain();
      await goOnByHand(server.api, 'root', phone: phone, sum: sum);
      expect(server.files, isEmpty);
    });

    test('what the background has sent meanwhile is not sent again by the app that waits behind it', () async {
      handLooks = const Duration(milliseconds: 5);
      addTearDown(() => handLooks = const Duration(seconds: 2));
      await ended();
      final background = RunLock(await lockFile())..take();
      final app = goOnByHand(server.api, 'root', phone: phone, sum: sum);
      await _until(() => Transfers.instance.items.any((x) => x.turn));
      final before = server.files.length;
      await ByHand.instance.dropPhotos({'a', 'b'});
      background.release();
      await app;
      expect(server.files.length, before);
    });
  });
}
