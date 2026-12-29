import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/rendering.dart';
import 'package:flutter/services.dart' show FontLoader, PlatformException;
import 'package:flutter_test/flutter_test.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/vault.dart';
import 'package:keptbox/waits.dart';
import 'package:keptbox/backup_log.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/home.dart' show BackupLine;
import 'package:keptbox/screens/transfers_screen.dart' show BackupOverview;
import 'package:keptbox/i18n.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/ui/widgets.dart' show formatCount, formatSize;
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

class _OneFile implements FolderPhone {
  @override
  Future<Map<String, String>> placeIds() async => {};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async {}
  _OneFile(this.dir);
  final Directory dir;
  Map<String, String> remembered = {};
  @override
  Future<bool> onWifi() async => true;
  final listed = <String>[];
  List<String>? log;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async {
    listed.add(f.uri);
    log?.add('folder ${f.uri}');
    return [FolderEntry('a', 'a.backup', 4, 1)];
  }
  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => FileData(File('${dir.path}/from-phone')..writeAsStringSync('data'));
  @override
  Future<Map<String, String>> seen() async => remembered;
  @override
  Future<void> saveSeen(Map<String, String> seen) async => remembered = seen;
  @override
  Future<String?> upload(String key) async => null;
  @override
  Future<void> saveUpload(String key, String? location) async {}
}

// Says whether the photos were looked at at all.
class _Looked extends FakePhone {
  _Looked([this.log]) : super(const []);
  final List<String>? log;
  bool looked = false;
  @override
  Future<List<Album>> albums() async {
    looked = true;
    log?.add('photos');
    return super.albums();
  }
}

void main() {
  group("a folder's own Back up now (K1701)", () {
    late Directory dir;
    late List<String> sent;
    Api api() => Api('https://k', token: 't', client: MockClient((r) async {
          if (nothingThere(r.url) case final said?) return http.Response(said, 200);
          if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'd', 'name': 'x', 'kind': 'dir', 'rev': 1}), 200);
          if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
          if (r.method == 'PATCH') return http.Response('', 204, headers: {'kept-node-id': 'n', 'upload-offset': '4'});
          if (r.method == 'POST') sent.add(r.url.path);
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/u', 'kept-node-id': 'n'});
        }));
    setUp(() async {
      Notify.off = true;
      sent = [];
      dir = await Directory.systemTemp.createTemp('own');
      lockFile = () async => File('${dir.path}/backup.lock');
      SharedPreferences.setMockInitialValues({'camera-enabled': true});
      await addFolder(PickedFolder('a', 'WhatsApp'));
      await addFolder(PickedFolder('b', 'Signal'));
      for (final f in await watchedFolders()) {
        await updateFolder(f.uri, (now) => now.copyWith(wifiOnly: false));
      }
    });
    tearDown(() => dir.delete(recursive: true));

    testWidgets('that folder alone goes: not the photos, not the other folder', (tester) async {
      await tester.runAsync(() async {
        final folders = _OneFile(dir), phone = _Looked();
        final m = BackupMonitor();
        final said = <bool>[];
        m.addListener(() {
          if (m.live?.looking ?? false) said.add(m.live!.inFolders);
        });
        await m.run(api(), 'root', folder: 'b', phone: phone, folderPhone: folders);
        expect(said, isNotEmpty);
        expect(said.every((x) => x), true, reason: 'never "looking for new photos" for a folder, not even at the start (K1702)');
        expect(folders.listed, ['b']);
        expect(phone.looked, false, reason: 'the photos are not looked through for one folder');
        expect(sent, isNotEmpty, reason: 'its file went');
        expect(await BackupMonitor.askedBefore(), false, reason: 'done: nothing left asked');
        m.unwatch();
      });
    });

    testWidgets('a run stopped before the end leaves the folder unfinished, and one through to the end clears it (K1702)', (tester) async {
      await tester.runAsync(() async {
        await BackupMonitor.runHere(api(), _Looked(), 'root', photos: false, only: {'a'}, folderPhone: _OneFile(dir), stop: () => true);
        var a = (await watchedFolders()).firstWhere((f) => f.uri == 'a');
        expect(a.unfinished, true, reason: 'Stop said, so not "all backed up"');
        expect(a.lastRun, isNull);
        final m = BackupMonitor();
        await m.refresh();
        expect(m.foldersBehind, ['WhatsApp', 'Signal'], reason: 'Signal was never backed up either');
        await BackupMonitor.runHere(api(), _Looked(), 'root', photos: false, only: {'a'}, folderPhone: _OneFile(dir));
        a = (await watchedFolders()).firstWhere((f) => f.uri == 'a');
        expect((a.unfinished, a.lastRun != null), (false, true));
        await m.refresh();
        expect(m.foldersBehind, ['Signal'], reason: 'the other was never backed up');
        m.unwatch();
      });
    });

    testWidgets('pressed while a run goes: that run stops, the folder goes first, then what was stopped goes on', (tester) async {
      await tester.runAsync(() async {
        final stop = File('${dir.path}/backup.lock.stop');
        final p = await SharedPreferences.getInstance();
        // Android's background task is looking through the photos, as it says in the file it writes.
        await p.setString('camera-live', jsonEncode(LiveBackup(looking: true, at: DateTime.now().millisecondsSinceEpoch)));
        final log = <String>[];
        final folders = _OneFile(dir)..log = log, phone = _Looked(log);
        final m = BackupMonitor();
        await m.run(api(), 'root', folder: 'a', phone: phone, folderPhone: folders);
        expect(stop.existsSync(), true, reason: 'it goes at once, not behind a long look through the photos');
        expect(await BackupMonitor.askedBefore(), true, reason: 'kept, should the app be left meanwhile');
        // That run ends, as it does once told; the app sees it within seconds.
        await p.remove('camera-live');
        stop.deleteSync();
        for (var i = 0; i < 100 && !log.contains('photos'); i++) {
          await Future<void>.delayed(const Duration(milliseconds: 100));
        }
        expect(log.first, 'folder a', reason: 'the folder pressed goes first, alone');
        expect(log, contains('photos'), reason: 'what the press stopped goes on after it');
        expect(log.indexOf('photos'), greaterThan(0));
        expect(await BackupMonitor.askedBefore(), false);
        m.unwatch();
      });
    });
  });

  group('the log', () {
    late Directory place;
    setUp(() async {
      place = await Directory.systemTemp.createTemp('log');
      BackupLog.place = () async => place;
    });
    tearDown(() => place.delete(recursive: true));

    test('keeps an error whole, with what Android said and where', () async {
      await BackupLog.error('backup', PlatformException(code: 'The getAssetListPaged method has an error: boom', message: 'at Some.kt:12'), StackTrace.fromString('#0 here\n#1 there'));
      final all = await BackupLog.read();
      expect(all, contains('The getAssetListPaged method has an error: boom'));
      expect(all, contains('at Some.kt:12'));
      expect(all, contains('#1 there'));
    });

    test('an error that repeats on every frame is written once', () async {
      await BackupLog.error('screen', 'the same');
      await BackupLog.error('screen', 'the same');
      expect('the same'.allMatches(await BackupLog.read()).length, 1);
    });

    test('an enormous error does not take the place of the others', () async {
      await BackupLog.error('huge', 'x' * 100000);
      expect((await BackupLog.read()).length, lessThan(7000));
    });

    test('newest first, an entry of several lines staying in its order', () {
      final entries = BackupLog.newestFirst('2026-11-09 10:00:00 first\n2026-11-09 11:00:00 second\n#0 a\n#1 b\n');
      expect(entries, ['2026-11-09 11:00:00 second\n#0 a\n#1 b', '2026-11-09 10:00:00 first']);
    });
  });

  test('how long is left: the files on their way, and the rest at the average size', () {
    expect(LiveBackup(total: 3, speed: 1000).left, isNull, reason: 'nothing to go by');
    final three = LiveBackup(total: 3, speed: 1000, bytes: 300, files: [LiveFile('a', 'a', 1000, sent: 100), LiveFile('b', 'b', 1000, sent: 100), LiveFile('c', 'c', 1000, sent: 100)]);
    expect(three.left, const Duration(seconds: 3)); // 2,700 bytes at 1,000 a second
    expect(three.fraction, closeTo(.1, .001));
    final more = LiveBackup(total: 10, done: 2, speed: 1000, bytes: 2000, files: [LiveFile('a', 'a', 1000)]);
    expect(more.left, const Duration(seconds: 8)); // the one on its way, then 7 more of about 1,000
  });

  test('a check starts a run for what was left, not for what waits for something else', () {
    final at = DateTime(2026);
    expect(photosLeft(PhotoState(at: at)), false);
    expect(photosLeft(PhotoState(at: at, left: 3)), true);
    expect(photosLeft(PhotoState(at: at, open: true)), true);
    expect(photosLeft(PhotoState(at: at, failed: 1)), true);
    expect(photosLeft(PhotoState(at: at, stopped: 'unreachable')), true);
    expect(photosLeft(PhotoState(at: at, stopped: 'hot', left: 3)), true);
    expect(photosLeft(PhotoState(at: at, stopped: 'wifi', left: 3)), false, reason: 'Wi-Fi starts that');
    expect(photosLeft(PhotoState(at: at, stopped: 'permission')), false, reason: 'only the person can change that');
    expect(photosLeft(PhotoState(at: at, stopped: 'paused', left: 3)), false, reason: 'the person stopped it');
  });

  group('what starts a backup', () {
    test('the next set time: on the minute, never in the past, not ringing every minute', () {
      final days = BackupTiming(mode: 'days', days: const {1}, minute: 13 * 60 + 15); // Mondays
      final monday = DateTime(2026, 11, 9, 13, 0);
      expect(days.next(monday, null), DateTime(2026, 11, 9, 13, 15));
      expect(days.next(DateTime(2026, 11, 9, 13, 15), null), DateTime(2026, 11, 16, 13, 15), reason: 'that one has come');
      const every = BackupTiming(hours: 6);
      final at = DateTime(2026, 11, 9, 12);
      expect(every.next(at, at.subtract(const Duration(hours: 2))), at.add(const Duration(hours: 4)));
      expect(every.next(at, at.subtract(const Duration(hours: 9))), at.add(const Duration(minutes: 15)), reason: 'due, and waiting for something');
    });

    test('the soonest of the photos and the folders', () {
      final now = DateTime(2026, 11, 9, 12);
      final photos = BackupTiming(mode: 'days', days: const {1}, minute: 20 * 60);
      final folder = WatchedFolder('u', 'n', timing: BackupTiming(mode: 'days', days: const {1}, minute: 13 * 60 + 15));
      expect(nextSetTime(photos, null, [folder], now), DateTime(2026, 11, 9, 13, 15));
      expect(nextSetTime(photos, null, [], now), DateTime(2026, 11, 9, 20));
      expect(nextSetTime(null, null, [], now), isNull);
    });

    test('new photos, the charger, Wi-Fi and a restart look through the photos; the regular check and a set time do not', () {
      expect(sourceOf('keptbox-send:photo'), 'photo');
      expect(sourceOf(mediaTask), 'photo', reason: 'still queued from before an update');
      expect(sourceOf(taskName), 'check');
      for (final s in ['photo', 'charger', 'wifi', 'restart']) {
        expect(sourceLooks(s), isTrue, reason: s);
      }
      for (final s in ['check', 'time']) {
        expect(sourceLooks(s), isFalse, reason: s);
      }
    });

    test('iOS: its one task looks through the photos every time, as nothing there hears a new one (ADR 0088)', () {
      expect(sourceOf(iosBackupTask), 'ios');
      expect(sourceLooks('ios'), isTrue);
    });

    test('iOS is asked for its task: at once, at the next set time, on a charger, or not at all (ADR 0088)', () {
      final now = DateTime(2026, 11, 9, 12);
      ({Duration delay, bool charger})? ask({bool camera = true, BackupTiming? timing, PhotoState? state, List<WatchedFolder> folders = const [], bool chargerPref = false}) =>
          iosRequest(cameraOn: camera, timing: timing, photosRan: now.subtract(const Duration(hours: 1)), state: state, folders: folders, chargerPref: chargerPref, now: now);
      expect(ask(camera: false), isNull, reason: 'nothing to back up: the task is taken away');
      expect(ask()!.delay, Duration.zero, reason: 'photos as they come: every run looks');
      expect(ask()!.charger, isFalse);
      expect(ask(chargerPref: true)!.charger, isTrue);
      const evening = BackupTiming(mode: 'days', minute: 20 * 60);
      expect(ask(timing: evening)!.delay, const Duration(hours: 8), reason: 'photos at a set time: not before it');
      expect(ask(timing: evening, state: PhotoState(at: now, left: 3))!.delay, Duration.zero, reason: 'something was left');
      final folder = WatchedFolder('ios-folder:x', 'Notes', timing: const BackupTiming(hours: 6), lastRun: now.subtract(const Duration(hours: 2)));
      final r = ask(camera: false, folders: [folder])!;
      expect(r.delay, const Duration(hours: 4), reason: 'a folder every 6 hours, last 2 hours ago');
      expect(r.charger, isFalse);
      expect(ask(folders: [folder])!.delay, Duration.zero, reason: 'photos as they come do not wait for the folder\'s time');
      expect(ask(camera: false, folders: [WatchedFolder('ios-folder:n', 'New')])!.delay, Duration.zero, reason: 'a folder never backed up is due now, not in 15 minutes');
      final charging = WatchedFolder('ios-folder:y', 'Big', chargerOnly: true, lastRun: now);
      expect(ask(camera: false, folders: [charging])!.charger, isTrue, reason: 'all that is set waits for a charger');
      expect(ask(camera: false, folders: [charging, folder])!.charger, isFalse, reason: 'one that does not wait keeps it from waiting');
    });
  });

  group('what happened', () {
    late Directory place;
    setUp(() async {
      place = await Directory.systemTemp.createTemp('log');
      BackupLog.place = () async => place;
    });
    tearDown(() => place.delete(recursive: true));

    test('it keeps lines in order, and stays small: the oldest go', () async {
      await BackupLog.add('first', at: DateTime(2026, 11, 9, 13, 15, 2));
      expect(await BackupLog.read(), '2026-11-09 13:15:02 first\n');
      final long = 'x' * 900;
      for (var i = 0; i < 90; i++) {
        await BackupLog.add('$i $long');
      }
      final text = await BackupLog.read();
      expect(text.length, lessThanOrEqualTo(BackupLog.limit));
      expect(text, isNot(contains('first')));
      expect(text, contains('89 x'));
      expect(text.split('\n').first, matches(RegExp(r'^\d{4}-\d\d-\d\d ')), reason: 'whole lines only');
    });

    test('clearing leaves nothing, and nothing goes wrong without a file', () async {
      await BackupLog.add('a');
      await BackupLog.clear();
      expect(await BackupLog.read(), '');
      await BackupLog.clear();
    });
  });

  final now = DateTime(2026, 11, 2, 9); // a Monday

  group('whether a job goes through the photos', () {
    bool wanted({bool cameraOn = true, BackupTiming? timing, DateTime? ranAt, bool newPhoto = false, PhotoState? state, bool charging = false, bool wifi = true}) =>
        photosWanted(cameraOn: cameraOn, timing: timing, ranAt: ranAt, newPhoto: newPhoto, state: state, now: now, charging: charging, wifi: wifi);
    PhotoState ago(Duration d, {int left = 0, int failed = 0, String? stopped, bool open = false}) => PhotoState(at: now.subtract(d), left: left, failed: failed, stopped: stopped, open: open);
    const soon = Duration(minutes: 20);

    // The phone's clock was set right, two days back: the next backup waited for it to come by again.
    test('a clock set back does not make it wait for days', () {
      const back = Duration(days: -2);
      expect(const BackupTiming(hours: 24).due(now, now.add(const Duration(days: 2))), true);
      expect(const BackupTiming(hours: 24).due(now, now.add(const Duration(minutes: 1))), false, reason: 'the phone put its clock right by a little: it ran just now');
      expect(wanted(state: ago(back, failed: 1)), true);
      expect(wanted(state: ago(back, left: 3, stopped: 'paused')), true);
      expect(wanted(state: ago(const Duration(seconds: -5), left: 3, stopped: 'paused')), false, reason: 'Stop was pressed just now');
      expect(wanted(state: ago(back)), false, reason: 'nothing to go all the same');
    });

    test('off is off, whatever else', () => expect(wanted(cameraOn: false, newPhoto: true), false));
    test('never looked: it looks', () => expect(wanted(), true));
    test('a new photo goes', () => expect(wanted(newPhoto: true, state: ago(soon)), true));
    test('all done and nothing new costs nothing', () => expect(wanted(state: ago(soon)), false));
    // It did after six hours, through all albums (the owner, 2026-12-23): the phone says when there is something (ADR 0089).
    test('all done stays done, however long ago', () => expect(wanted(state: ago(photosAtLeast * 9)), false));

    test('a run that stopped short goes on at the next check, with no new photo', () {
      expect(wanted(state: ago(soon, left: 30, stopped: 'network down')), true);
      expect(wanted(state: ago(soon, left: 30)), true);
    });
    test('a run Android ended without a word goes on too', () => expect(wanted(state: ago(soon, open: true)), true));

    test('stopped by the person holds, until the charger or a good while', () {
      final held = ago(soon, left: 30, stopped: 'paused');
      expect(wanted(state: held), false);
      expect(wanted(state: held, newPhoto: true), false);
      expect(wanted(state: held, charging: true), true, reason: 'the owner plugged it in and waited');
      expect(wanted(state: ago(photosAtLeast, left: 30, stopped: 'paused')), true);
      expect(wanted(state: ago(soon, stopped: 'paused')), false, reason: 'nothing left: only the usual sweep');
    });

    test('waiting for Wi-Fi looks once there is Wi-Fi', () {
      final waiting = ago(soon, left: 30, stopped: 'wifi');
      expect(wanted(state: waiting, wifi: false), false);
      expect(wanted(state: waiting, wifi: true), true);
    });

    test('one bad file is tried hourly, not at every check', () {
      expect(wanted(state: ago(soon, failed: 1)), false);
      expect(wanted(state: ago(const Duration(hours: 1), failed: 1)), true);
    });

    test('on a schedule the schedule decides, and a stop still holds', () {
      const timing = BackupTiming(hours: 6);
      expect(wanted(timing: timing, ranAt: now.subtract(const Duration(hours: 1)), newPhoto: true), false);
      expect(wanted(timing: timing, ranAt: now.subtract(const Duration(hours: 7))), true);
      expect(wanted(timing: timing, state: ago(soon, left: 3, stopped: 'paused')), false);
    });

    test('only an unbroken run counts as finished', () {
      expect(ago(soon).finished, true);
      expect(ago(soon, left: 1).finished, false);
      expect(ago(soon, failed: 1).finished, false);
      expect(ago(soon, stopped: 'wifi').finished, false);
      expect(ago(soon, open: true).finished, false);
    });
  });

  group('photos on a schedule', () {
    setUp(() => SharedPreferences.setMockInitialValues({}));

    test('with no schedule they go as they come', () async {
      expect(await loadCameraTiming(), isNull);
      expect(await photosDue(now), true);
    });

    test('every few hours, counted from the last run that finished', () async {
      await saveCameraTiming(const BackupTiming(hours: 6));
      expect(await photosDue(now), true, reason: 'never ran');
      await markPhotosRan(now.subtract(const Duration(hours: 1)));
      expect(await photosDue(now), false);
      await markPhotosRan(now.subtract(const Duration(hours: 6)));
      expect(await photosDue(now), true);
    });

    test('on chosen days, at a time', () async {
      await saveCameraTiming(const BackupTiming(mode: 'days', days: {1}, minute: 8 * 60));
      await markPhotosRan(DateTime(2026, 11, 1, 20));
      expect(await photosDue(DateTime(2026, 11, 2, 7)), false, reason: 'too early');
      expect(await photosDue(now), true);
      await markPhotosRan(now);
      expect(await photosDue(DateTime(2026, 11, 2, 23)), false, reason: 'has run today');
      expect(await photosDue(DateTime(2026, 11, 3, 9)), false, reason: 'not a chosen day');
    });

    test('going back to as they come forgets the schedule', () async {
      await saveCameraTiming(const BackupTiming(hours: 6));
      await markPhotosRan(now);
      await saveCameraTiming(null);
      expect(await loadCameraTiming(), isNull);
      expect(await photosDue(now), true);
    });

    group('a run', () {
      late Directory dir;
      Api api(int status) => Api('https://k', token: 't', client: MockClient((r) async {
            if (nothingThere(r.url) case final said?) return http.Response(said, 200);
            if (status != 201) return http.Response('{"error":{"code":"x","message":"no"}}', status);
            if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
            if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
            return http.Response('', 201, headers: {'kept-node-id': 'n'});
          }));
      Future<FakePhone> phone() async {
        final f = await File('${dir.path}/a.jpg').writeAsString('photo');
        return FakePhone([MediaItem('a', 'a.jpg', () async => f)]);
      }

      setUp(() async {
        Notify.off = true;
        dir = await Directory.systemTemp.createTemp('timing');
        lockFile = () async => File('${dir.path}/backup.lock');
        SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true});
        await saveCameraTiming(const BackupTiming(hours: 6));
      });
      tearDown(() => dir.delete(recursive: true));

      test('that finished starts the wait for the next', () async {
        expect(await photosDue(DateTime.now()), true);
        await BackupMonitor.runHere(api(201), await phone(), 'root');
        expect(await photosDue(DateTime.now()), false);
      });

      test('says what is left, and is not called finished', () async {
        await BackupMonitor.runHere(api(503), await phone(), 'root');
        final state = await loadPhotoState();
        expect((state!.left, state.open, state.finished), (1, false, false));
      });

      test('a run that finished is called finished', () async {
        await BackupMonitor.runHere(api(201), await phone(), 'root');
        final state = await loadPhotoState();
        expect((state!.left, state.finished), (0, true));
      });

      test('a run that is never heard of again counts as cut off', () async {
        await markRunOpen(DateTime.now());
        expect((await loadPhotoState())!.open, true);
      });

      test('a run of folders alone says nothing about the photos', () async {
        await BackupMonitor.runHere(api(503), await phone(), 'root');
        await BackupMonitor.runHere(api(201), await phone(), 'root', photos: false);
        expect((await loadPhotoState())!.left, 1);
      });

      test('that was cut short goes again at the next check', () async {
        await BackupMonitor.runHere(api(503), await phone(), 'root');
        expect(await photosDue(DateTime.now()), true);
      });

      group('when the battery has to last', () {
        tearDown(() => phoneRests = () async => null);

        for (final why in ['battery', 'saver']) {
          test('$why: one that starts by itself stops, says why, and goes on by itself later', () async {
            phoneRests = () async => why;
            final r = await BackupMonitor.runHere(api(201), await phone(), 'root');
            expect((r.stopped, r.sent), (why, 0));
            final state = (await loadPhotoState())!;
            expect((state.stopped, state.paused, photosLeft(state)), (why, false, true));
            phoneRests = () async => null; // on the charger
            final then = await BackupMonitor.runHere(api(201), await phone(), 'root');
            expect((then.stopped, then.sent), (null, 1));
          });
        }

        test('one the person started goes on', () async {
          phoneRests = () async => 'battery';
          final r = await BackupMonitor.runHere(api(201), await phone(), 'root', allFolders: true);
          expect((r.stopped, r.sent), (null, 1));
        });
      });

      group('when the phone is hot', () {
        tearDown(() => phoneHeat = () async => (level: 0, celsius: 30.0));

        test('off to start with: only hot, one that starts by itself goes on; far too hot it stops (K1039)', () async {
          phoneHeat = () async => (level: 1, celsius: 44.0);
          final warm = await BackupMonitor.runHere(api(201), await phone(), 'root');
          expect((warm.stopped, warm.sent), (null, 1));
          phoneHeat = () async => (level: 2, celsius: 47.0);
          final hot = await BackupMonitor.runHere(api(201), await phone(), 'root');
          expect(hot.stopped, 'hot');
        });

        test('chosen: one that starts by itself does not start, says why, and waits to go on', () async {
          await (await SharedPreferences.getInstance()).setBool(pauseHotKey, true);
          addTearDown(() async => (await SharedPreferences.getInstance()).remove(pauseHotKey));
          phoneHeat = () async => (level: 1, celsius: 44.0);
          final r = await BackupMonitor.runHere(api(201), await phone(), 'root');
          expect((r.stopped, r.sent), ('hot', 0));
          expect(await waitsToCool(), true);
          final state = (await loadPhotoState())!;
          expect((state.stopped, state.paused, photosLeft(state)), ('hot', false, true), reason: 'it goes on by itself, unlike a stop by the person');
        });

        test('one the person started goes on, until it is far too hot', () async {
          phoneHeat = () async => (level: 1, celsius: 44.0);
          final warm = await BackupMonitor.runHere(api(201), await phone(), 'root', allFolders: true);
          expect((warm.stopped, warm.sent), (null, 1));
          phoneHeat = () async => (level: 2, celsius: 47.0);
          final hot = await BackupMonitor.runHere(api(201), await phone(), 'root', allFolders: true);
          expect(hot.stopped, 'hot');
        });

        test('cooled, the next one runs and nothing waits any more', () async {
          await (await SharedPreferences.getInstance()).setBool(pauseHotKey, true);
          addTearDown(() async => (await SharedPreferences.getInstance()).remove(pauseHotKey));
          phoneHeat = () async => (level: 1, celsius: 44.0);
          await BackupMonitor.runHere(api(201), await phone(), 'root');
          phoneHeat = () async => (level: 0, celsius: 35.0);
          final r = await BackupMonitor.runHere(api(201), await phone(), 'root');
          expect((r.stopped, r.sent), (null, 1));
          expect(await waitsToCool(), false);
        });
      });

      test('without the photos does not move their time', () async {
        await BackupMonitor.runHere(api(201), await phone(), 'root', photos: false);
        expect(await photosDue(DateTime.now()), true);
      });
    });
  });

  group('folders kept in the vault, with it locked', () {
    late Directory dir;
    late List<String> items;
    final seed = List.filled(32, 3), box = List.filled(32, 4);
    Map<String, Object?>? vaultThere; // what the server says of the vault
    Api api() => Api('https://k', token: 't', client: MockClient((r) async {
          if (r.url.path.endsWith('/me/vault') && vaultThere != null) return http.Response(jsonEncode(vaultThere), 200);
          if (nothingThere(r.url) case final said?) return http.Response(said, 200);
          if (r.url.path.contains('/me/vault/items/')) {
            items.add(jsonDecode(r.body)['meta']);
            return http.Response('{}', 200);
          }
          if (r.url.path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'vf', 'name': 'KeptBox Vault', 'kind': 'dir', 'rev': 1}), 200);
          if (r.url.path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
          if (r.method == 'PATCH') return http.Response('', 204, headers: {'kept-node-id': 'n', 'upload-offset': '4'});
          return http.Response('', 201, headers: {'location': '/api/v1/uploads/u', 'kept-node-id': 'n'});
        }));
    setUp(() async {
      Notify.off = true;
      dir = await Directory.systemTemp.createTemp('locked');
      lockFile = () async => File('${dir.path}/backup.lock');
      dropPlace = () async => Directory('${dir.path}/drop');
      items = [];
      SharedPreferences.setMockInitialValues({});
      await addFolder(PickedFolder('uri', 'Signal'));
      final all = await watchedFolders();
      await updateFolder(all.single.uri, (now) => now.copyWith(toVault: true, wifiOnly: false));
    });
    tearDown(() => dir.delete(recursive: true));

    testWidgets('a phone that may drops them, sealed', (tester) async {
      await tester.runAsync(() async {
        final res = await BackupMonitor.runHere(api(), FakePhone([]), 'root', folderPhone: _OneFile(dir), dropperFor: (_) async => Dropper(seed, box), allFolders: true);
        expect(res.sent, 1);
        expect(items.single, startsWith(droppedPrefix));
      });
    });

    testWidgets('one that may not leaves them for when the vault is open', (tester) async {
      await tester.runAsync(() async {
        final res = await BackupMonitor.runHere(api(), FakePhone([]), 'root', folderPhone: _OneFile(dir), dropperFor: (_) async => null, allFolders: true);
        expect(res.sent, 0);
        expect(items, isEmpty);
      });
    });

    // It said "last backup: a moment ago" of a folder nothing had gone of, and "everything you chose is on your server".
    testWidgets('one that may not does not say they were backed up, and no run begins for them until the vault is opened', (tester) async {
      await tester.runAsync(() async {
        Future<BackupResult> go({FolderPhone? phone, bool all = false}) => BackupMonitor.runHere(api(), FakePhone([]), 'root', folderPhone: phone ?? _OneFile(dir), dropperFor: (_) async => null, allFolders: all);
        await go(all: true);
        var f = (await watchedFolders()).single;
        final now = DateTime.now();
        expect((f.lastRun, f.unfinished, f.forOpen), (null, false, true));
        expect((f.dueNow(now, charging: true), f.dueNow(now.add(const Duration(days: 9)), charging: true)), (false, false));
        expect(folderWait(f, phone: const PhoneNow(charging: true, wifi: true), now: now), const Wait(Why.vault));
        expect(nextSetTime(null, null, [f], now), isNull);
        // With nothing new there is nothing to wait for.
        await go(phone: _OneFile(dir)..remembered = {'vault|uri|a.backup': '4:1'}, all: true);
        f = (await watchedFolders()).single;
        expect((f.lastRun != null, f.forOpen), (true, false));
        // Turned back to My files, or allowed after all, it goes as ever.
        await foldersForOpen([f], true);
        expect((await updateFolder('uri', (now) => now.copyWith(toVault: false))).single.forOpen, false);
      });
    });

    testWidgets('a vault that was started over gets nothing sealed for the old one: nobody could open it', (tester) async {
      await tester.runAsync(() async {
        final mine = await createVault('the first vault'), other = await createVault('quite another');
        final d = Dropper(seed, box, of: await marksOf(mine.header));
        void says(Object? header) => vaultThere = {'header': header, 'revision': 3, 'app_only': false};
        addTearDown(() => vaultThere = null);
        says(jsonEncode(other.header));
        Future<BackupResult> go() => BackupMonitor.runHere(api(), FakePhone([]), 'root', folderPhone: _OneFile(dir), dropperFor: (_) async => d, allFolders: true);
        expect(((await go()).sent, items.length, (await watchedFolders()).single.forOpen), (0, 0, true));
        says(null); // deleted, and none made yet
        expect(((await go()).sent, items.length), (0, 0));
        says(jsonEncode(mine.header));
        expect(((await go()).sent, items.length, (await watchedFolders()).single.forOpen), (1, 1, false));
      });
    });

    testWidgets('never beside another run', (tester) async {
      await tester.runAsync(() async {
        final other = RunLock(await lockFile());
        expect(other.take(), true);
        final v = Vault(api(), 'root', Directory('${dir.path}/open'));
        final res = await BackupMonitor.runHere(api(), FakePhone([]), 'root', photos: false, only: {'uri'}, vault: v, folderPhone: _OneFile(dir));
        expect((res.elsewhere, res.sent, items.length), (true, 0, 0));
        other.release();
      });
    });
  });

  group('what was sent', () {
    test('remembers where it went, and older entries still read', () {
      final back = SentFile.fromJson(jsonDecode(jsonEncode(SentFile('a.jpg', 1, 2, id: 'p', node: 'n'))));
      expect(back.node, 'n');
      expect(SentFile.fromJson({'n': 'a.jpg', 's': 1, 'a': 2}).node, isNull);
    });

    Future<(int, int)> tapped(WidgetTester tester, SentFile f) async {
      var opened = 0, folders = 0;
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: SentRow(file: f, onOpen: () => opened++, onFolder: () => folders++))));
      await tester.pumpAndSettle();
      await tester.tap(find.byType(SentRow), warnIfMissed: false);
      await tester.pumpAndSettle();
      if (find.byType(IconButton).evaluate().isNotEmpty) {
        await tester.tap(find.byType(IconButton));
        await tester.pumpAndSettle();
      }
      return (opened, folders);
    }

    testWidgets('a tap opens it, the folder button goes to its folder', (tester) async {
      expect(await tapped(tester, SentFile('a.jpg', 1, 2, node: 'n')), (1, 1));
    });

    testWidgets('one sent into the vault has the lock and no name, and a tap opens the vault; no folder button', (tester) async {
      final back = SentFile.fromJson(jsonDecode(jsonEncode(SentFile('a.jpg', 1, 2, vault: 'Signal/2026'))));
      expect(back.vault, 'Signal/2026');
      expect(await tapped(tester, back), (1, 0));
      expect(find.byIcon(LucideIcons.lock), findsOneWidget);
      expect(find.text('a.jpg'), findsNothing, reason: 'its name only in the vault');
      expect(find.text('A file sent to the vault'), findsOneWidget);
    });

    testWidgets('one that did not arrive, or from before, has nowhere to go', (tester) async {
      expect(await tapped(tester, SentFile('a.jpg', 0, 2, failed: true)), (0, 0));
      expect(await tapped(tester, SentFile('a.jpg', 1, 2)), (0, 0));
    });
  });

  testWidgets('the backup page: sent, left and time left side by side, then the percent with what goes and the speed; no bar', (tester) async {
    final live = LiveBackup(total: 30, done: 5, sent: 5, speed: (373 << 10).toDouble(), at: 1, bytes: 5 << 20, files: [LiveFile('k1', 'IMG_1.jpg', 4 << 20, sent: 1 << 20, started: 0), LiveFile('k2', 'clip.mp4', 40 << 20, started: 1000)]);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupRunPanel(live: live))));
    expect(find.text('5'), findsOneWidget);
    expect(find.text('Sent'), findsOneWidget);
    expect(find.text('25'), findsOneWidget);
    expect(find.text('Left'), findsOneWidget);
    expect(find.text('Time left'), findsOneWidget);
    expect(find.textContaining('2 files at once'), findsOneWidget);
    // The run's percent beside the speed, apart from what is on its way (K705).
    expect(find.textContaining(RegExp(r'^\d+% · ' + RegExp.escape('${formatSize(373 << 10)}/s') + r'$')), findsOneWidget, reason: 'the percent beside the speed');
    expect(find.textContaining(RegExp(r'%.*files at once|files at once.*%')), findsNothing);
    expect(find.byType(LinearProgressIndicator), findsNothing, reason: 'no bar');
    final sent = tester.getTopLeft(find.text('Sent')), left = tester.getTopLeft(find.text('Left')), time = tester.getTopLeft(find.text('Time left'));
    expect((left.dx - sent.dx - (time.dx - left.dx)).abs() < 2, true, reason: 'evenly spread');
  });

  testWidgets('a run whose server is away says that, on every page, in place of a speed (ADR 0067)', (tester) async {
    final live = LiveBackup(total: 30, done: 8, sent: 8, away: true, at: 1, bytes: 5 << 20, files: [LiveFile('k1', 'IMG_1.jpg', 4 << 20, sent: 1 << 20, started: 0)]);
    for (final page in [BackupRunPanel(live: live), BackupOverview(live: live), BackupLine(monitor: BackupMonitor()..live = live, onTap: () {})]) {
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: page)));
      expect(find.text('Your server cannot be reached, at home or from outside'), findsOneWidget, reason: '$page');
      expect(find.textContaining('/s'), findsNothing);
    }
    expect(runningDetail(live), contains('cannot be reached'), reason: 'the notification too');
  });

  testWidgets('the backup page says how much of how much when it is known (K1702)', (tester) async {
    final live = LiveBackup(total: 6964, done: 2855, sent: 2855, speed: 1.1 * 1024 * 1024, at: 1, bytes: 120 << 20, bytesTotal: 380 << 20, bytesDone: 156 << 20);
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: BackupRunPanel(live: live))));
    expect(find.text('2,855'), findsOneWidget);
    expect(find.text('4,109'), findsOneWidget);
    expect(tester.widget<Text>(find.byKey(const ValueKey('run-size'))).data, '156 MB / 380 MB');
  });

  group('a run by size (K1702)', () {
    test('how far and how long go by bytes when the whole is known: a few large videos weigh what they weigh', () {
      // 10 files done of 12, but the two left are 90 of the 100 MB.
      final l = LiveBackup(total: 12, done: 10, speed: (1 << 20).toDouble(), bytesTotal: 100 << 20, bytesDone: 10 << 20, files: [LiveFile('v', 'clip.mp4', 45 << 20, sent: 5 << 20)]);
      expect(l.fraction, closeTo(.15, 1e-9));
      expect(l.left, const Duration(seconds: 85), reason: '85 MB to go at 1 MB/s');
    });

    test('not known (photos): by the count, as before', () {
      final l = LiveBackup(total: 10, done: 5, speed: 100, bytes: 1000);
      expect(l.fraction, .5);
    });

    test('survives the file that tells the app how the other run goes', () {
      final l = LiveBackup.fromJson(jsonDecode(jsonEncode(LiveBackup(total: 3, bytesTotal: 900, bytesDone: 300, where: 'WhatsApp', inFolders: true))));
      expect((l.bytesTotal, l.bytesDone, l.where, l.inFolders), (900, 300, 'WhatsApp', true));
      final old = LiveBackup.fromJson({'t': 1, 'd': 0, 's': 0, 'f': 0, 'n': null, 'v': 0, 'l': false, 'a': 0});
      expect(old.bytesTotal, 0, reason: 'written by an older build');
    });

    test('a count has its thousands apart as the language writes them', () {
      expect(formatCount(6964), '6,964');
      expect(formatCount(999), '999');
      expect(formatCount(1234567), '1,234,567');
      I18n.language = 'tr';
      addTearDown(() => I18n.language = 'en');
      expect(formatCount(6964), '6.964');
    });
  });

  group('the overview on Transfers (K1702)', () {
    // The app's own font: the test's has wide square letters, and what fits in the app would not here.
    setUpAll(() async {
      final loader = FontLoader('Instrument Sans');
      for (final weight in ['Regular', 'Medium', 'SemiBold', 'Bold']) {
        loader.addFont(File('assets/fonts/InstrumentSans-$weight.ttf').readAsBytes().then(ByteData.sublistView));
      }
      await loader.load();
    });

    Future<void> show(WidgetTester tester, LiveBackup l) async {
      tester.view.physicalSize = const Size(360, 740);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: ListView(children: [BackupOverview(live: l)]))));
      await tester.pump();
    }

    testWidgets('while it sends: what, the percent, a bar, how much of how much, how fast, how many and how long', (tester) async {
      await show(tester, LiveBackup(total: 6964, done: 2855, speed: (1 << 20).toDouble(), at: 1, bytes: 120 << 20, bytesTotal: 380 << 20, bytesDone: 156 << 20, where: 'WhatsApp', inFolders: true, files: [LiveFile('a', 'VID-31.mp4', 500 << 10, sent: 0), LiveFile('b', 'IMG-1.jpg', 30 << 10)]));
      expect(find.text('Backing up WhatsApp'), findsOneWidget);
      expect(tester.widget<Text>(find.byKey(const ValueKey('overview-percent'))).data, '41%');
      expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, closeTo(156 / 380, 1e-9));
      expect(tester.widget<Text>(find.byKey(const ValueKey('overview-size'))).data, '156 MB / 380 MB');
      expect(find.text('Uploaded'), findsOneWidget);
      expect(find.text('1.0 MB/s'), findsOneWidget);
      expect(tester.widget<Text>(find.byKey(const ValueKey('overview-files'))).data, '2,855 / 6,964');
      expect(find.text('3 min'), findsOneWidget, reason: '224 MB at 1 MB/s');
      expect(find.text('2 files at once'), findsOneWidget);
      // Two by two, nothing cut at a phone's width.
      for (final p in tester.renderObjectList<RenderParagraph>(find.byType(RichText))) {
        expect(p.didExceedMaxLines, false, reason: p.text.toPlainText());
      }
      expect(tester.getTopLeft(find.text('Uploaded')).dy, lessThan(tester.getTopLeft(find.text('Files')).dy));
      expect(tester.getTopLeft(find.text('Uploaded')).dx, tester.getTopLeft(find.text('Files')).dx);
      expect(find.text('Stop'), findsOneWidget);
    });

    testWidgets('while it looks: where and how far, and no figures yet', (tester) async {
      await show(tester, LiveBackup(looking: true, inFolders: true, where: 'WhatsApp', step: 1, steps: 1, checked: 3120, found: 3120));
      expect(find.text('Looking through WhatsApp'), findsOneWidget);
      expect(find.text('3,120 files · 3,120 new'), findsOneWidget);
      expect(find.byKey(const ValueKey('overview-percent')), findsNothing);
      expect(find.text('Uploaded'), findsNothing);
      expect(tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value, isNull, reason: 'it moves: not frozen');
    });
  });

  test('how long, in the words of the language', () {
    expect(shortTime(const Duration(minutes: 12)), '12 min');
    expect(shortTime(const Duration(hours: 1, minutes: 5)), '1 h 5 min');
    expect(shortTime(const Duration(seconds: 20)), '< 1 min');
  });

  testWidgets('excluded types are pills: typed with or without the dot, a comma makes one, a cross takes it away', (tester) async {
    List<String>? now;
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: Scaffold(body: TypePills(types: const ['log'], onChanged: (v) => now = v))));
    expect(find.text('.log'), findsOneWidget);
    await tester.enterText(find.byType(TextField), 'avif, .TMP,');
    await tester.pump();
    expect(now, ['log', 'avif', 'tmp']);
    expect(find.text('.avif'), findsOneWidget);
    expect(find.text('.tmp'), findsOneWidget);
    await tester.enterText(find.byType(TextField), '.avif');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pump();
    expect(find.text('.avif'), findsOneWidget, reason: 'the same twice is one');
    await tester.tap(find.byTooltip('Remove').first);
    await tester.pump();
    expect(now, ['avif', 'tmp']);
    expect(find.text('.log'), findsNothing);
  });
}
