import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/photo_layout.dart';
import 'package:keptbox/photo_news.dart';
import 'package:keptbox/shared_place.dart';
import 'package:photo_manager/photo_manager.dart' show AssetEntity;
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

/// Photos from a date on (issue 3), and the folders they go into (ADR 0107).
void main() {
  const byMonth = PhotoLayout(dates: DateFolders.month);
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late Map<String, (String, String)> folders; // id: the folder it is in, its name
  final refused = <String>{}; // folders the server does not make the first time
  final gone = <String>{}; // deleted there
  late List<String> arrived; // the path of each photo on the server
  late Map<String, String?> albumSaid; // which album each came with
  late List<Map<String, dynamic>> inShared; // the photos of the shared folder

  setUp(() async {
    SharedPreferences.setMockInitialValues({});
    dir = await Directory.systemTemp.createTemp('kb');
    folders = {'root': ('', ''), 'fam': ('', 'Family')};
    arrived = [];
    albumSaid = {};
    inShared = [];
  });
  tearDown(() => dir.delete(recursive: true));

  int at(int year, [int month = 1, int day = 1, int hour = 0]) => DateTime(year, month, day, hour).millisecondsSinceEpoch;

  MediaItem item(String id, int? taken, {bool video = false}) {
    final f = File('${dir.path}/$id')..writeAsStringSync('photo $id');
    return MediaItem(id, '$id.jpg', () async => f, taken: taken, isVideo: video);
  }

  String pathOf(String id) => folders[id]!.$1.isEmpty ? folders[id]!.$2 : '${pathOf(folders[id]!.$1)}/${folders[id]!.$2}'.replaceFirst(RegExp('^/'), '');

  Api api() {
    final open = <String, (String, String)>{};
    return Api('https://k', token: 't', client: MockClient((r) async {
      final path = r.url.path, parts = path.split('/');
      http.Response json(Object o, [int status = 200]) => http.Response.bytes(utf8.encode(jsonEncode(o)), status, headers: {'content-type': 'application/json'});
      if (nothingThere(r.url) case final no?) return http.Response(no, 200);
      if (path.endsWith('/children')) {
        final parent = parts[parts.length - 2];
        if (r.method == 'GET') {
          return json({'items': [
            for (final e in folders.entries)
              if (e.key != 'root' && e.value.$1 == parent) {'id': e.key, 'name': e.value.$2, 'kind': 'dir', 'rev': 1, 'mtime': 0},
            if (parent == 'fam') ...inShared,
          ]});
        }
        final name = jsonDecode(r.body)['name'] as String;
        if (refused.remove(name)) return http.Response('{"message":"The disk is busy."}', 409);
        final there = folders.entries.where((e) => e.value == (parent, name)).firstOrNull?.key;
        final id = there ?? 'f${folders.length}';
        folders[id] = (parent, name);
        return json({'id': id, 'name': name, 'kind': 'dir'}, there == null ? 201 : 200);
      }
      if (path.contains('/uploads') && r.method == 'POST') {
        final meta = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
        final to = '/api/v1/uploads/${open.length}';
        open[to] = (meta['parent_id'] ?? meta['parent']!, meta['filename']!);
        albumSaid[meta['filename']!] = meta['album'];
        return http.Response('', 201, headers: {'location': to, 'upload-offset': '0'});
      }
      if (r.method == 'PATCH') {
        final (folder, name) = open[path]!;
        arrived.add('${pathOf(folder)}/$name');
        return http.Response('', 204, headers: {'kept-node-id': 'n$name', 'upload-offset': '${r.contentLength}'});
      }
      if (path.endsWith('/sha256')) return json({'sha256': 'photo ${parts[parts.length - 2]}', 'rev': 1, 'size': 7});
      if (gone.contains(parts.last)) return http.Response('{"error":{"code":"not_found","message":"no"}}', 404);
      if (parts[parts.length - 2] == 'nodes') return json({'id': parts.last, 'name': folders[parts.last]?.$2 ?? '', 'kind': 'dir', 'rev': 1, 'mtime': 0});
      return http.Response('{}', 200);
    }))..wait = (_) async {};
  }

  Future<BackupResult> run(FakePhone phone, MediaRules rules, {Set<String> edited = const {}, Future<void> Function(List<(Album, List<MediaItem>, String)>, Map<String, String>)? albumsToo}) =>
      runCameraBackup(api(), phone, 'root', rules: rules, edited: edited, albumsToo: albumsToo, byHand: () async => {}, sum: (f) => f.readAsString());

  group('from a date on', () {
    test('what was taken before it stays on the phone; the day itself goes, and so does one with no date', () async {
      final phone = FakePhone([item('old', at(2024, 5)), item('eve', at(2026, 12, 24, 23)), item('day', at(2026, 12, 25)), item('new', at(2026, 12, 26)), item('none', null)]);
      final r = await run(phone, MediaRules(photosOnData: true, from: DateTime(2026, 12, 25)));
      expect(arrived, unorderedEquals(['Camera/day.jpg', 'Camera/new.jpg', 'Camera/none.jpg']));
      expect((r.sent, r.left, r.failed, r.stopped), (3, 0, 0, null), reason: 'the older ones are not waiting for anything');
      expect(phone.marked, {'day', 'new', 'none'}, reason: 'the older ones were not sent, and nothing says they were');
    });

    test('an earlier date, or none, brings the older ones after all', () async {
      final phone = FakePhone([item('old', at(2024, 5)), item('new', at(2026, 12, 26))]);
      await run(phone, MediaRules(photosOnData: true, from: DateTime(2026)));
      expect(arrived, ['Camera/new.jpg']);
      await run(phone, const MediaRules(photosOnData: true));
      expect(arrived, ['Camera/new.jpg', 'Camera/old.jpg']);
    });

    test('an old photo that went before and was edited since goes again', () async {
      final phone = FakePhone([item('old', at(2024, 5)), item('other', at(2024, 6))]);
      await run(phone, MediaRules(photosOnData: true, from: DateTime(2026)), edited: {'old'});
      expect(arrived, ['Camera/old.jpg']);
    });

    test('the switch for videos still holds, also for an edited one', () async {
      final phone = FakePhone([item('film', at(2026, 12, 26), video: true)]);
      await run(phone, MediaRules(photosOnData: true, videos: false, from: DateTime(2026)), edited: {'film'});
      expect(arrived, isEmpty);
    });

    test('an album on the server gets nothing of what never went: another photo there can have the name', () async {
      final phone = FakePhone([item('old', at(2024, 5)), item('went', at(2024, 6)), item('new', at(2026, 12, 26))])..marked = {'went'};
      List<String>? given;
      await run(phone, MediaRules(photosOnData: true, from: DateTime(2026)), albumsToo: (found, _) async => given = [for (final m in found.single.$2) m.id]);
      expect(given, ['went', 'new']);
    });

    test('another date looks at all photos once more, and none looks as it did before', () {
      String key(DateTime? from) => lookKey('root', {'cam'}, const {'cam': 'Camera'}, videos: true, from: from);
      expect(key(null), lookKey('root', {'cam'}, const {'cam': 'Camera'}, videos: true));
      expect({key(null), key(DateTime(2026)), key(DateTime(2025))}, hasLength(3));
    });
  });

  group('folders of the year and the month', () {
    test('each photo goes into those of when it was taken, one with no date into the album\'s own', () async {
      final phone = FakePhone([item('a', at(2026, 12, 31, 23)), item('b', at(2027)), item('c', at(2026, 3)), item('d', at(2026, 3, 9)), item('none', null)])..destinations = {'camera': 'Phone/Holiday'};
      final r = await run(phone, const MediaRules(photosOnData: true, layout: byMonth));
      expect(arrived, unorderedEquals(['Phone/Holiday/2026/12/a.jpg', 'Phone/Holiday/2027/01/b.jpg', 'Phone/Holiday/2026/03/c.jpg', 'Phone/Holiday/2026/03/d.jpg', 'Phone/Holiday/none.jpg']));
      expect(r.failed, 0);
      expect(folders.values.where((f) => f.$2 == '03'), hasLength(1), reason: 'each folder is made once');
      expect(phone.places.keys, ['Phone/Holiday'], reason: 'whether the place is gone is asked of the album\'s folder');
    });

    test('one that could not be made fails its photo, not all the others of that month', () async {
      refused.add('12');
      final phone = FakePhone([item('a', at(2026, 12)), item('b', at(2026, 12, 2)), item('c', at(2026, 12, 3))]);
      final r = await run(phone, const MediaRules(photosOnData: true, layout: byMonth));
      expect((r.sent, r.failed), (2, 1));
      expect(arrived, everyElement(startsWith('Camera/2026/12/')));
      await run(phone, const MediaRules(photosOnData: true, layout: byMonth));
      expect(arrived, unorderedEquals(['Camera/2026/12/a.jpg', 'Camera/2026/12/b.jpg', 'Camera/2026/12/c.jpg']));
    });

    // An old one copied to the phone, and one from a journey: the camera's clock, which the server shows them by as well.
    test('what the photo itself says goes before what the phone says', () async {
      MediaItem said(String id, String? words, {bool fails = false}) =>
          MediaItem(id, '$id.jpg', item(id, null).open, taken: at(2026, 12, 25), clock: (_) async => fails ? throw const FileSystemException('cannot be read') : words);
      final phone = FakePhone([said('old', '2020:05:11 10:15:00'), said('eve', '2027:01:01 00:30:00'), said('none', null), said('odd', '0000:00:00 00:00:00'), said('month', '2020:13:01 10:00:00'), said('bad', null, fails: true)]);
      final r = await run(phone, const MediaRules(photosOnData: true, layout: byMonth));
      expect(arrived, unorderedEquals(['Camera/2020/05/old.jpg', 'Camera/2027/01/eve.jpg', for (final id in ['none', 'odd', 'month', 'bad']) 'Camera/2026/12/$id.jpg']));
      expect(r.failed, 0);
    });

    test('it is not read for nothing: all in one folder asks no photo', () async {
      var asked = 0;
      final phone = FakePhone([MediaItem('a', 'a.jpg', item('a', null).open, taken: at(2026), clock: (_) async { asked++; return null; })]);
      await run(phone, const MediaRules(photosOnData: true));
      expect(arrived, ['Camera/a.jpg']);
      expect(asked, 0);
    });

    test('or only of the year', () async {
      await run(FakePhone([item('a', at(2026, 12)), item('b', at(2026, 1)), item('c', at(2025))]), const MediaRules(photosOnData: true, layout: PhotoLayout(dates: DateFolders.year)));
      expect(arrived, unorderedEquals(['Camera/2026/a.jpg', 'Camera/2026/b.jpg', 'Camera/2025/c.jpg']));
    });

    test('off, as it is at first, all of them are in one folder', () async {
      await run(FakePhone([item('a', at(2026, 12)), item('b', at(2025))]), const MediaRules(photosOnData: true));
      expect(arrived, unorderedEquals(['Camera/a.jpg', 'Camera/b.jpg']));
    });

    test('in a folder of somebody else\'s too; one that is there from before does not go twice', () async {
      inShared = [{'id': 'a', 'name': 'a.jpg', 'kind': 'file', 'size': 7, 'rev': 1, 'mtime': 0}];
      final phone = FakePhone([item('a', at(2026, 12)), item('b', at(2026, 12))])..destinations = {'camera': sharedPlace('fam', 'Family')};
      final r = await run(phone, const MediaRules(photosOnData: true, layout: byMonth));
      expect(arrived, ['Family/2026/12/b.jpg']);
      expect(r.already, 1);
    });
  });

  group('one main folder for all albums', () {
    Future<List<String>> sent(PhotoLayout layout, {Map<String, String> own = const {}}) async {
      arrived.clear();
      final phone = FakePhone([item('a', at(2026, 12, 25))])
        ..shelves['Holi/day'] = [item('b', at(2025, 3, 7)), item('none', null)]
        ..destinations = own;
      final r = await run(phone, MediaRules(photosOnData: true, layout: layout));
      expect((r.sent, r.failed), (3, 0));
      return arrived..sort();
    }

    test('with folders for the albums, for the dates, for both either way round, or none', () async {
      expect(await sent(const PhotoLayout(main: 'Photos')), ['Photos/Holi／day/b.jpg', 'Photos/Holi／day/none.jpg', 'Photos/camera/a.jpg']);
      expect(await sent(const PhotoLayout(main: 'Photos', albums: false)), ['Photos/a.jpg', 'Photos/b.jpg', 'Photos/none.jpg']);
      expect(await sent(const PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.day)), ['Photos/2025/03/07/b.jpg', 'Photos/2026/12/25/a.jpg', 'Photos/none.jpg']);
      expect(await sent(const PhotoLayout(main: 'My/Photos', dates: DateFolders.year)), ['My/Photos/Holi／day/2025/b.jpg', 'My/Photos/Holi／day/none.jpg', 'My/Photos/camera/2026/a.jpg']);
      expect(await sent(const PhotoLayout(main: 'Photos', dates: DateFolders.dayInYear, dateFirst: true)), ['Photos/2025/2025-03-07/Holi／day/b.jpg', 'Photos/2026/2026-12-25/camera/a.jpg', 'Photos/Holi／day/none.jpg']);
      expect(await sent(const PhotoLayout(main: '', dates: DateFolders.month, dateFirst: true)), ['2025/03/Holi／day/b.jpg', '2026/12/camera/a.jpg', 'Holi／day/none.jpg']);
    });

    test('an album with a folder of its own goes there, with the dates in it', () async {
      expect(await sent(const PhotoLayout(main: 'Photos', dates: DateFolders.year, dateFirst: true), own: {'camera': 'Work/Pictures'}), ['Photos/2025/Holi／day/b.jpg', 'Photos/Holi／day/none.jpg', 'Work/Pictures/2026/a.jpg']);
    });

    test('each says which album it is of, for its folder may not', () async {
      await sent(const PhotoLayout(main: 'Photos', albums: false));
      expect(albumSaid, {'a.jpg': 'camera', 'b.jpg': 'Holi／day', 'none.jpg': 'Holi／day'});
    });

    test('the main folder deleted on the server, all that lay in it goes again', () async {
      const rules = MediaRules(photosOnData: true, layout: PhotoLayout(main: 'Photos', dates: DateFolders.year, dateFirst: true));
      final phone = FakePhone([item('a', at(2026)), item('b', at(2025))]);
      await run(phone, rules);
      expect(phone.places.keys, ['Photos']);
      expect((await run(phone, rules)).sent, 0);
      phone.places = {'Photos': 'nowhere'};
      folders.removeWhere((id, _) => id != 'root');
      gone.add('nowhere');
      expect((await run(phone, rules)).sent, 2);
    });
  });

  test('sent by hand, an old photo goes all the same, and into the folder of its month', () async {
    final lockBefore = lockFile;
    lockFile = () async => File('${dir.path}/backup.lock');
    final copies = PhoneCopies.instance;
    PhoneCopies.instance = PhoneCopies()..place = (() async => dir);
    addTearDown(() {
      lockFile = lockBefore;
      PhoneCopies.instance = copies;
    });
    await saveRules(MediaRules(from: DateTime(2026, 12, 25)));
    await saveLayout(const PhotoLayout(main: 'Photos', dates: DateFolders.month));
    final phone = FakePhone([item('old', at(2024, 5)), item('older', at(2023, 5))]);
    expect(await sendByHand(api(), 'root', [(asset: 'old', album: 'camera')], phone: phone, sum: (f) => f.readAsString()), isNull);
    expect(arrived, ['Photos/camera/2024/05/old.jpg']);
  });

  test('both are kept, and gone again when they are taken back', () async {
    const layout = PhotoLayout(main: 'Photos', albums: false, dates: DateFolders.dayInYear, dateFirst: true);
    expect((await loadRules()).layout, const PhotoLayout());
    await saveLayout(layout);
    await saveRules(MediaRules(videos: false, from: DateTime(2026, 12, 25)));
    var r = await loadRules();
    expect((r.videos, r.from, r.layout), (false, DateTime(2026, 12, 25), layout));
    await saveRules(r.copyWith(photosOnData: true));
    r = await loadRules();
    expect((r.photosOnData, r.videos, r.from, r.layout), (true, false, DateTime(2026, 12, 25), layout), reason: 'another switch leaves them');
    await saveRules(r.copyWith(from: () => null));
    r = await loadRules();
    expect((r.from, r.layout), (null, layout));
  });

  // Android gives the day it came to the phone for one whose date it cannot read: an old photo copied here would be today's.
  test('a photo whose date the phone does not know is as old as its file', () {
    int second(int y, int m, [int d = 1]) => DateTime(y, m, d).millisecondsSinceEpoch ~/ 1000;
    AssetEntity photo(int? came, int? changed) => AssetEntity(id: '1', typeInt: 1, width: 1, height: 1, createDateSecond: came, modifiedDateSecond: changed);
    expect(takenAt(photo(second(2026, 12, 25), second(2021, 5, 3))), DateTime(2021, 5, 3).millisecondsSinceEpoch);
    expect(takenAt(photo(second(2021, 5, 3), second(2026, 12, 25))), DateTime(2021, 5, 3).millisecondsSinceEpoch, reason: 'edited since');
    for (final none in [null, 0, second(1980, 1)]) {
      expect(takenAt(photo(second(2026, 12, 25), none)), DateTime(2026, 12, 25).millisecondsSinceEpoch, reason: 'a file without a time of its own');
    }
  });
}
