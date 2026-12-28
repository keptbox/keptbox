import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/album_state.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/patience.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart' show nothingThere;

/// A backup that is cut off or stands still (the owner, 2026-12-07): the app closed in the middle, a
/// connection that ended without a word. It must never seem to go on, never hold up the next, and go on by itself.
class _Phone implements Phone {
  _Phone(this.items);
  List<MediaItem> items;
  Set<String> done = {};
  final uploads = <String, String>{};
  int looked = 0; // how often it was looked through
  bool lineGoes = false;
  @override
  Future<bool> hasPermission() async => true;
  @override
  Future<bool> onWifi() async => true;
  @override
  Future<List<Album>> albums() async => [(looked++, Album('cam', 'Camera', () async => items, count: items.length)).$2];
  @override
  Future<Set<String>?> chosenAlbums() async => null;
  @override
  Future<Map<String, String>> albumDestinations() async => {};
  @override
  Future<Map<String, String>> locked(Api api) async => lineGoes ? throw ApiError(0, 'network', 'gone') : const {};
  @override
  Future<bool> isLocked(String asset) async => false;
  @override
  Future<Map<String, int>> sizes(List<String> ids) async => const {};
  @override
  Future<Set<String>> sent() async => {...done};
  @override
  Future<void> markSent(Set<String> ids) async => done = {...ids};
  @override
  Future<Map<String, String>> placeIds() async => {};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async {}
  @override
  Future<String?> upload(String key) async => uploads[key];
  @override
  Future<void> saveUpload(String key, String? at) async => at == null ? uploads.remove(key) : uploads[key] = at;
  @override
  Future<void> release() async {}
}

class _Folder implements FolderPhone {
  _Folder({this.hang, this.listing});
  final Completer<void>? hang, listing;
  @override
  Future<bool> onWifi() async => true;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async {
    listing?.complete();
    await hang?.future;
    return [FolderEntry('1', 'a.txt', 4, 1)];
  }

  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => throw const FileSystemException('not here');
  @override
  Future<Map<String, String>> seen() async => {};
  @override
  Future<void> saveSeen(Map<String, String> seen) async {}
  @override
  Future<Map<String, String>> placeIds() async => {};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async {}
  @override
  Future<String?> upload(String key) async => null;
  @override
  Future<void> saveUpload(String key, String? location) async {}
}

extension<T> on T {
  T also(void Function() work) {
    work();
    return this;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  HttpOverrides.global = null; // these talk to servers of their own, here
  late Directory dir;
  File lock() => File('${dir.path}/backup.lock');
  final usual = (Patience.still, Patience.usual, Patience.part, BackupMonitor.letGo);

  setUp(() {
    Notify.off = true;
    // Stop looks again after this long. Here that would be in the middle of a later test, whose run it would end:
    // those about it set their own.
    BackupMonitor.letGo = const Duration(hours: 1);
    dir = Directory.systemTemp.createTempSync('cut');
    lockFile = () async => lock();
    SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true});
  });
  tearDown(() {
    Patience.still = usual.$1;
    Patience.usual = usual.$2;
    Patience.part = usual.$3;
    BackupMonitor.letGo = usual.$4;
    dir.deleteSync(recursive: true);
  });

  MediaItem photo(String id, [int size = 5]) => MediaItem(id, '$id.jpg', () async => File('${dir.path}/$id')..writeAsBytesSync(List.generate(size, (i) => id.codeUnitAt(i % id.length))));

  /// What a run of an app that was killed leaves.
  Future<void> killed({bool asked = false}) async {
    lock().writeAsStringSync('999999 12345 abc');
    final p = await SharedPreferences.getInstance();
    await p.setString('camera-live', jsonEncode(LiveBackup(total: 100, done: 10, at: DateTime.now().millisecondsSinceEpoch)));
    await markRunOpen(DateTime.now());
    if (asked) await p.setStringList('backup-going-asked', const ['']);
  }

  Api quick([List<String>? sent]) => Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
        if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
        if (r.method == 'POST' && r.url.path.endsWith('/uploads')) {
          sent?.add(r.headers['Upload-Metadata'] ?? r.headers['upload-metadata'] ?? '');
          return http.Response('', 201, headers: {'kept-node-id': 'n'});
        }
        return http.Response('{}', 200);
      }));

  group('the lock', () {
    test('of a process that is gone counts for nothing, however fresh', () {
      lock().writeAsStringSync('999999 12345 abc');
      expect((RunLock.held(lock()), RunLock.left(lock())), (false, true));
      expect(RunLock(lock()).take(), true);
    });

    test('of a later process with the same number counts for nothing either', () {
      lock().writeAsStringSync('$pid 1 abc');
      expect(RunLock(lock()).take(), true);
    });

    test('of this process holds while it is touched, and not long after', () {
      RunLock(lock()).take();
      expect(RunLock(lock()).take(), false);
      lock().setLastModifiedSync(DateTime.now().subtract(const Duration(seconds: 25)));
      expect(RunLock(lock()).take(), true);
    });

    test('is not taken from a run that lives when the clock is set back', () {
      final run = RunLock(lock())..take();
      lock().setLastModifiedSync(DateTime.now().add(const Duration(hours: 2)));
      expect((RunLock(lock()).take(), RunLock.left(lock()), run.mine), (false, false, true));
      expect(run.touch(), true); // and from then on its time is right again
      expect(RunLock(lock()).take(), false);
      lock().setLastModifiedSync(DateTime.now().subtract(const Duration(seconds: 25)));
      expect(RunLock(lock()).take(), true);
    });

    test('taken over is not touched or removed by the run that had it', () {
      final old = RunLock(lock())..take();
      RunLock.takeAway(lock());
      final next = RunLock(lock());
      expect(next.take(), true);
      expect(old.touch(), false);
      old.release();
      expect(next.mine, true);
    });
  });

  // What it still wrote down after the lists were forgotten counted as sent for whoever signed in next: those photos
  // would never have been backed up.
  test('signing out waits for a run of the background task too, and leaves behind one that does not end', () async {
    final m = BackupMonitor.instance, other = RunLock(lock())..take();
    expect((m.running, m.live), (false, null), reason: 'this side knows nothing of it');
    var ended = false;
    unawaited(m.end().then((_) => ended = true));
    await Future<void>.delayed(const Duration(milliseconds: 300));
    expect(ended, false);
    expect(File('${lock().path}.stop').existsSync(), true, reason: 'and it is told to stop');
    other.release();
    await Future<void>.delayed(const Duration(milliseconds: 300));
    expect(ended, true);

    final deaf = RunLock(lock())..take();
    await m.end();
    expect(deaf.mine, false, reason: 'when it wakes it is not its turn any more');
  });

  test('a run that died with the app is not shown as going on', () async {
    await killed();
    final m = BackupMonitor();
    await m.refresh();
    expect(m.live, null);
    expect(m.photoState!.open, true);
  });

  test('after one that died the next begins at once, and everything goes', () async {
    await killed();
    final phone = _Phone([photo('a'), photo('b')]), sent = <String>[], m = BackupMonitor();
    await m.run(quick(sent), 'root', allFolders: true, phone: phone).timeout(const Duration(seconds: 3));
    expect(sent.length, 2);
    expect((await loadPhotoState())!.finished, true);
    expect(lock().existsSync(), false);
  });

  test('the pages are drawn a few times a second, not for every part of every file, and see how far it is', () async {
    final phone = _Phone([for (var i = 0; i < 80; i++) photo('p$i')]), m = BackupMonitor();
    var drawn = 0;
    m.addListener(() => drawn++);
    final watch = Stopwatch()..start();
    await m.run(quick([]), 'root', allFolders: true, phone: phone);
    expect(phone.done, hasLength(80));
    expect(drawn, lessThan(20 + watch.elapsedMilliseconds ~/ 250));
    final after = drawn;
    await Future<void>.delayed(const Duration(milliseconds: 400));
    expect(drawn, after, reason: 'nothing is left over to draw a run that is over');
  });

  test('one that someone asked for and that died is asked for again', () async {
    await killed(asked: true);
    expect(await BackupMonitor.asked(), (all: true, only: null));
    expect(await BackupMonitor.askedBefore(), true);
  });

  test('what a living run was asked for is not asked for again', () async {
    RunLock(lock()).take();
    await (await SharedPreferences.getInstance()).setStringList('backup-going-asked', const ['']);
    expect(await BackupMonitor.askedBefore(), false);
  });

  test('one that ended in order leaves nothing asked', () async {
    await BackupMonitor.runHere(quick(), _Phone([photo('a')]), 'root', allFolders: true);
    expect(await BackupMonitor.askedBefore(), false);
  });

  test('looked at again, the app goes on with one that was cut off', () async {
    await killed();
    final sent = <String>[];
    // The phone's own photos are not there in a test; that it begins and ends is what is seen.
    await BackupMonitor().goOn(quick(sent), 'root').catchError((_) {});
    expect(lock().existsSync(), false);
  });

  test('asked for from two places in the same moment, one run goes, and is not taken for one to end', () async {
    await killed(asked: true);
    final phone = _Phone([photo('a'), photo('b')]), sent = <String>[], m = BackupMonitor(), api = quick(sent);
    await Future.wait([m.run(api, 'root', phone: phone), m.run(api, 'root', phone: phone), m.run(api, 'root', phone: phone)]);
    for (var i = 0; i < 40 && m.running; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    expect(sent.length, 2);
    expect(((await loadPhotoState())!.stopped, (await loadPhotoState())!.finished), (null, true));
  });

  test('Stop holds: what waited behind the background run does not begin after it', () async {
    BackupMonitor.lookEvery = const Duration(milliseconds: 100);
    addTearDown(() => BackupMonitor.lookEvery = const Duration(seconds: 3));
    final background = RunLock(lock())..take();
    final p = await SharedPreferences.getInstance();
    await p.setString('camera-live', jsonEncode(LiveBackup(total: 9, done: 1, at: DateTime.now().millisecondsSinceEpoch)));
    final sent = <String>[], m = BackupMonitor();
    await m.run(quick(sent), 'root', phone: _Phone([photo('a')])); // the app was opened: it waits its turn
    await m.pause();
    expect(File('${lock().path}.stop').existsSync(), true);
    background.release();
    await p.remove('camera-live');
    await Future<void>.delayed(const Duration(milliseconds: 1500));
    expect(sent, isEmpty);
  });

  // Android's task was still waiting for the server when Stop was pressed. The line came back, and it began.
  test('Stop holds: a background task that was already on its way does not begin after it', () async {
    final began = DateTime.now(), sent = <String>[];
    await Future<void>.delayed(const Duration(milliseconds: 5));
    await BackupMonitor().pause();
    final r = await BackupMonitor.runHere(quick(sent), _Phone([photo('a')]), 'root', since: began);
    expect((r.stopped, sent.length, lock().existsSync()), ('paused', 0, false));
    expect((await loadPhotoState())?.open ?? false, false);
    // One that starts later has its own say, and so has the person.
    await Future<void>.delayed(const Duration(milliseconds: 5));
    await BackupMonitor.runHere(quick(sent), _Phone([photo('a')]), 'root', since: DateTime.now());
    expect(sent.length, 1);
    await BackupMonitor.runHere(quick(sent), _Phone([photo('b')]), 'root', allFolders: true);
    expect(sent.length, 2);
  });

  // With the network gone the background run said nothing for a minute, and the app began one of its own every
  // three seconds, each to find the lock taken.
  test('one in the background that says nothing goes on for as long as it has its lock', () async {
    BackupMonitor.lookEvery = const Duration(milliseconds: 50);
    addTearDown(() => BackupMonitor.lookEvery = const Duration(seconds: 3));
    final background = RunLock(lock())..take();
    final p = await SharedPreferences.getInstance();
    await p.setString('camera-live', jsonEncode(LiveBackup(total: 9, done: 4, at: DateTime.now().millisecondsSinceEpoch - 60000)));
    await markRunOpen(DateTime.now());
    final sent = <String>[], m = BackupMonitor();
    var begun = 0;
    m.addListener(() => begun += (m.live?.looking ?? false) ? 1 : 0);
    await m.run(quick(sent), 'root', phone: _Phone([photo('a')]));
    await Future<void>.delayed(const Duration(milliseconds: 400));
    expect((m.live?.done, m.live?.total, begun, sent.length), (4, 9, 0, 0));
    // It is over: what waited for it begins.
    await p.remove('camera-live');
    background.release();
    for (var i = 0; i < 40 && sent.isEmpty; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    expect(sent.length, 1);
  });

  // The owner, 2026-12-20: "Getting the backup ready" stayed. A run whose lock was taken ended without telling
  // Android, which kept the app alive, and its notification, for it.
  test('a run whose lock was taken still tells Android it ended', () async {
    final calls = <MethodCall>[];
    const channel = MethodChannel('keptbox/folders');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (c) async {
      calls.add(c);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (nothingThere(r.url) case final said?) return http.Response(said, 200);
      if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
      if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
      if (r.method == 'POST' && r.url.path.endsWith('/uploads')) {
        RunLock.takeAway(lock()); // another run takes over in the middle
        expect(RunLock(lock()).take(), true);
        return http.Response('', 201, headers: {'kept-node-id': 'n'});
      }
      return http.Response('{}', 200);
    }));
    final r = await BackupMonitor.runHere(api, _Phone([photo('a')]), 'root', allFolders: true);
    expect(r.taken, true);
    final begun = calls.where((c) => c.method == 'runBegins').toList();
    expect(begun, hasLength(1));
    final token = (begun.single.arguments as Map)['token'];
    expect([for (final c in calls) if (c.method == 'runEnds' && (c.arguments as Map)['token'] == token) 1], [1]); // the run of the test before may end during this one
  });

  // A photo taken while the app's own run went on asked Android for a run of its own in vain, and lay there for up to an hour (2026-12-27).
  test('after its own run, once Android knows what is left, the app has it look for what came meanwhile', () async {
    SharedPreferences.setMockInitialValues({enabledKey: true});
    final calls = <String>[];
    const channel = MethodChannel('keptbox/folders');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(channel, (c) async {
      if (const {'runBegins', 'runEnds', 'arm', 'meanwhile'}.contains(c.method)) calls.add(c.method);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await BackupMonitor().run(quick([]), 'root', phone: _Phone([photo('a')]), allFolders: true);
    await pumpEventQueue();
    expect(calls, ['runBegins', 'runEnds', 'arm', 'meanwhile']);
  });

  test('asked to look at all again: what the server lost is sent once more, and the week counts it', () async {
    SharedPreferences.setMockInitialValues({enabledKey: true, checkAgainKey: true});
    final phone = _Phone([photo('a'), photo('b')])..done = {'a', 'b'}; // sent by an older build: the server's id is not known
    await BackupMonitor.runHere(quick(), phone, 'root', allFolders: true);
    final p = await SharedPreferences.getInstance();
    expect(phone.done, {'a', 'b'});
    expect(p.getBool(checkAgainKey), isNull, reason: 'once');
    expect((jsonDecode(p.getString('camera-week')!) as Map)['sent'], 2);
  });

  group('away from the server (the owner, 2026-12-14 and 21)', () {
    late List<MethodCall> calls;
    void Function(MethodCall)? onCall;
    setUp(() {
      calls = [];
      onCall = null;
      const channel = MethodChannel('keptbox/folders');
      final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
      messenger.setMockMethodCallHandler(channel, (c) async {
        calls.add(c);
        onCall?.call(c);
        return null;
      });
      addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    });
    List<MethodCall> of(String method) => [for (final c in calls) if (c.method == method) c];

    test('nothing is looked through and no notification is asked for; there again, it goes', () async {
      final phone = _Phone([photo('a'), photo('b')]), sent = <String>[], m = BackupMonitor(), api = quick(sent);
      var there = false;
      m.reaches = () async => there;
      await m.run(api, 'root', phone: phone, allFolders: true);
      expect((phone.looked, m.running, lock().existsSync(), of('runBegins').length), (0, false, false, 0), reason: 'no run, no lock, no notification');
      expect(((await loadLast())!.$2.stopped, await BackupMonitor.askedBefore()), ('unreachable', true), reason: 'said, and still asked for');
      expect((of('runEnds').single.arguments as Map)['soon'], true, reason: 'Android looks again by itself, should the app be closed');
      m.reached();
      for (var i = 0; i < 40 && sent.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      expect(sent, isEmpty, reason: 'still away: it waits on');
      there = true;
      m.reached();
      for (var i = 0; i < 40 && (sent.length < 2 || m.running); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      expect((sent.length, await BackupMonitor.askedBefore(), (await loadLast())!.$2.stopped), (2, false, null));
      m.reached();
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(phone.looked, 1, reason: 'once'); // by this phone: a run an earlier test left waiting may begin here too
    });

    test('Stop meanwhile holds: it does not begin when the server is there again', () async {
      final sent = <String>[], m = BackupMonitor()..reaches = () async => false;
      await m.run(quick(sent), 'root', phone: _Phone([photo('a')]), allFolders: true);
      await m.pause();
      m
        ..reaches = (() async => true)
        ..reached();
      await Future<void>.delayed(const Duration(milliseconds: 300));
      expect((sent.length, await BackupMonitor.askedBefore()), (0, false));
      expect((of('runEnds').last.arguments as Map)['soon'], isNot(true), reason: 'nor does Android try it again');
    });

    // Stop at any moment of it: while the server is asked, and at each step of writing down that it did not answer.
    for (final at in ['asked', 'said', 'told']) {
      test('Stop when the server is $at: at once, and for good', () async {
        final sent = <String>[], m = BackupMonitor(), asking = Completer<void>(), answer = Completer<bool>();
        Future<void>? stop;
        m.reaches = () {
          asking.complete();
          return answer.future;
        };
        if (at == 'told') onCall = (c) => c.method == 'runEnds' ? stop ??= m.pause() : null;
        final run = m.run(quick(sent), 'root', phone: _Phone([photo('a')]), allFolders: true);
        await asking.future;
        expect(await BackupMonitor.askedBefore(), true, reason: 'the app may be ended now: it is still written down');
        if (at == 'asked') stop = m.pause(); // no answer ever comes
        if (at != 'asked') answer.complete(false);
        if (at == 'said') {
          await Future<void>.delayed(Duration.zero);
          stop = m.pause();
        }
        await run.timeout(const Duration(seconds: 3));
        await stop;
        onCall = null;
        expect((of('runEnds').last.arguments as Map)['soon'], isNot(true), reason: 'Android does not try it again');
        m
          ..reaches = (() async => true)
          ..reached();
        await Future<void>.delayed(const Duration(milliseconds: 300));
        expect((sent.length, m.running, await BackupMonitor.askedBefore()), (0, false, false));
      });
    }

    test('another press while the server is asked is not lost', () async {
      final sent = <String>[], m = BackupMonitor(), asking = Completer<void>(), api = quick(sent), phone = _Phone([photo('a')]);
      m.reaches = () {
        if (asking.isCompleted) return Future.value(true);
        asking.complete();
        return Completer<bool>().future;
      };
      final run = m.run(api, 'root', phone: phone, allFolders: true);
      await asking.future;
      await m.run(api, 'root', phone: phone, allFolders: true);
      await run.timeout(const Duration(seconds: 3));
      for (var i = 0; i < 40 && (sent.isEmpty || m.running); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      expect((sent.length, await BackupMonitor.askedBefore()), (1, false));
    });

    test('the line goes while it looks: its notification goes too, and it is tried again', () async {
      final gone = <int>[];
      Notify.cleared = gone.add;
      addTearDown(() => Notify.cleared = null);
      final phone = _Phone([photo('a')])..lineGoes = true;
      await expectLater(BackupMonitor.runHere(quick(), phone, 'root', allFolders: true), throwsA(isA<ApiError>()));
      expect(of('runBegins'), hasLength(1));
      expect((of('runEnds').single.arguments as Map)['soon'], true);
      expect(gone, [1]);
      expect(await BackupMonitor.askedBefore(), true, reason: 'what was asked for by hand stays asked for');
    });
  });

  test('one in the background that has said nothing yet counts too', () async {
    RunLock(lock()).take();
    final m = BackupMonitor();
    await m.refresh();
    expect(m.running, true);
  });

  group('a connection that says nothing', () {
    late HttpServer server;
    late bool hangs, listHangs;
    late int parts, broken;
    final held = <HttpRequest>[];
    setUp(() async {
      hangs = true;
      listHangs = false;
      parts = broken = 0;
      held.clear();
      server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((r) async {
        final path = r.uri.path, res = r.response;
        if (nothingThere(r.uri) case final said?) {
          res.write(said);
        } else if (path.endsWith('/children')) {
          if (listHangs) return held.add(r);
          res.write(jsonEncode(r.method == 'POST' ? {'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1} : {'items': []}));
        } else if (r.method == 'POST') {
          res.statusCode = 201;
          res.headers.set('location', '/api/v1/uploads/u');
        } else if (r.method == 'HEAD') {
          res.headers
            ..set('upload-offset', '0')
            ..set('upload-length', '5');
        } else if (r.method == 'PATCH') {
          parts++;
          if (hangs) return held.add(r); // no answer, ever
          await r.drain<void>();
          if (broken-- > 0) {
            res.statusCode = 502;
            await res.close();
            return;
          }
          res.statusCode = 204;
          res.headers
            ..set('upload-offset', '5')
            ..set('kept-node-id', 'n');
        }
        await res.close();
      });
    });
    tearDown(() => server.close(force: true));
    Api api() => Api('http://127.0.0.1:${server.port}', token: 't')..wait = (_) async {};

    test('while the server is away the run says so, shows no speed, and does not count that time as slow', () async {
      hangs = false;
      broken = 2;
      final said = <LiveBackup>[];
      final r = await BackupMonitor.runHere(api()..wait = (_) => Future.delayed(const Duration(milliseconds: 700)), _Phone([photo('a')]), 'root', onLive: (l) => said.add(LiveBackup.fromJson(jsonDecode(jsonEncode(l)))));
      expect((r.sent, r.stopped, parts), (1, null, 3));
      final states = [for (final l in said) l.away], from = states.indexOf(true);
      expect(from, isNot(-1), reason: 'said while it waits');
      expect(said[from].speed, 0);
      expect(states.last, false, reason: 'and no longer once it goes on');
      expect([for (final l in said.skip(from)) l.speed], everyElement(0), reason: 'less than a second of sending: the wait is not in it');
    });

    test('Stop ends it at once, not after the part that never ends', () async {
      final m = BackupMonitor(), phone = _Phone([photo('a')]);
      final run = m.run(api(), 'root', allFolders: true, phone: phone);
      while (parts == 0) {
        await Future<void>.delayed(const Duration(milliseconds: 20));
      }
      final since = Stopwatch()..start();
      await m.pause();
      await run;
      expect(since.elapsed, lessThan(const Duration(seconds: 2)));
      expect((m.running, (await loadPhotoState())!.paused), (false, true));
      expect(phone.uploads, isNotEmpty, reason: 'what went stays on the server, to go on from');
    });

    test('Stop ends any request of it, as one for a list', () async {
      listHangs = true;
      final m = BackupMonitor(), run = m.run(api(), 'root', allFolders: true, phone: _Phone([photo('a')]));
      while (held.isEmpty) {
        await Future<void>.delayed(const Duration(milliseconds: 20));
      }
      final since = Stopwatch()..start();
      await m.pause();
      await run;
      expect(since.elapsed, lessThan(const Duration(seconds: 2)));
      expect((await loadPhotoState())!.stopped, 'paused', reason: 'stopped by the person, not "offline"');
    });

    test('given up after a while and sent again, the file arrives', () async {
      Patience.still = Patience.part = const Duration(milliseconds: 600);
      final run = BackupMonitor.runHere(api(), _Phone([photo('a')]), 'root');
      while (parts == 0) {
        await Future<void>.delayed(const Duration(milliseconds: 20));
      }
      hangs = false;
      final r = await run.timeout(const Duration(seconds: 5));
      expect((r.sent, r.stopped, parts), (1, null, 2));
    });

    test('a slow line is not a dead one: a part that still moves is waited for', () async {
      Patience.still = const Duration(milliseconds: 700);
      hangs = false;
      server.close(force: true);
      // Takes the body a little at a time, for longer in all than it may stand still.
      final slow = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
      const size = 24 << 20;
      slow.listen((s) {
        var got = 0;
        late StreamSubscription<List<int>> sub;
        sub = s.listen((d) {
          got += d.length;
          if (got >= size) {
            s.write('HTTP/1.1 200 OK\r\ncontent-length: 0\r\n\r\n');
          } else {
            sub.pause(Future<void>.delayed(Duration(milliseconds: d.length * 2000 ~/ size)));
          }
        }, onError: (_) {});
      });
      final watch = Stopwatch()..start();
      final res = await Patience.held(Patience(), () => PatientClient(lineClient()).patch(Uri.parse('http://127.0.0.1:${slow.port}/x'), body: List.filled(size, 1)));
      expect(res.statusCode, 200);
      expect(watch.elapsed, greaterThan(Patience.still));
      await slow.close();
    });

    test('a request outside a backup is waited for as before', () async {
      Patience.usual = Patience.still = const Duration(milliseconds: 200);
      final quiet = HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      final s = await quiet;
      s.listen((r) async {
        await Future<void>.delayed(const Duration(milliseconds: 900));
        await r.response.close();
      });
      expect((await PatientClient(lineClient()).get(Uri.parse('http://127.0.0.1:${s.port}/'))).statusCode, 200);
      await expectLater(Patience.held(Patience(), () => PatientClient(lineClient()).get(Uri.parse('http://127.0.0.1:${s.port}/'))), throwsA(isA<http.ClientException>()));
      await s.close(force: true);
    });
  });

  group('a line that comes and goes', () {
    /// Loses the first [lost] requests that [which] says.
    (Api, List<String>) shaky(int lost, bool Function(http.Request) which) {
      final seen = <String>[], good = quick(seen);
      return (
        Api('https://k', token: 't', client: MockClient((r) async {
          if (nothingThere(r.url) case final said?) return http.Response(said, 200);
          if (which(r) && lost-- > 0) throw http.ClientException('lost');
          if (r.url.path.endsWith('/uploads')) return http.Response('', 201, headers: {'kept-node-id': 'n'}).also(() => seen.add('up'));
          if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
          return http.Response(jsonEncode({'items': []}), 200);
        }))..wait = good.wait = (_) async {},
        seen
      );
    }

    test('a small request that is lost is asked again, and the run goes on', () async {
      for (final which in <bool Function(http.Request)>[
        (r) => r.method == 'GET',
        (r) => r.method == 'POST' && r.url.path.endsWith('/children'),
        (r) => r.url.path.endsWith('/uploads'),
      ]) {
        final (api, sent) = shaky(2, which);
        final away = <bool>[];
        final r = await BackupMonitor.runHere(api, _Phone([photo('a')]), 'root', onLive: (l) => away.add(l.away));
        expect((r.sent, r.stopped, sent.length), (1, null, 1));
        expect((away.contains(true), away.last), (true, false), reason: 'said while it was asked again (ADR 0067)');
      }
    });

    test('an empty file is never asked for twice: it would be there twice', () async {
      final (api, sent) = shaky(1, (r) => r.url.path.endsWith('/uploads'));
      final r = await BackupMonitor.runHere(api, _Phone([photo('a', 0)]), 'root');
      expect((r.sent, sent.length, r.offline), (0, 0, true), reason: 'stopped: ${r.stopped}, elsewhere: ${r.elsewhere}, failed: ${r.failed}, left: ${r.left}');
    });

    test('gone for good, the run ends, and what was asked for by hand stays asked for', () async {
      final (api, _) = shaky(1 << 30, (r) => true);
      final r = await BackupMonitor.runHere(api, _Phone([photo('a')]), 'root', allFolders: true);
      expect((r.offline, r.sent), (true, 0));
      expect(await BackupMonitor.asked(), (all: true, only: null));
    });

    test('outside a backup the person hears at once', () async {
      var asked = 0;
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        asked++;
        throw http.ClientException('lost');
      }));
      await expectLater(api.children('root'), throwsA(isA<ApiError>()));
      expect(asked, 1);
    });

    test('in the background the server is looked for a few times before it counts as away', () async {
      var asked = 0;
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      server.listen((r) {
        r.response.statusCode = ++asked < 3 ? 500 : 200;
        r.response.write('{"status":"ok"}');
        r.response.close();
      });
      final api = Api('http://127.0.0.1:${server.port}', token: 't');
      expect((await Connection.load(api, wait: (_) async {})).unreachable, true);
      asked = 0;
      expect((await Connection.load(api, patient: true, wait: (_) async {})).unreachable, false);
      await server.close(force: true);
    });
  });

  test('a file the server still holds for the run before is waited for, not counted as failed', () async {
    var held = 3;
    final api = Api('https://k', token: 't', client: MockClient((r) async {
      if (nothingThere(r.url) case final said?) return http.Response(said, 200);
      if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
      if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
      if (r.method == 'HEAD') return http.Response('', 200, headers: {'upload-offset': '0', 'upload-length': '5'});
      if (r.method == 'PATCH') return held-- > 0 ? http.Response('', 423) : http.Response('', 204, headers: {'upload-offset': '5', 'kept-node-id': 'n'});
      return http.Response('', 201, headers: {'location': '/api/v1/uploads/u'});
    }))..wait = (_) async {};
    final done = await BackupMonitor.runHere(api, _Phone([photo('a')]), 'root');
    expect((done.sent, done.failed), (1, 0));
    held = 1000; // it never lets go: that file waits for the next run, and the run is not over for it
    final r = await BackupMonitor.runHere(api, _Phone([photo('b')]), 'root');
    expect((r.sent, r.failed, r.stopped), (0, 1, null));
  });

  group('a run that does not answer', () {
    late Completer<File?> never;
    late BackupMonitor m;
    late _Phone stuck;
    late Future<void> old;
    setUp(() async {
      BackupMonitor.letGo = const Duration(milliseconds: 400);
      never = Completer();
      m = BackupMonitor();
      stuck = _Phone([MediaItem('x', 'x.jpg', () => never.future), MediaItem('y', 'y.jpg', () => never.future)]);
      old = m.run(quick(), 'root', allFolders: true, phone: stuck);
      while (m.live == null || m.live!.looking) {
        await Future<void>.delayed(const Duration(milliseconds: 20));
      }
    });

    test('is left behind after Stop, and stays stopped', () async {
      await m.pause();
      await Future<void>.delayed(const Duration(milliseconds: 900));
      expect(m.running, false);
      expect(lock().existsSync(), false);
      final state = (await loadPhotoState())!;
      expect((state.paused, state.left), (true, 2));
      expect(await BackupMonitor.askedBefore(), false);
    });

    test('is left behind when Back up now is pressed, and the new one goes; what wakes later writes nothing', () async {
      final sent = <String>[];
      final good = _Phone([photo('a'), photo('b')]);
      await m.run(quick(sent), 'root', allFolders: true, phone: good);
      for (var i = 0; i < 100 && (sent.length < 2 || m.running); i++) {
        await Future<void>.delayed(const Duration(milliseconds: 50));
      }
      expect(sent.length, 2);
      final before = jsonEncode([(await loadPhotoState())!.left, (await loadPhotoState())!.stopped, (await loadLast())!.$2.sent]);
      final mine = RunLock(lock())..take(); // another run is going on when the old one wakes
      never.complete(File('${dir.path}/late')..writeAsStringSync('late'));
      await old;
      expect(mine.mine, true, reason: 'the lock of another run is not its to remove');
      expect(jsonEncode([(await loadPhotoState())!.left, (await loadPhotoState())!.stopped, (await loadLast())!.$2.sent]), before);
    });
  });

  group('folders', () {
    setUp(() async {
      SharedPreferences.setMockInitialValues({});
      await addFolder(PickedFolder('a', 'WhatsApp'));
      await foldersRan(await watchedFolders(), DateTime.now());
    });
    Future<WatchedFolder> folder() async => (await watchedFolders()).single;

    test('cut off in the middle say so, and go on before their time', () async {
      final hang = Completer<void>();
      expect((await folder()).due(DateTime.now()), false);
      final listing = Completer<void>(), run = BackupMonitor.runHere(quick(), _Phone([]), 'root', allFolders: true, folderPhone: _Folder(hang: hang, listing: listing));
      await listing.future;
      // As it stands when the app is killed now.
      final f = await folder();
      expect((f.unfinished, f.goesOn, f.due(DateTime.now())), (true, true, true));
      hang.complete();
      await run;
    });

    test('stopped by the person wait for their time', () async {
      var asked = 0;
      await BackupMonitor.runHere(quick(), _Phone([]), 'root', allFolders: true, folderPhone: _Folder(), stop: () => asked++ > 0);
      final f = await folder();
      expect((f.unfinished, f.goesOn, f.due(DateTime.now())), (true, false, false));
    });

    test('cut off by the connection go on by themselves', () async {
      final gone = Api('https://k', token: 't', client: MockClient((r) async => throw const SocketException('gone')))..wait = (_) async {};
      await BackupMonitor.runHere(gone, _Phone([]), 'root', allFolders: true, folderPhone: _Folder());
      expect((await folder()).goesOn, true);
    });
  });

  // Three videos Android could not measure were in the phone's camera folder, and never went.
  test('what the phone could not measure is in the list too, whenever it came', () {
    final asked = RealPhone.newestFirst.childMap();
    for (final kind in ['image', 'video']) {
      expect((asked[kind]['size']['ignoreSize'], asked[kind]['duration']['allowNullable']), (true, true), reason: kind);
      expect(asked[kind]['duration']['max'], lessThan(1 << 31), reason: 'the plugin takes no more, and lists nothing');
    }
    expect(asked['createDate']['ignore'], true);
  });

  test('stopped by the person, then a run that was cut off: it goes on, also at no set time', () {
    final at = DateTime(2026, 12, 7, 10), now = DateTime(2026, 12, 7, 10, 5);
    final cut = PhotoState(at: at, left: 5, stopped: 'paused', open: true), stopped = PhotoState(at: at, left: 5, stopped: 'paused');
    bool wanted(PhotoState s, {BackupTiming? timing}) => photosWanted(cameraOn: true, timing: timing, ranAt: at, newPhoto: false, state: s, now: now, charging: false, wifi: true);
    expect((wanted(cut), wanted(stopped)), (true, false));
    expect(wanted(cut, timing: const BackupTiming(hours: 24)), true);
    expect(photosLeft(cut), true);
  });
}
