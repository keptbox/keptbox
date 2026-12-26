import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox_folders/keptbox_folders.dart' show PickedFolder;
import 'package:keptbox/folder_backup.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/network_wait.dart';
import 'package:keptbox/local_copy.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart' show LiveFile, BackupResult, BackupTiming, PhotoState;
import 'package:keptbox/chores.dart';
import 'package:keptbox/waits.dart';
import 'package:keptbox/phone.dart' show albumsKey, cameraTimingKey, chargingKey, enabledKey, photosRanKey, saveLast, savePhotoState;
import 'package:keptbox/notify.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/pool.dart';
import 'package:keptbox/share_in.dart' show platform;
import 'package:keptbox/screens/shell.dart' show TransferBar;
import 'package:keptbox/screens/home.dart' show BackupLine;
import 'package:keptbox/screens/transfers_screen.dart';
import 'package:keptbox/transfers.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show PopupWatch;
import 'package:shared_preferences/shared_preferences.dart';

void main() {
  test('while something goes the phone is asked to keep the app alive, and let go when nothing does', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final asked = <bool>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      if (c.method == 'keepWorking') asked.add(c.arguments['on'] as bool);
      return null;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    final t = Transfers.instance;
    final a = t.track('big.mkv', 100), b = t.track('other.mkv', 100);
    t.done(a);
    expect(asked, [true], reason: 'one still goes');
    t.done(b);
    expect(asked, [true, false]);
  });

  test('between two files of many it is not let go of: out of sight it could not be asked for again', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final asked = <bool>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      if (c.method == 'keepWorking') asked.add(c.arguments['on'] as bool);
      return null;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    final t = Transfers.instance;
    await t.queue(['a', 'b', 'c'], 1, (name) async {
      final x = t.track(name, 10);
      await Future<void>.delayed(const Duration(milliseconds: 5));
      t.done(x);
      await Future<void>.delayed(const Duration(milliseconds: 5));
    });
    expect(asked, [true, false]);
  });

  test('the kept-alive notification starts with what goes, and a vault file never by its name', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final calls = <Map>[];
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      if (c.method == 'keepWorking') calls.add(Map.of(c.arguments as Map));
      return null;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    final t = Transfers.instance;
    final a = t.track('diary-2026.pdf', 100, vault: true);
    expect(calls, hasLength(1));
    expect(calls.single['on'], isTrue);
    expect(calls.single['text'], 'Vault file', reason: 'the name stays in the vault');
    expect(calls.single['title'], startsWith('Uploading'), reason: 'not the bare app name (2026-12-06)');
    expect(calls.toString(), isNot(contains('diary')));
    t.done(a);
    expect(calls.last['on'], isFalse);
    final b = t.track('holiday.mp4', 100);
    expect(calls.last['text'], 'holiday.mp4');
    t.done(b);
  });

  test('progress in notifications is on unless turned off, and the choice is kept', () async {
    SharedPreferences.setMockInitialValues({});
    expect(await Notify.progressWanted(), isTrue);
    await Notify.setProgressWanted(false);
    expect(await Notify.progressWanted(), isFalse);
    expect((await SharedPreferences.getInstance()).getBool(progressKey), isFalse);
    await Notify.setProgressWanted(true);
  });

  test('a file goes to another app through the app\'s own way, with its kind, and says when none opens it', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final calls = <MethodCall>[];
    var answer = true;
    TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, (c) async {
      calls.add(c);
      return answer;
    });
    addTearDown(() => TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger.setMockMethodCallHandler(platform, null));
    expect(await openOutside(File('/data/cache/files/a/photo.jpg'), mime: 'image/jpeg'), isTrue);
    expect(calls.single.method, 'openFile');
    expect(calls.single.arguments, {'path': '/data/cache/files/a/photo.jpg', 'mime': 'image/jpeg', 'allowText': 'Allow KeptBox to install apps, then open the file again.'});
    answer = false;
    expect(await openOutside(File('/x.unknown')), isFalse);
  });

  test('thousands chosen at once are counted as waiting, start a few at a time, and the waiting ones can be let go', () async {
    final t = Transfers.instance;
    final started = <int>[], gates = <Completer<void>>[];
    final run = t.queue(List.generate(1000, (i) => i), 3, (i) async {
      started.add(i);
      final c = Completer<void>();
      gates.add(c);
      await c.future;
    });
    await Future<void>.delayed(Duration.zero);
    expect(started, [0, 1, 2]);
    expect(t.queued, 997, reason: 'said at once, not as they come');
    gates.first.complete();
    await Future<void>.delayed(Duration.zero);
    expect(t.queued, 996);
    t.cancelQueue();
    expect(t.queued, 0);
    for (final g in gates) {
      if (!g.isCompleted) g.complete();
    }
    await run;
    expect(started.length, 4, reason: 'none started after the waiting ones were let go');
    expect(t.queued, 0);
  });

  setUp(() => Notify.off = true);
  tearDown(() {
    for (final x in [...Transfers.instance.items]) {
      Transfers.instance.done(x);
    }
  });

  test('what goes elsewhere is tracked, stopped all at once, and gone when done', () {
    final t = Transfers.instance;
    final a = t.track('a.mp4', 100), b = t.track('secret.pdf', 50, vault: true);
    t.update(a, 40);
    expect((a.fraction, t.items.length), (.4, 2));
    t.cancelAll();
    expect([a.cancelled, b.cancelled], [true, true]);
    t.done(a);
    t.done(b);
    expect(t.busy, false);
  });

  testWidgets('the list shows uploads and downloads apart, and cancels one or all', (tester) async {
    final t = Transfers.instance;
    final up = t.track('holiday.mp4', 2000), vault = t.track('diary.txt', 10, vault: true), down = t.track('song.mp3', 30, up: false);
    t.update(up, 1000);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const TransfersScreen()));
    expect(find.text('holiday.mp4'), findsOneWidget);
    expect(find.text('50 %'), findsOneWidget);
    expect(find.text('diary.txt'), findsOneWidget, reason: 'the app is open: its own list may name it');
    expect(find.text('song.mp3'), findsNothing, reason: 'on the other tab');
    await tester.tap(find.text('Download'));
    await tester.pumpAndSettle();
    expect(find.text('song.mp3'), findsOneWidget);
    await tester.tap(find.byTooltip('Cancel')); // on the row itself, no menu in between
    await tester.pumpAndSettle();
    expect(down.cancelled, true);
    await tester.tap(find.byTooltip('More actions').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel all'));
    expect([up.cancelled, vault.cancelled], [true, true]);
  });

  test('old copies made to open or send a file are let go, new ones stay', () async {
    final tmp = await Directory.systemTemp.createTemp('kb');
    addTearDown(() => tmp.delete(recursive: true));
    final t = Transfers()..temporary = () async => tmp;
    final old = Directory('${tmp.path}/files/a-1')..createSync(recursive: true);
    File('${old.path}/a.pdf').writeAsStringSync('x');
    final fresh = Directory('${tmp.path}/files/b-1')..createSync(recursive: true);
    await t.prune(after: Duration.zero);
    expect(old.existsSync(), false);
    expect(fresh.existsSync(), false, reason: 'with no grace at all, everything goes');
    final kept = Directory('${tmp.path}/files/c-1')..createSync(recursive: true);
    await t.prune();
    expect(kept.existsSync(), true);
  });

  group('stopping and going on', () {
    late Directory tmp;
    late Transfers t;
    final file = Node('f1', 'film.mp4', false, 10, 'video/mp4', 1, 0);

    setUp(() async {
      tmp = await Directory.systemTemp.createTemp('kb');
      t = Transfers()..temporary = () async => tmp;
    });
    tearDown(() => tmp.delete(recursive: true));

    test('a paused download waits, and whoever asked gets the file when it goes on', () async {
      final api = _Held();
      var got = false;
      final going = t.fetch(api, file).then((f) {
        got = true;
        return f;
      });
      await _until(() => api.tries == 1);
      final item = t.items.single;
      expect(item.canPause, true);
      t.pause(item);
      expect((item.paused, item.running), (true, false));
      api.tick();
      await _until(() => api.looked == 1);
      await pumpEventQueue();
      expect(got, false);
      expect(t.items, [item]);
      expect(t.busy, true);
      expect(api.tries, 1);

      t.resume(item);
      await _until(() => api.tries == 2);
      api.finish = true;
      api.tick();
      expect((await going).path, endsWith('film.mp4'));
      expect(t.items, isEmpty);
    });

    test('a paused one can be cancelled, and its bytes go with it', () async {
      final api = _Held();
      final going = t.fetch(api, file);
      await _until(() => api.tries == 1);
      final item = t.items.single;
      final part = File('${tmp.path}/files/f1-1/film.mp4.part')..writeAsStringSync('half');
      t.pause(item);
      api.tick();
      await _until(() => api.looked == 1);
      await pumpEventQueue();
      expect(part.existsSync(), true, reason: 'kept to go on with');
      t.cancel(item);
      await expectLater(going, throwsA(isA<Cancelled>()));
      expect(t.items, isEmpty);
      expect(part.existsSync(), false);
    });

    test('taken back before the work noticed, it simply goes on', () async {
      final api = _Held();
      final going = t.fetch(api, file);
      await _until(() => api.tries == 1);
      final item = t.items.single;
      t.pause(item);
      t.resume(item);
      api.finish = true;
      api.tick();
      await going;
      expect(api.tries, 1);
    });

    test('one that fails says so at once, stays listed, holds nothing up, and can go again', () async {
      final api = _Held()..fail = true;
      final going = t.fetch(api, file);
      await _until(() => api.tries == 1);
      final item = t.items.single;
      api.tick();
      await expectLater(going, throwsA(isA<ApiError>()));
      expect((item.failed, item.canRetry, item.error), (true, true, 'broken'));
      expect(t.busy, false);

      api.fail = false;
      api.finish = true;
      t.retry(item);
      await _until(() => api.tries == 2);
      api.tick();
      await _until(() => t.items.isEmpty);
    });

    test('out of reach, it waits for the network and goes on by itself, not failed (K1112)', () async {
      final net = Completer<void>(), before = untilOnline;
      var waited = 0;
      untilOnline = ({bool Function()? stop, Duration most = const Duration(seconds: 15)}) async {
        waited++;
        await net.future;
      };
      addTearDown(() => untilOnline = before);
      final api = _Held()..away = true;
      final going = t.fetch(api, file);
      await _until(() => api.tries == 1);
      final item = t.items.single;
      api.tick();
      await _until(() => item.waiting);
      expect((item.failed, item.running, waited), (false, true, 1), reason: 'waiting, not failed');
      api.away = false;
      api.finish = true;
      net.complete();
      await _until(() => api.tries == 2);
      api.tick();
      expect((await going).path, endsWith('film.mp4'));
      expect(t.items, isEmpty);
    });

    test('what waits for the network and what fails at once (K1112)', () {
      expect(unreachable(ApiError(0, 'network', '')), true);
      expect(unreachable(const SocketException('no route')), true);
      expect(unreachable(http.ClientException('reset')), true);
      // A proxy in front of a server that is restarting.
      expect(unreachable(ApiError(502, 'http_error', '')), true);
      expect(unreachable(ApiError(503, 'http_error', '')), true);
      expect(unreachable(ApiError(504, 'http_error', '')), true);
      // The server's own refusals, and what another try would not mend.
      expect(unreachable(ApiError(503, 'storage_offline', '')), false);
      expect(unreachable(ApiError(500, 'internal', '')), false);
      expect(unreachable(ApiError(404, 'not_found', '')), false);
      expect(unreachable(ApiError(0, 'tls', '')), false);
      expect(unreachable(ApiError(0, 'incomplete', '')), false);
    });

    test('one that failed goes away by hand, and asking for the file again replaces it', () async {
      final api = _Held()..fail = true;
      final first = t.fetch(api, file);
      await _until(() => api.tries == 1);
      api.tick();
      await expectLater(first, throwsA(isA<ApiError>()));
      t.cancel(t.items.single);
      await _until(() => t.items.isEmpty);

      final second = t.fetch(api, file);
      await _until(() => api.tries == 2);
      api.tick();
      await expectLater(second, throwsA(isA<ApiError>()));
      api.fail = false;
      final third = t.fetch(api, file);
      await _until(() => api.tries == 3);
      expect(t.items.length, 1);
      api.finish = true;
      api.tick();
      await third;
    });

    test('what is vault work or read from another app cannot be paused', () {
      final item = t.track('x', 10, vault: true);
      t.pause(item);
      expect(item.paused, false);
      t.done(item);
    });

    group('an upload', () {
      late List<http.Request> seen;
      var parts = 0, failAt = -1;
      Completer<void>? hold;
      Api server() => Api('https://k', token: 't', client: MockClient((r) async {
            seen.add(r);
            switch (r.method) {
              case 'POST':
                return http.Response('', 201, headers: {'location': '/uploads/u1'});
              case 'HEAD':
                return http.Response('', 200, headers: {'upload-length': '12', 'upload-offset': '6'});
              case 'PATCH':
                final part = parts++;
                if (part == failAt) return http.Response('{"error":{"code":"refused","message":"refused"}}', 403);
                await hold?.future;
                if (hold != null && part == 0) return http.Response('', 204, headers: {'upload-offset': '6'});
                return http.Response('', 204, headers: {'upload-offset': '12', 'kept-node-id': 'n1'});
              default:
                return http.Response('', 204);
            }
          }));

      setUp(() {
        seen = [];
        parts = 0;
        failAt = -1;
        hold = null;
      });

      Future<File> source() async => File('${tmp.path}/up.bin')..writeAsBytesSync(List.filled(12, 1));

      test('paused keeps what the server has, and goes on from there', () async {
        final f = await source();
        hold = Completer();
        final going = t.upload(server(), f, 'root', name: 'up.bin');
        await _until(() => parts == 1);
        final item = t.items.single;
        t.pause(item);
        hold!.complete(); // the part under way arrives; the next is not sent
        await Future<void>.delayed(const Duration(milliseconds: 50));
        expect(parts, 1);
        expect(seen.where((r) => r.method == 'DELETE'), isEmpty);
        expect(t.items, [item]);
        t.resume(item);
        await going;
        expect(t.items, isEmpty);
        expect(seen.where((r) => r.method == 'HEAD'), hasLength(1));
        expect(seen.where((r) => r.method == 'POST'), hasLength(1));
        expect(seen.where((r) => r.method == 'DELETE'), isEmpty);
      });

      test('a failed one keeps its temporary file for the retry, and drops it with the server\'s part when given up', () async {
        final f = await source();
        failAt = 0;
        await expectLater(t.upload(server(), f, 'root', name: 'up.bin', removeAfter: true), throwsA(isA<ApiError>()));
        final item = t.items.single;
        expect(item.failed, true);
        expect(f.existsSync(), true);
        t.cancel(item);
        await _until(() => !f.existsSync());
        expect(t.items, isEmpty);
        expect(seen.where((r) => r.method == 'DELETE').single.url.path, endsWith('/uploads/u1'));
      });

      test('retried, it asks the server how far it got', () async {
        final f = await source();
        failAt = 0;
        await expectLater(t.upload(server(), f, 'root', name: 'up.bin'), throwsA(isA<ApiError>()));
        t.retry(t.items.single);
        await _until(() => t.items.isEmpty);
        expect(seen.where((r) => r.method == 'HEAD'), hasLength(1));
        expect(seen.where((r) => r.method == 'POST'), hasLength(1));
        expect(t.items, isEmpty);
      });
    });
  });

  test('sharing keeps equal and unsafe names apart, checks lengths and prunes the copies', () async {
    SharedPreferences.setMockInitialValues({});
    final tmp = await Directory.systemTemp.createTemp('share');
    addTearDown(() => tmp.delete(recursive: true));
    final transfers = Transfers()..temporary = () async => tmp;
    final api = Api('https://k', client: MockClient((r) async => http.Response(r.url.pathSegments[3], 200)));
    Node item(String id) => Node(id, '../x', false, 1, 'text/plain', 1, 0);
    final progress = <double>[];
    late List<String> paths;
    await transfers.share(api, [item('a'), item('b')], progress.add, (sent) async => paths = sent);
    expect(paths.toSet(), hasLength(2));
    expect(paths.every((at) => at.startsWith('${tmp.path}/share-out/') && !at.contains('/../')), isTrue);
    expect(paths.map((at) => File(at).readAsStringSync()), ['a', 'b']);
    expect(progress.last, 1);
    await expectLater(transfers.share(api, [item('wrong')], progress.add, (_) async => fail('wrong length')), throwsA(isA<ApiError>()));
    await transfers.pruneShares();
    expect(paths.every((at) => File(at).existsSync()), isTrue);
    final now = DateTime.now();
    File('${File(paths.last).parent.parent.path}/used').setLastModifiedSync(now.subtract(const Duration(minutes: 11)));
    final unused = Directory('${tmp.path}/share-out/unused')..createSync();
    File('${unused.path}/part').writeAsStringSync('unused');
    final unusedMarker = File('${unused.path}/part');
    // Set the cutoff beyond the directory's modification time without changing the handoff cutoff.
    await transfers.pruneShares(after: const Duration(seconds: -1));
    expect(unusedMarker.existsSync(), isFalse);
    expect(File(paths.last).existsSync(), isTrue, reason: 'resume keeps a handed-off copy for a day');
    File('${File(paths.first).parent.parent.path}/used').setLastModifiedSync(now.subtract(const Duration(days: 2)));
    await transfers.prune();
    expect(File(paths.first).existsSync(), isFalse, reason: 'the startup sweep removes shares over a day old');
    expect(File(paths.last).existsSync(), isTrue, reason: 'the startup sweep leaves newer shares');
    await transfers.share(api, [item('c')], progress.add, (_) async {});
    expect(File(paths.last).existsSync(), isTrue, reason: 'the next share also leaves the read grant usable');
  });

  test('share downloads appear in Transfers and can be retried before handing off the copy', () async {
    final tmp = await Directory.systemTemp.createTemp('share-retry');
    addTearDown(() => tmp.delete(recursive: true));
    SharedPreferences.setMockInitialValues({});
    final transfers = Transfers()..temporary = () async => tmp;
    final body = StreamController<List<int>>(), keep = <bool>[];
    var requests = 0;
    final api = Api('https://k', client: MockClient.streaming((request, _) async {
      expect(request.headers['Range'], isNull);
      return ++requests == 1
          ? http.StreamedResponse(body.stream, 200, headers: {'etag': '"rev"'})
          : http.StreamedResponse(Stream.value(utf8.encode('abc')), 200);
    }));
    final node = Node('x', 'one.txt', false, 3, 'text/plain', 1, 0);
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'keepWorking') keep.add(call.arguments['on'] as bool);
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(platform, null));
    final firstProgress = <double>[];
    final first = transfers.share(api, [node], firstProgress.add, (_) async => fail('the transfer failed'));
    final failed = expectLater(first, throwsA(isA<ApiError>()));
    await _until(() => requests == 1);
    final item = transfers.items.single;
    expect(item.node, node);
    expect(item.up, isFalse);
    expect(item.canPause, isTrue);
    expect(keep, [true]);
    body.add(utf8.encode('a'));
    await _until(() => firstProgress.isNotEmpty);
    // The file is made as its first bytes are written, which on a busy computer is after they are counted.
    await _until(() => Directory('${tmp.path}/share-out').listSync(recursive: true).where((e) => e.path.contains('.part')).length == 2);
    body.addError(ApiError(403, 'refused', 'Refused'));
    await body.close();
    await failed;
    expect(item.canRetry, isTrue);
    expect(Directory('${tmp.path}/share-out').listSync(recursive: true), isEmpty);
    expect(keep, [true, false]);
    transfers.retry(item);
    await transfers.share(api, [node], (_) {}, (paths) async {
      await transfers.pruneShares(after: const Duration(seconds: -1));
      expect(await File(paths.single).readAsString(), 'abc');
    });
    expect(requests, 2);
    expect(firstProgress, [1 / 3], reason: 'retry updates Transfers without sending progress to the old sheet');
    expect(transfers.items, isEmpty);
    expect(keep, [true, false, true, false]);
  });

  test('Save as records only a completed copy and keeps it across reloads', () async {
    SharedPreferences.setMockInitialValues({});
    final dir = await Directory.systemTemp.createTemp('save-as');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    addTearDown(() async {
      messenger.setMockMethodCallHandler(platform, null);
      await SavedFiles.forgetAll();
      await dir.delete(recursive: true);
    });
    final node = Node('save', 'photo.jpg', false, 2, 'image/jpeg', 1, 0);
    final api = Api('https://k', client: MockClient((_) async => http.Response('ok', 200)));
    final transfers = Transfers()..temporary = () async => dir;
    var picked = false, failCopy = true;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'pickSaveTarget') return picked ? 'content://files/renamed' : null;
      if (call.method == 'copyToTarget') {
        if (failCopy) throw PlatformException(code: 'save');
        final args = call.arguments as Map;
        await File(args['path'] as String).copy('${dir.path}/picked-photo.jpg');
      }
      if (call.method == 'savedFile' && call.arguments['at'] == 'content://files/renamed') return '${dir.path}/picked-photo.jpg';
      return null;
    });
    expect(await transfers.saveAs(api, node), isFalse);
    picked = true;
    await expectLater(transfers.saveAs(api, node), throwsA(isA<PlatformException>()));
    expect(Offline.instance.onPhone(node), isFalse);
    failCopy = false;
    expect(await transfers.saveAs(api, node), isTrue);
    expect(Offline.instance.onPhone(node), isTrue);
    expect((await SavedFiles.all(includeChosen: true)).single.at, 'content://files/renamed');
    expect(await SavedFiles.all(), isEmpty, reason: 'Downloads cleanup cannot delete a user-picked document');
    Offline.instance.noteSaved([]);
    expect(Offline.instance.hasCopy(node), isFalse);
    await SavedFiles.load();
    expect(Offline.instance.hasCopy(node), isTrue);
    expect(await (await localCopy(node))?.readAsString(), 'ok');
    expect(Offline.instance.hasCopy(Node('other', node.name, false, 2, 'image/jpeg', 1, 0)), isFalse);
    expect(Offline.instance.hasCopy(Node(node.id, node.name, false, 2, 'image/jpeg', 2, 0)), isFalse);
    expect(Offline.instance.hasCopy(Node(node.id, 'new name.jpg', false, 2, 'image/jpeg', 1, 0)), isTrue);
  });

  test('Downloads and a folder picked on Android keep separate copies with the same name', () async {
    SharedPreferences.setMockInitialValues({});
    final dir = await Directory.systemTemp.createTemp('save-copies');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    addTearDown(() async {
      messenger.setMockMethodCallHandler(platform, null);
      await SavedFiles.forgetAll();
      await dir.delete(recursive: true);
    });
    messenger.setMockMethodCallHandler(platform, (call) async => switch (call.method) {
      'saveToDownloads' => 'content://downloads/photo',
      'copyInto' => 'content://folder/photo',
      _ => null,
    });
    final api = Api('https://k', client: MockClient((_) async => http.Response('ok', 200)));
    final transfers = Transfers()..temporary = () async => dir;
    final one = Node('downloaded', 'photo.jpg', false, 2, 'image/jpeg', 1, 0);
    final two = Node('picked', 'photo.jpg', false, 2, 'image/jpeg', 1, 0);
    await Future.wait([
      transfers.saveToPhone(api, one),
      transfers.saveInto(api, [two], 'content://folder'),
    ]);
    expect(Offline.instance.hasCopy(one), isTrue);
    expect(Offline.instance.hasCopy(two), isTrue);
    expect(await SavedFiles.all(), hasLength(1));
    expect(await SavedFiles.all(includeChosen: true), hasLength(2));
    await SavedFiles.forget((await SavedFiles.all()).single);
    expect(Offline.instance.hasCopy(one), isFalse);
    expect(Offline.instance.hasCopy(two), isTrue);
  });

  test('sharing reuses kept files and verified Downloads, skipping a same-name, same-size file with other contents', () async {
    final tmp = await Directory.systemTemp.createTemp('share-local');
    addTearDown(() async {
      await Offline.instance.clear();
      await tmp.delete(recursive: true);
    });
    SharedPreferences.setMockInitialValues({});
    await Offline.instance.load(Directory('${tmp.path}/offline'));
    final kept = Node('k', 'kept.txt', false, 2, 'text/plain', 1, 0);
    Offline.instance.files[kept.id] = OfflineFile(kept.id, kept.name, kept.rev, kept.size, kept.mime, 'kept.txt', {});
    final local = File('${tmp.path}/offline/kept.txt')..writeAsStringSync('ok');
    final download = File('${tmp.path}/downloads-entry')..writeAsStringSync('ok');
    final paths = <String>[], tested = <String>[];
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    messenger.setMockMethodCallHandler(platform, (call) async {
      if (call.method == 'copySavedForShare') {
        tested.add(call.arguments['at'] as String);
        final original = download.readAsStringSync();
        File(call.arguments['path'] as String).writeAsStringSync(original);
        download.writeAsStringSync('xx');
        return original == 'ok' ? 'matching hash' : 'changed hash';
      }
      return null;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(platform, null));
    final downloads = <String>[];
    final api = Api('https://k', client: MockClient((r) async {
      final id = r.url.pathSegments[3];
      if (r.url.path.endsWith('/sha256')) return http.Response(jsonEncode({'sha256': 'matching hash', 'rev': 1}), 200);
      downloads.add(id);
      if (id == 'saved') return http.Response('', 403);
      return http.Response('no', 200);
    }));
    Node item(String id) => Node(id, 'same.txt', false, 2, 'text/plain', 1, 0);
    final transfers = Transfers()..temporary = () async => tmp;
    await expectLater(transfers.share(api, [item('saved')], (_) {}, (_) async => fail('download refused')), throwsA(isA<ApiError>()));
    expect(transfers.items.single.canRetry, isTrue);
    await SavedFiles.add(SavedFile('same.txt', 2, 'text/plain', 'content://downloads/saved', 1));
    await transfers.share(api, [kept, item('saved'), item('other')], (_) {}, (sent) async => paths.addAll(sent));
    expect(transfers.items, isEmpty, reason: 'the verified copy replaces the failed transfer');
    expect(tested, List.filled(2, 'content://downloads/saved'));
    expect(downloads, ['saved', 'other']);
    expect(paths.first, local.path);
    expect(paths[1], startsWith('${tmp.path}/share-out/'));
    expect(await File(paths[1]).readAsString(), 'ok', reason: 'the verified bytes stay private after Downloads changes');
    expect(await File(paths.last).readAsString(), 'no');
  });

  test('dismissing a share aborts a stalled response and removes all its prepared copies', () async {
    final tmp = await Directory.systemTemp.createTemp('share-cancel');
    addTearDown(() => tmp.delete(recursive: true));
    SharedPreferences.setMockInitialValues({});
    final transfers = Transfers()..temporary = () async => tmp;
    final dismissed = Completer<void>(), started = Completer<void>();
    final requested = <String>[];
    final api = Api('https://k', client: MockClient.streaming((request, _) async {
      final id = request.url.pathSegments[3];
      requested.add(id);
      if (id == 'ready') return http.StreamedResponse(Stream.value([1, 2]), 200);
      final abort = (request as http.AbortableRequest).abortTrigger!;
      return http.StreamedResponse(() async* {
        yield [1];
        await abort;
        throw http.RequestAbortedException(request.url);
      }(), 200, headers: {'etag': '"rev"'});
    }));
    Node item(String id) => Node(id, '$id.txt', false, 2, 'text/plain', 1, 0);
    final share = transfers.share(api, [item('ready'), item('stalled'), item('later')], (value) {
      if (value > 1 / 3) started.complete();
    }, (_) async => fail('the sheet was dismissed'), dismissed: dismissed.future);
    final cancelled = expectLater(share, throwsA(isA<Cancelled>()));
    await started.future;
    final cache = Directory('${tmp.path}/share-out');
    expect(cache.listSync(recursive: true).any((entry) => entry.path.endsWith('ready.txt')), isTrue);
    expect(transfers.items.single.sent, 1);
    dismissed.complete();
    await cancelled;
    expect(requested, ['ready', 'stalled']);
    expect(transfers.items, isEmpty);
    expect(cache.listSync(), isEmpty);
  });

  group('a download that goes on', () {
    late Directory tmp;
    late File to, part;
    final file = Node('f2', 'a.bin', false, 10, 'application/octet-stream', 1, 0);
    setUp(() async {
      tmp = await Directory.systemTemp.createTemp('kb');
      to = File('${tmp.path}/a.bin');
      part = File('${to.path}.part')..writeAsStringSync('01234');
      File('${to.path}.part.tag').writeAsStringSync('"one"');
    });
    tearDown(() => tmp.delete(recursive: true));

    Api replying(http.Response Function(http.Request) reply) => Api('https://k', token: 't', client: MockClient((r) async => reply(r)));

    test('asks for the rest and puts it after what is there', () async {
      String? range;
      final got = <int>[];
      final out = await replying((r) {
        range = r.headers['Range'];
        return http.Response('56789', 206, headers: {'content-range': 'bytes 5-9/10'});
      }).download(file, to, resume: true, progress: got.add);
      expect(range, 'bytes=5-');
      expect(out.readAsStringSync(), '0123456789');
      expect(got.first, 5);
      expect(part.existsSync(), false);
    });

    // As the server does: the rest only if the file is still the one named, else all of it.
    Api serving(String content, String tag, {int? stopAfter}) => Api('https://k', token: 't', client: MockClient.streaming((r, _) async {
          final from = int.tryParse(RegExp(r'bytes=(\d+)-').firstMatch(r.headers['Range'] ?? '')?.group(1) ?? '') ?? 0;
          final go = from > 0 && (r.headers['If-Range'] ?? tag) == tag;
          final bytes = utf8.encode(content).sublist(go ? from : 0);
          Stream<List<int>> send() async* {
            yield bytes.sublist(0, stopAfter ?? bytes.length);
            if (stopAfter != null) throw http.ClientException('the line broke');
          }

          return http.StreamedResponse(send(), go ? 206 : 200, headers: {'etag': tag, if (go) 'content-range': 'bytes $from-9/10'});
        }));

    test('a file replaced meanwhile, of the same length, does not come out half of each', () async {
      part.deleteSync();
      await expectLater(serving('AAAAAAAAAA', '"a"', stopAfter: 4).download(file, to, resume: true), throwsA(isA<http.ClientException>()));
      expect(part.readAsStringSync(), 'AAAA');
      final out = await serving('BBBBBBBBBB', '"b"').download(file, to, resume: true);
      expect(out.readAsStringSync(), 'BBBBBBBBBB');
      expect(tmp.listSync().map((f) => f.path), [to.path], reason: 'nothing left beside it');
    });

    test('a file that is still the same goes on where it was', () async {
      part.deleteSync();
      await expectLater(serving('ABCDEFGHIJ', '"a"', stopAfter: 4).download(file, to, resume: true), throwsA(isA<http.ClientException>()));
      final got = <int>[];
      final out = await serving('ABCDEFGHIJ', '"a"').download(file, to, resume: true, progress: got.add);
      expect((out.readAsStringSync(), got.first), ('ABCDEFGHIJ', 4));
    });

    test('what came before with no word of what it was is not used', () async {
      File('${to.path}.part.tag').deleteSync();
      String? range;
      await replying((r) {
        range = r.headers['Range'];
        return http.Response('abcdefghij', 200);
      }).download(file, to, resume: true);
      expect((range, to.readAsStringSync()), (null, 'abcdefghij'));
    });

    test('starts over when the server sends it all', () async {
      final out = await replying((_) => http.Response('abcdefghij', 200)).download(file, to, resume: true);
      expect(out.readAsStringSync(), 'abcdefghij');
    });

    test('starts over when the range is not the one asked for', () async {
      final out = await replying((_) => http.Response('abcdefghij', 206, headers: {'content-range': 'bytes 0-9/10'})).download(file, to, resume: true);
      expect(out.readAsStringSync(), 'abcdefghij');
    });

    test('a size that does not add up leaves nothing behind', () async {
      await expectLater(replying((_) => http.Response('567', 206, headers: {'content-range': 'bytes 5-7/10'})).download(file, to, resume: true), throwsA(isA<ApiError>()));
      expect(to.existsSync(), false);
      expect(part.existsSync(), false);
    });

    test('more here than on the server: told, and the next try is clean', () async {
      await expectLater(replying((_) => http.Response('', 416)).download(file, to, resume: true), throwsA(isA<ApiError>()));
      expect(part.existsSync(), false);
    });

    test('without resume nothing old is used, and nothing is left when stopped', () async {
      String? range;
      await expectLater(
        replying((r) {
          range = r.headers['Range'];
          return http.Response('abcdefghij', 200);
        }).download(file, to, cancelled: () => true),
        throwsA(isA<Cancelled>()),
      );
      expect(range, isNull);
      expect(part.existsSync(), false);
    });

    test('with resume, what came stays when it stops', () async {
      await expectLater(replying((_) => http.Response('56789', 206, headers: {'content-range': 'bytes 5-9/10'})).download(file, to, resume: true, cancelled: () => true), throwsA(isA<Cancelled>()));
      expect(part.readAsStringSync(), '01234');
    });
  });

  group('the page', () {
    Future<void> show(WidgetTester tester) async {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: const TransfersScreen()));
      await tester.pump();
    }

    testWidgets('what is coming to be kept offline is a download like any other', (tester) async {
      final o = Offline.instance;
      addTearDown(() {
        o.roots.clear();
        o.progress.clear();
      });
      o.roots.add(OfflineRoot('big', 'big.webm', false));
      o.progress['big'] = .5;
      expect(TransfersScreen.summary(), '1 downloading');
      await show(tester);
      expect(find.text('1 active task'), findsOneWidget);
      expect(find.text('big.webm'), findsOneWidget, reason: 'it opens on the side where something goes on');
      expect(find.text('Keeping offline…'), findsOneWidget);
      expect(find.text('50 %'), findsOneWidget);
      expect(find.byTooltip('Stop keeping offline'), findsOneWidget, reason: 'on the row, no menu in between');
    });

    test('what is done to the files is shown as long as it goes, also when it fails', () async {
      final all = Chores()..addListener(() {});
      final seen = <int>[];
      await expectLater(all.run<void>(ChoreKind.trash, 3, (tell) async {
        tell(2);
        seen.add(all.going.single.done);
        throw ApiError(500, 'internal', 'no');
      }), throwsA(isA<ApiError>()));
      expect((seen.single, all.going.length), (2, 0));
    });

    group('what waits says why (ADR 0067)', () {
      final asked = BackupMonitor.askPhone;
      Future<void> now({PhotoState? photos, String? ended, bool wifi = true, Map<String, Object> also = const {}, List<WatchedFolder> folders = const []}) async {
        SharedPreferences.setMockInitialValues({enabledKey: true, 'camera-folders': [for (final f in folders) jsonEncode(f)], ...also});
        BackupMonitor.askPhone = () async => PhoneNow(charging: false, wifi: wifi, battery: 80);
        if (photos != null) await savePhotoState(BackupResult()..left = photos.left..stopped = photos.stopped, photos.at);
        if (ended != null) await saveLast(BackupResult()..stopped = ended);
        final m = BackupMonitor.instance..asksPhoneAgain();
        await m.refresh();
      }

      tearDown(() async {
        SharedPreferences.setMockInitialValues({});
        BackupMonitor.askPhone = asked;
        BackupMonitor.instance.asksPhoneAgain();
        await BackupMonitor.instance.refresh();
      });

      testWidgets('a phone that does not say how it is holds up no page: the rest is shown after two seconds', (tester) async {
        SharedPreferences.setMockInitialValues({enabledKey: true});
        BackupMonitor.askPhone = () => Completer<PhoneNow>().future;
        var through = false;
        unawaited((BackupMonitor.instance..asksPhoneAgain()).refresh().then((_) => through = true));
        await tester.pump();
        expect(through, false);
        await tester.pump(const Duration(seconds: 3));
        await tester.pump();
        expect(through, true);
      });

      testWidgets('the photos that wait for a charger', (tester) async {
        await tester.runAsync(() => now(also: {chargingKey: true}, photos: PhotoState(at: DateTime.now(), left: 12)));
        expect(TransfersScreen.summary(), 'Waiting for the charger · 12 to go');
        await show(tester);
        expect(find.text('Waiting for the charger · 12 to go'), findsOneWidget);
        expect(find.byTooltip('Back up now'), findsOneWidget);
      });

      testWidgets('an album chosen a moment ago waits for the charger, and the backup page says so', (tester) async {
        Future<void> line({required bool charger}) async {
          await tester.runAsync(() => now(also: {if (charger) chargingKey: true, albumsKey: ['camera']}));
          await tester.pumpWidget(MaterialApp(theme: themeOf(KB.light, Brightness.light), home: Scaffold(body: BackupLine(monitor: BackupMonitor.instance, onTap: () {}, always: true, trouble: true))));
        }

        await line(charger: true);
        expect(find.text('Not backed up yet · Waiting for the charger'), findsOneWidget);
        await tester.pumpWidget(const SizedBox());
        await line(charger: false);
        expect(find.textContaining('Not backed up yet'), findsNothing, reason: 'nothing holds it: the card says enough');
      });

      testWidgets('a full server is told, and not offered to be tried by itself', (tester) async {
        await tester.runAsync(() => now(photos: PhotoState(at: DateTime.now(), left: 3, stopped: 'full'), ended: 'full'));
        await show(tester);
        expect(find.text('The server’s disk is full · 3 to go'), findsOneWidget);
        expect(find.byTooltip('Back up now'), findsNothing);
      });

      testWidgets('folders that wait for the same thing are one line', (tester) async {
        await tester.runAsync(() => now(wifi: false, folders: [WatchedFolder('a', 'WhatsApp'), WatchedFolder('b', 'Signal'), WatchedFolder('c', 'Off', paused: true), WatchedFolder('d', 'Later', lastRun: DateTime.now())]));
        await show(tester);
        expect(find.text('WhatsApp, Signal'), findsOneWidget);
        expect(find.text('Waiting for Wi-Fi'), findsOneWidget);
        expect(find.textContaining('Later'), findsNothing);
      });

      testWidgets('the next set time alone is no job', (tester) async {
        await tester.runAsync(() => now(also: {cameraTimingKey: jsonEncode(const BackupTiming()), photosRanKey: DateTime.now().millisecondsSinceEpoch}, photos: PhotoState(at: DateTime.now())));
        expect(BackupMonitor.instance.wait?.why, Why.time);
        expect(TransfersScreen.summary(), 'No active tasks');
        await show(tester);
        expect(find.text('Nothing here'), findsOneWidget);
      });
    });

    testWidgets('a delete of many is there with how far, until it is done', (tester) async {
      final parts = [Completer<void>(), Completer<void>()];
      final nodes = [for (var i = 0; i < 1500; i++) Node('n$i', 'n$i.jpg', false, 1, 'image/jpeg', 1, 0)];
      var asked = 0;
      final api = Api('https://k', token: 't', client: MockClient((r) async {
        final part = [for (final x in jsonDecode(r.body)['items'] as List) x['id']];
        await parts[asked++].future;
        return http.Response(jsonEncode({'trashed': part}), 200);
      }));
      final gone = api.trashMany(nodes);
      await show(tester);
      expect(TransfersScreen.summary(), '1 other task');
      expect(find.text('Moving to the trash'), findsOneWidget, reason: 'it opens on the side where something goes on');
      expect(find.text('0 of 1,500'), findsOneWidget);
      parts[0].complete();
      await tester.pump();
      await tester.pump();
      expect(find.text('1,000 of 1,500'), findsOneWidget);
      parts[1].complete();
      expect((await gone).trashed, hasLength(1500));
      await tester.pump();
      expect(find.text('Moving to the trash'), findsNothing);
      expect(Chores.instance.going, isEmpty);
    });

    test('one that fails is not left there', () async {
      final api = Api('https://k', token: 't', client: MockClient((_) async => http.Response('{"error":{"code":"internal","message":"no"}}', 500)));
      await expectLater(api.startWork([Node('n', 'n', false, 1, null, 1, 0)], 'x'), throwsA(isA<ApiError>()));
      expect(Chores.instance.going, isEmpty);
    });

    testWidgets('says when nothing goes on, with no menu', (tester) async {
      await show(tester);
      expect(find.text('No active tasks'), findsOneWidget);
      expect(find.byTooltip('More actions'), findsNothing);
      expect(TransfersScreen.summary(), 'No active tasks');
    });

    testWidgets('counts, and offers Stop all only for what can stop', (tester) async {
      final t = Transfers.instance;
      t.track('diary.txt', 10, vault: true);
      await show(tester);
      expect(find.text('1 active task'), findsOneWidget);
      await tester.tap(find.byTooltip('More actions').last);
      await tester.pumpAndSettle();
      expect(find.text('Stop all'), findsNothing);
      expect(find.text('Cancel all'), findsOneWidget);
    });

    testWidgets('a vault file has only Cancel; one with no size yet still shows it is moving', (tester) async {
      final t = Transfers.instance;
      t.track('diary.txt', 0, vault: true);
      await show(tester);
      expect(find.text('∞'), findsOneWidget);
      expect(find.byTooltip('Pause'), findsNothing);
      expect(find.byTooltip('Retry'), findsNothing);
      expect(find.byTooltip('Cancel'), findsOneWidget);
    });

    testWidgets('a backup going on has its line among the uploads, and counts', (tester) async {
      final m = BackupMonitor.instance;
      m
        ..holdForLook = true
        ..live = LiveBackup(total: 30, done: 5, sent: 5, name: 'IMG_1.jpg', speed: 2048, at: 1, bytes: 5 << 20, files: [LiveFile('k1', 'IMG_1.jpg', 4 << 20, sent: 1 << 20), LiveFile('k2', 'clip.mp4', 40 << 20)]);
      addTearDown(() {
        m
          ..holdForLook = false
          ..live = null;
      });
      await show(tester);
      expect(find.text('1 active task'), findsOneWidget);
      // On top, whole (K1702): the percent, how many of how many, how long.
      expect(find.text('Backing up'), findsOneWidget);
      expect(tester.widget<Text>(find.byKey(const ValueKey('overview-percent'))).data, '17%', reason: 'the files on their way count by how far each is; never up to 100 before the end');
      expect(tester.widget<Text>(find.byKey(const ValueKey('overview-files'))).data, '5 / 30');
      expect(find.textContaining('h '), findsOneWidget);
      // Each file on its way has its line, how far it is, and a way to leave it for the next run.
      expect(find.text('IMG_1.jpg'), findsOneWidget);
      expect(find.text('clip.mp4'), findsOneWidget);
      expect(find.text('1.0 MB / 4.0 MB'), findsOneWidget);
      expect(find.text('25 %'), findsOneWidget);
      expect(find.byTooltip('Skip for now'), findsNWidgets(2));
      expect(find.text('Stop'), findsOneWidget);
      expect(TransfersScreen.summary(), '1 uploading');
      await tester.pump(const Duration(seconds: 3));
    });

    testWidgets('a folder stopped before it was through stays, with the way on (K1702)', (tester) async {
      SharedPreferences.setMockInitialValues({});
      await addFolder(PickedFolder('wa', 'WhatsApp'));
      await updateFolder((await watchedFolders()).single.uri, (now) => now.copyWith(unfinished: true));
      await show(tester);
      await tester.runAsync(() => BackupMonitor.instance.refresh());
      await tester.pump();
      expect(find.text('Nothing here'), findsNothing);
      expect(find.text('WhatsApp'), findsOneWidget);
      expect(find.text('Stopped before it was through'), findsOneWidget);
      expect(find.byTooltip('Go on'), findsOneWidget);
      expect(find.text('0 %'), findsNothing, reason: 'stopped: no percent that says nothing');
      BackupMonitor.instance.unwatch();
      await tester.pump(const Duration(seconds: 3));
    });

    testWidgets('opens on the side where something goes on, and hides the small bar while open', (tester) async {
      final t = Transfers.instance;
      t.track('song.mp3', 30, up: false);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), builder: (_, child) => Stack(children: [child!, const TransferBar()]), home: const TransfersScreen()));
      await tester.pump();
      await tester.pump();
      expect(find.text('song.mp3'), findsOneWidget);
      expect(t.listShown, true);
      expect(find.text('0%'), findsNothing);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), builder: (_, child) => Stack(children: [child!, const TransferBar()]), home: const SizedBox()));
      await tester.pump();
      await tester.pump();
      expect(t.listShown, false);
      expect(find.text('0%'), findsOneWidget);
    });

    testWidgets('the small bar steps aside for a sheet, and a swipe hides it without stopping anything (K613)', (tester) async {
      final t = Transfers.instance;
      final x = t.track('song.mp3', 30, up: false);
      addTearDown(() => t.done(x));
      await tester.pumpWidget(MaterialApp(
        theme: themeOf(KB.dark, Brightness.dark),
        navigatorObservers: [PopupWatch()],
        builder: (_, child) => Stack(children: [child!, const TransferBar()]),
        home: Builder(builder: (c) => Scaffold(body: Center(child: TextButton(onPressed: () => showModalBottomSheet(context: c, builder: (_) => const SizedBox(height: 200, child: Text('a sheet'))), child: const Text('open'))))),
      ));
      await tester.pump();
      expect(find.text('0%'), findsOneWidget);
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
      expect(find.text('a sheet'), findsOneWidget);
      expect(find.text('0%'), findsNothing, reason: 'under the sheet, not over its buttons');
      await tester.tapAt(const Offset(20, 20)); // closes the sheet
      await tester.pumpAndSettle();
      expect(find.text('0%'), findsOneWidget);
      await tester.drag(find.text('song.mp3'), const Offset(-600, 0));
      await tester.pumpAndSettle();
      expect(find.text('0%'), findsNothing);
      expect(t.active, contains(x), reason: 'hidden, not stopped');
      final y = t.track('film.mp4', 30, up: false);
      addTearDown(() => t.done(y));
      await tester.pump();
      expect(find.text('0% +1'), findsOneWidget, reason: 'a new one brings it back');
    });

    testWidgets('a backup the person stopped stays in the list with its way on (K615)', (tester) async {
      final m = BackupMonitor.instance;
      SharedPreferences.setMockInitialValues({});
      await savePhotoState(BackupResult()
        ..stopped = 'paused'
        ..left = 12, DateTime.now());
      await m.refresh();
      addTearDown(() async {
        SharedPreferences.setMockInitialValues({});
        await m.refresh();
      });
      await show(tester);
      await tester.pump();
      expect(find.text('Backup stopped'), findsOneWidget);
      expect(find.text('Stopped. 12 still to go.'), findsOneWidget);
      expect(find.byTooltip('Go on'), findsOneWidget);
    });

    testWidgets('opening it twice does not pile it up', (tester) async {
      final key = GlobalKey<NavigatorState>();
      await tester.pumpWidget(MaterialApp(navigatorKey: key, theme: themeOf(KB.dark, Brightness.dark), home: const SizedBox()));
      TransfersScreen.open(key.currentState!);
      await tester.pumpAndSettle();
      TransfersScreen.open(key.currentState!);
      await tester.pumpAndSettle();
      expect(key.currentState!.canPop(), true);
      key.currentState!.pop();
      await tester.pumpAndSettle();
      expect(key.currentState!.canPop(), false);
    });
  });

  group('simultaneous uploads', () {
    test('five unless asked otherwise (K701), and no further than sixteen', () async {
      for (final (asked, used) in [(null, 5), (1, 1), (16, 16), (17, 16), (0, 1)]) {
        SharedPreferences.setMockInitialValues({uploadWidthKey: ?asked});
        expect(await uploadWidth(), used);
      }
    });

    test('big files wait for memory, whatever the setting; small ones never do', () async {
      final budget = MemoryBudget(64);
      var most = 0;
      Future<void> one(int bytes) async {
        await budget.take(bytes);
        most = max(most, budget.used);
        await Future<void>.delayed(const Duration(milliseconds: 2));
        budget.give(bytes);
      }

      await Future.wait([for (var i = 0; i < 32; i++) one(8)]);
      expect(most, 64, reason: 'at most eight at 8 each');
      expect(budget.used, 0);
      most = 0;
      await Future.wait([for (var i = 0; i < 16; i++) one(1)]);
      expect(most, 16, reason: 'all at once');
      await one(500); // larger than the whole budget: it still goes, alone
      expect(budget.used, 0);
    });

    test('the pool really runs that many at once', () async {
      var now = 0, most = 0;
      await eachAtOnce(List.filled(40, 0), 8, (_) async {
        most = max(most, ++now);
        await Future<void>.delayed(const Duration(milliseconds: 2));
        now--;
      });
      expect(most, 8);
    });
  });
}

/// Waits for what real file work brings about in its own time: a fixed number of turns of the event
/// loop is enough on a quiet machine, and not when all the tests run at once.
Future<void> _until(bool Function() done) async {
  final end = DateTime.now().add(const Duration(seconds: 10));
  while (!done()) {
    if (DateTime.now().isAfter(end)) throw StateError('it did not happen');
    await Future<void>.delayed(const Duration(milliseconds: 1));
  }
}

/// A download that goes on until told, and looks at its stop question when ticked. A tick is counted, so
/// one given before the download got here is not lost.
class _Held extends Api {
  _Held() : super('https://k', token: 't');
  int tries = 0, looked = 0;
  bool finish = false, fail = false, away = false;
  int _ticks = 0, _seen = 0;
  Completer<void> _tick = Completer();
  void tick() {
    _ticks++;
    _tick.complete();
    _tick = Completer();
  }

  @override
  Future<File> download(Node n, File to, {void Function(int)? progress, String? linkToken, bool Function()? cancelled, bool resume = false, Future<void>? abort}) async {
    tries++;
    await to.parent.create(recursive: true);
    while (true) {
      while (_seen >= _ticks) {
        await _tick.future;
      }
      _seen = _ticks;
      looked++;
      if (cancelled?.call() ?? false) throw const Cancelled();
      if (fail) throw ApiError(500, 'x', 'broken');
      if (away) throw ApiError(0, 'network', 'Network error');
      if (finish) return to..writeAsStringSync('0123456789');
    }
  }
}
