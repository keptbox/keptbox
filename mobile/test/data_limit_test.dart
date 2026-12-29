import 'dart:convert';
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/connection.dart';
import 'package:keptbox/data_limit.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/folder_clear.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/screens/backup.dart';
import 'package:keptbox/screens/shell.dart';
import 'package:keptbox/ui/theme.dart';
import 'package:keptbox/vault.dart' show Dropper;
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

const anyNetwork = MediaRules(photosOnData: true, videosOnData: true);

class _Leaves implements ClearingPhone {
  final asked = <String>[], gone = <String>[];
  @override
  Future<bool> canDelete(WatchedFolder f) async {
    asked.add(f.uri);
    return true;
  }

  @override
  Future<String?> sum(WatchedFolder f, FolderEntry e) async => 'x';
  @override
  Future<bool> deleteAs(WatchedFolder f, FolderEntry e) async {
    gone.add(e.path);
    return true;
  }
}

class _Folders implements FolderPhone {
  _Folders(this.dir, this.files, this.phone);
  final Directory dir;
  final Map<String, List<FolderEntry>> files;
  final FakePhone phone;
  final listed = <String>[];
  Map<String, String> remembered = {};
  @override
  Future<bool> onWifi() async => phone.wifi;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async {
    listed.add(f.uri);
    return files[f.uri]!;
  }

  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => FileData(await File('${dir.path}/f-${e.id}').writeAsBytes(List.filled(e.size, 1)));
  @override
  Future<Map<String, String>> seen() async => {...remembered};
  @override
  Future<void> saveSeen(Map<String, String> seen) async => remembered = {...seen};
  @override
  Future<Map<String, String>> placeIds() async => {};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async {}
  @override
  Future<String?> upload(String key) async => null;
  @override
  Future<void> saveUpload(String key, String? location) async {}
}

// The backup's limit on mobile data (K7207): a file that would go over it is not started.
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late int bytes; // what reached the server
  late List<String> began;
  late Map<String, (int, int)> open; // an upload on the server: what it has, of how much
  var failAfterFirstByte = false;
  late List<String> dropped; // uploads the phone gave up
  void Function()? onPart; // after a part has arrived

  setUp(() async {
    Notify.off = true;
    dir = await Directory.systemTemp.createTemp('data');
    lockFile = () async => File('${dir.path}/backup.lock');
    bytes = 0;
    began = [];
    open = {};
    failAfterFirstByte = false;
    dropped = [];
    onPart = null;
    SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true, 'camera-videos-data': true});
    dataClock = () => DateTime(2026, 12, 12);
  });
  tearDown(() async {
    dataClock = DateTime.now;
    await dir.delete(recursive: true);
  });

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        final path = r.url.path;
        if (path.endsWith('/children') && r.method == 'GET') return http.Response('{"items":[]}', 200);
        if (path.endsWith('/children')) return http.Response(jsonEncode({'id': 'd-${jsonDecode(r.body)['name']}', 'name': jsonDecode(r.body)['name'], 'kind': 'dir'}), 201);
        if (path.contains('/nodes/') && r.method == 'GET') return http.Response(jsonEncode({'id': path.split('/').last, 'name': 'd', 'kind': 'dir'}), 200);
        if (r.method == 'POST' && path.endsWith('/uploads')) {
          final meta = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
          began.add(meta['filename']!);
          final at = '/api/v1/uploads/${began.length}';
          open[at] = (0, int.parse(r.headers['Upload-Length']!));
          return http.Response('', 201, headers: {'location': at});
        }
        if (r.method == 'HEAD') return http.Response('', 200, headers: {'upload-offset': '${open[path]!.$1}', 'upload-length': '${open[path]!.$2}'});
        if (r.method == 'PATCH') {
          if (failAfterFirstByte) return http.Response('', 400);
          bytes += r.bodyBytes.length;
          final (got, all) = open[path]!;
          final now = got + r.bodyBytes.length;
          open[path] = (now, all);
          onPart?.call();
          return http.Response('', 204, headers: {if (now == all) 'kept-node-id': 'n', 'upload-offset': '$now'});
        }
        if (r.method == 'DELETE') dropped.add(path);
        return http.Response('{}', 200);
      }))..wait = (_) async {};

  MediaItem item(String id, int size, {bool video = false, List<String>? opened}) => MediaItem(id, '$id.${video ? 'mp4' : 'jpg'}', () async {
        opened?.add(id);
        return File('${dir.path}/$id')..writeAsBytesSync(List.generate(size, (i) => id.codeUnitAt(i % id.length)));
      }, isVideo: video);

  Future<BackupResult> photos(FakePhone phone, MobileData data, {int width = 1}) => runCameraBackup(api(), phone, 'root', rules: anyNetwork, data: data, width: width);

  group('photos', () {
    test('at 99 of 100 a photo of 3 is not started, and not a byte of it goes; a smaller one still does', () async {
      final phone = FakePhone([item('three', 3), item('one', 1)])..wifi = false, data = MobileData(limit: 100, used: 99);
      final res = await photos(phone, data);
      expect(began, ['one.jpg']);
      expect((bytes, data.used), (1, 100));
      expect((res.sent, res.over, res.left, res.stopped), (1, 1, 1, 'data'));
    });

    test('several at once never take more than there is together', () async {
      final phone = FakePhone([for (var i = 0; i < 9; i++) item('p$i', 40)])..wifi = false, data = MobileData(limit: 100);
      final res = await photos(phone, data, width: 5);
      expect((bytes, data.used), (80, 80));
      expect((res.sent, res.over, res.stopped), (2, 7, 'data'));
    });

    test('on Wi-Fi everything goes, and nothing is counted', () async {
      final data = MobileData(limit: 10, used: 10);
      final res = await photos(FakePhone([item('a', 50)]), data);
      expect((res.sent, res.stopped, data.used), (1, null, 10));
    });

    test('with no limit everything goes, and it is counted', () async {
      final data = MobileData();
      final res = await photos(FakePhone([item('a', 50), item('b', 70)])..wifi = false, data);
      expect((res.sent, res.stopped, data.used), (2, null, 120));
    });

    test('reached already: nothing is opened, nor asked of the server', () async {
      final opened = <String>[];
      final res = await photos(FakePhone([item('a', 50, opened: opened)])..wifi = false, MobileData(limit: 10, used: 10));
      expect([...opened, ...began], isEmpty);
      expect((res.over, res.left, res.stopped), (1, 1, 'data'));
    });

    test('big videos do not keep the photos from going, and thousands of them are not all opened', () async {
      final opened = <String>[];
      final phone = FakePhone([for (var i = 0; i < 60; i++) item('v$i', 500, video: true, opened: opened), item('a', 5)])..wifi = false;
      final res = await photos(phone, MobileData(limit: 100));
      expect(began, ['a.jpg']);
      expect(opened.length, 20);
      expect(res.over, 60);
    });

    test('one that goes on counts only what was still to be sent', () async {
      final phone = FakePhone([item('a', 50)])..wifi = false, data = MobileData(limit: 100);
      open['/api/v1/uploads/old'] = (30, 50);
      phone.uploads['a@'] = '/api/v1/uploads/old';
      final res = await photos(phone, data);
      expect((res.sent, bytes, data.used, began.length), (1, 20, 20, 0));
    });

    test('one that failed gives back the room it did not use', () async {
      failAfterFirstByte = true;
      final data = MobileData(limit: 100);
      await photos(FakePhone([item('a', 90)])..wifi = false, data);
      failAfterFirstByte = false;
      expect(data.used, 0);
      expect((await photos(FakePhone([item('b', 90)])..wifi = false, data)).sent, 1);
    });

    test('one that goes on fits when its rest does', () async {
      final phone = FakePhone([item('a', 50)])..wifi = false;
      open['/api/v1/uploads/old'] = (30, 50);
      phone.uploads['a@'] = '/api/v1/uploads/old';
      expect((await photos(phone, MobileData(limit: 100, used: 80))).sent, 1);
    });

    test('waits for Wi-Fi as without it: no checks in between, and a look now and then', () {
      final at = DateTime(2026, 12, 12, 10), state = PhotoState(at: at, left: 3, stopped: 'data');
      bool goes(Duration after, {bool wifi = false}) => photosWanted(cameraOn: true, newPhoto: false, state: state, now: at.add(after), charging: false, wifi: wifi);
      expect(photosLeft(state), false);
      expect((goes(const Duration(hours: 1)), goes(const Duration(hours: 1), wifi: true), goes(const Duration(hours: 6))), (false, true, true));
    });
  });

  // Two parts and a half. Before K7208 it was asked once for each file, and a long video went on over mobile data.
  group('when Wi-Fi ends in the middle of a file', () {
    const part = Api.chunk, size = part * 5 ~/ 2;

    test('a photo that needs Wi-Fi stops there, and goes on from there with the next Wi-Fi', () async {
      final phone = FakePhone([item('a', size)]);
      onPart = () => phone.wifi = false;
      final data = MobileData();
      Future<BackupResult> go() => runCameraBackup(api(), phone, 'root', rules: const MediaRules(), data: data);
      final res = await go();
      expect((bytes, data.used), (part, 0));
      expect((res.sent, res.failed, res.left, res.stopped, dropped.length), (0, 0, 1, 'wifi', 0));
      onPart = null;
      phone.wifi = true;
      expect((await go()).sent, 1);
      expect((bytes, began.length), (size, 1), reason: 'not a byte twice');
    });

    test('allowed on mobile data it goes on, and only what goes over it is counted', () async {
      final phone = FakePhone([item('a', size)]);
      onPart = () => phone.wifi = false;
      final data = MobileData(limit: size);
      expect((await photos(phone, data)).sent, 1);
      expect(data.used, size - part);
    });

    test('its rest over the limit: it stops, and goes on with Wi-Fi', () async {
      final phone = FakePhone([item('a', size)]);
      onPart = () => phone.wifi = false;
      final data = MobileData(limit: part);
      final res = await photos(phone, data);
      expect((bytes, data.used, res.stopped, res.over), (part, 0, 'data', 1));
      onPart = null;
      phone.wifi = true;
      expect((await photos(phone, data)).sent, 1);
      expect(bytes, size);
    });

    test('Wi-Fi back in the middle: from there nothing is counted, and the room is free', () async {
      final phone = FakePhone([item('a', size)])..wifi = false;
      onPart = () => phone.wifi = true;
      final data = MobileData(limit: size);
      expect((await photos(phone, data)).sent, 1);
      expect((data.used, data.fits(size - part), data.fits(size - part + 1)), (part, true, false));
    });

    test('a folder for Wi-Fi alone stops too, and is not through', () async {
      final phone = FakePhone([]);
      onPart = () => phone.wifi = false;
      final folders = _Folders(dir, {'w': [FolderEntry('1', 'a.bin', size, 1), FolderEntry('2', 'b.bin', 5, 1)]}, phone);
      final res = await runFolderBackup(api(), folders, 'root', [WatchedFolder('w', 'W')], data: MobileData());
      expect((res.sent, res.failed, res.stopped, bytes), (0, 0, 'wifi', part));
      expect(folders.remembered, isEmpty);
    });

    test('a sealed file for the locked vault stops, and its half does not stay on the server', () async {
      final phone = FakePhone([]);
      onPart = () => phone.wifi = false;
      final folders = _Folders(dir, {'v': [FolderEntry('1', 'a.bin', size, 1)]}, phone);
      final res = await runDroppedFolders(api(), folders, 'root', Dropper(List.filled(32, 3), List.filled(32, 4)), [WatchedFolder('v', 'V', toVault: true)], Directory('${dir.path}/drop'));
      expect((res.sent, res.failed, res.stopped, bytes, dropped.length), (0, 0, 'wifi', part, 1));
      expect(Directory('${dir.path}/drop').listSync(), isEmpty, reason: 'nothing unsealed stays either');
    });
  });

  group('what was used', () {
    test('is kept for the month and starts again with the next', () async {
      await saveDataLimit(1000);
      final data = await loadMobileData();
      data.begin(300)!
        ..at(100)
        ..at(300)
        ..end();
      data.begin(50)!
        ..at(50)
        ..end();
      await pumpEventQueue();
      final later = await loadMobileData();
      expect((later.used, later.limit), (350, 1000));
      dataClock = () => DateTime(2027, 1, 1);
      expect((await loadMobileData()).used, 0);
    });

    test('is told once a month for a limit', () async {
      await saveDataLimit(1000);
      expect((await tellDataLimit(), await tellDataLimit()), (true, false));
      await saveDataLimit(2000);
      expect((await tellDataLimit(), await tellDataLimit()), (true, false));
      dataClock = () => DateTime(2027, 1, 1);
      expect(await tellDataLimit(), true);
    });
  });

  group('a whole run', () {
    Future<void> watch(List<WatchedFolder> folders) async => (await SharedPreferences.getInstance()).setStringList('camera-folders', [for (final f in folders) jsonEncode(f)]);
    Future<WatchedFolder> folder(String uri) async => (await watchedFolders()).firstWhere((f) => f.uri == uri);

    test('one whose page is still open waits, and goes when one says so by hand', () async {
      final files = {'big': [FolderEntry('1', 'a.bin', 5, 1)]};
      await watch([WatchedFolder('big', 'Big', wifiOnly: false, heldUntil: DateTime.now().add(const Duration(minutes: 5)))]);
      final phone = FakePhone([])..wifi = true;
      await BackupMonitor.runHere(api(), phone, 'root', photos: false, folderPhone: _Folders(dir, files, phone));
      expect((await folder('big')).lastRun, null);
      await BackupMonitor.runHere(api(), phone, 'root', photos: false, only: {'big'}, folderPhone: _Folders(dir, files, phone));
      expect((await folder('big')).lastRun, isNotNull);
    });

    test('what leaves the phone leaves after a run that went through, by the setting as it is then', () async {
      final old = DateTime.now().subtract(const Duration(days: 40)).millisecondsSinceEpoch;
      final files = {'big': [FolderEntry('1', 'a.bin', 5, old)]};
      final leaves = _Leaves();
      await watch([WatchedFolder('big', 'Big', wifiOnly: false, clearAfter: 30)]);
      final phone = FakePhone([])..wifi = true;
      await BackupMonitor.runHere(api(), phone, 'root', photos: false, allFolders: true, folderPhone: _Folders(dir, files, phone), clearing: leaves);
      expect(leaves.asked, ['big'], reason: 'one that was sent this moment does not go yet');
      expect((await folder('big')).lastRun, isNotNull);
      await updateFolder('big', (now) => now.copyWith(clearAfter: () => null));
      await BackupMonitor.runHere(api(), phone, 'root', photos: false, allFolders: true, folderPhone: _Folders(dir, files, phone), clearing: leaves);
      expect(leaves.asked, hasLength(1), reason: 'turned off meanwhile');
      await updateFolder('big', (now) => now.copyWith(clearAfter: () => 30));
      await BackupMonitor.runHere(api(), phone, 'root', photos: false, allFolders: true, folderPhone: _Folders(dir, files, phone), clearing: leaves, stop: () => true);
      expect(leaves.asked, hasLength(1), reason: 'the run was stopped');
      expect(leaves.gone, isEmpty);
    });

    test('photos and folders share the limit; the folder with a file left waits for Wi-Fi, the other is through', () async {
      await saveDataLimit(100);
      await watch([WatchedFolder('big', 'Big', wifiOnly: false), WatchedFolder('small', 'Small', wifiOnly: false)]);
      final phone = FakePhone([item('a', 60)])..wifi = false;
      phone.chosen = {'camera'};
      final folders = _Folders(dir, {'big': [FolderEntry('1', 'big.bin', 50, 1)], 'small': [FolderEntry('2', 'small.bin', 30, 1)]}, phone);
      final res = await BackupMonitor.runHere(api(), phone, 'root', folderPhone: folders);
      expect((res.sent, res.over, res.stopped), (2, 1, 'data'));
      expect(bytes, 90);
      await pumpEventQueue();
      expect((await loadMobileData()).used, 90);
      final big = await folder('big'), small = await folder('small');
      expect((big.unfinished, big.overAt != null, big.lastRun), (true, true, null));
      expect((small.unfinished, small.overAt, small.lastRun != null), (false, null, true));
      final now = DateTime.now();
      expect((big.dueNow(now, charging: false, wifi: false), big.dueNow(now, charging: false, wifi: true)), (false, true), reason: 'not at every check, and at once with Wi-Fi');
      expect(big.dueNow(now.add(const Duration(days: 1)), charging: false, wifi: false), true);

      // Home again: what waited goes, and nothing waits any more.
      phone.wifi = true;
      final later = await BackupMonitor.runHere(api(), phone, 'root', folderPhone: folders);
      expect((later.sent, later.stopped), (1, null));
      expect(((await folder('big')).unfinished, (await folder('big')).overAt), (false, null));
      expect((await loadMobileData()).used, 90);
    });

    test('what goes into a locked vault keeps to it too', () async {
      await saveDataLimit(1000); // of the sealed files, a little larger
      dropPlace = () async => Directory('${dir.path}/drop');
      await watch([WatchedFolder('v', 'Signal', toVault: true, wifiOnly: false)]);
      final phone = FakePhone([])..wifi = false;
      final folders = _Folders(dir, {'v': [FolderEntry('1', 'big.backup', 5000, 1), FolderEntry('2', 'small.backup', 5, 1)]}, phone);
      Future<BackupResult> go() => BackupMonitor.runHere(api(), phone, 'root', folderPhone: folders, dropperFor: (_) async => Dropper(List.filled(32, 3), List.filled(32, 4)));
      final res = await go();
      expect((res.sent, res.over, res.stopped, began.length), (1, 1, 'data', 1));
      expect(folders.remembered.keys.where((k) => !k.contains('\n')), ['vault|v|small.backup']);
      expect((await folder('v')).overAt, isNotNull);
      await pumpEventQueue();
      expect((await loadMobileData()).used, bytes, reason: 'the sealed file, as it went');
      phone.wifi = true;
      expect(((await go()).sent, (await folder('v')).overAt), (1, null));
    });

    test('another limit: what waited goes at the next check, and nothing says it is reached', () async {
      await saveDataLimit(10);
      await watch([WatchedFolder('big', 'Big', wifiOnly: false)]);
      final phone = FakePhone([item('a', 60)])..wifi = false;
      phone.chosen = {'camera'};
      await BackupMonitor.runHere(api(), phone, 'root', folderPhone: _Folders(dir, {'big': [FolderEntry('1', 'big.bin', 50, 1)]}, phone));
      expect((bytes, (await loadLast())!.$2.stopped, (await loadPhotoState())!.stopped), (0, 'data', 'data'));
      await setDataLimit(null);
      expect(((await loadLast())!.$2.stopped, (await loadPhotoState())!.stopped, (await loadPhotoState())!.left), (null, null, 1));
      expect(photosLeft((await loadPhotoState())!), true);
      expect((await folder('big')).dueNow(DateTime.now(), charging: false, wifi: false), true);
    });
  });

  // The owner looked for it and found no row: it was only there with a switch on, and in two places by turns (K7501).
  testWidgets('with mobile data off the limit is there too, in the same place, and says that nothing goes over it', (tester) async {
    tester.view
      ..physicalSize = const Size(1080, 6000)
      ..devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    final server = api();
    final app = App(api: server, me: Me('robin', 'root', 1 << 30), connection: Connection(server, remote: server.base), signOut: () async {});
    final row = find.byKey(const ValueKey('data-limit'));
    for (final (wifiOnly, says) in [(true, 'Backups do not use mobile data now: they wait for Wi-Fi.'), (false, '0 B sent this month')]) {
      SharedPreferences.setMockInitialValues({
        'camera-folders': [jsonEncode(WatchedFolder('content://wa', 'WhatsApp', wifiOnly: wifiOnly))],
      });
      await tester.pumpWidget(MaterialApp(key: ValueKey(wifiOnly), theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
      for (var i = 0; i < 10; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 100));
      }
      expect(row, findsOneWidget);
      expect(find.descendant(of: row, matching: find.text(says)), findsOneWidget);
      expect(find.descendant(of: row, matching: find.text('No limit')), findsOneWidget);
      double top(Finder f) => tester.getTopLeft(f).dy;
      // With what is for all of them, below the cards: not among the photos', nor among a folder's.
      expect(top(row), greaterThan(top(find.text('For all of them'))));
      expect(top(row), greaterThan(top(find.text('Add a folder'))));
      expect(top(row), lessThan(top(find.text('Speed and notifications'))));
    }
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch();
  });

  testWidgets('the limit has one place on the page, says it is for photos and folders together, what went, and can be changed (K7501)', (tester) async {
    tester.view
      ..physicalSize = const Size(1080, 4200)
      ..devicePixelRatio = 3;
    addTearDown(tester.view.reset);
    FlutterSecureStorage.setMockInitialValues({});
    SharedPreferences.setMockInitialValues({
      'camera-folders': [jsonEncode(WatchedFolder('content://wa', 'WhatsApp', wifiOnly: false))],
      'backup-data-used': '2026-12 ${45 << 20}',
    });
    final server = api();
    final app = App(api: server, me: Me('robin', 'root', 1 << 30), connection: Connection(server, remote: server.base), signOut: () async {});
    await tester.pumpWidget(MaterialApp(theme: themeOf(KB.dark, Brightness.dark), home: BackupScreen(app: app)));
    Future<void> settle() async {
      for (var i = 0; i < 10; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 100));
      }
    }

    await settle();
    final row = find.byKey(const ValueKey('data-limit'));
    void says(String limit) {
      expect(find.descendant(of: row, matching: find.text('45 MB sent this month')), findsOneWidget);
      expect(find.descendant(of: row, matching: find.text(limit)), findsOneWidget);
    }

    says('No limit');
    await tester.tap(row);
    await tester.pumpAndSettle();
    expect(find.textContaining('photos and folders together'), findsOneWidget);
    expect([for (final x in ['100 MB', '1 GB', '5 GB']) find.text(x).evaluate().length], [1, 1, 1]);
    await tester.tap(find.text('500 MB'));
    await settle();
    says('500 MB');
    expect((await tester.runAsync(loadMobileData))!.limit, 500 << 20);

    await tester.tap(find.byKey(const ValueKey('data-limit')));
    await tester.pumpAndSettle();
    // Any other amount is typed right there (the owner, 2026-12-13): no row to find first.
    FilledButton save() => tester.widget(find.byKey(const ValueKey('limit-save')));
    expect(save().onPressed, isNull, reason: 'nothing typed yet');
    for (final bad in ['0', 'x', '2000']) {
      await tester.enterText(find.byKey(const ValueKey('limit-field')), bad);
      await tester.pump();
      expect(save().onPressed, isNull, reason: bad);
    }
    await tester.enterText(find.byKey(const ValueKey('limit-field')), '1,5');
    await tester.pump();
    await tester.tap(find.text('Save'));
    await settle();
    says('1.5 GB');
    expect((await tester.runAsync(loadMobileData))!.limit, 3 << 29);

    // Its own amount is in the field the next time, and the keyboard's own button saves as well.
    await tester.tap(find.byKey(const ValueKey('data-limit')));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(find.byKey(const ValueKey('limit-field'))).controller!.text, '1536');
    await tester.tap(find.text('MB'));
    await tester.enterText(find.byKey(const ValueKey('limit-field')), '300');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await settle();
    says('300 MB');
    expect(tester.takeException(), isNull);
    await tester.pumpWidget(const SizedBox());
    BackupMonitor.instance.unwatch(); // its timer would outlive the test
  });
}
