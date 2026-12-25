import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/notify.dart';
import 'package:keptbox/phone.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/photo_news.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

/// A phone with a gallery that counts its changes, as Android's and the iPhone's do (ADR 0089).
class _Gallery extends FakePhone {
  _Gallery() : super([]);
  final changes = <(String, String)>[]; // album, id: the count is how many there are
  final whole = <String>[], some = <String>[]; // the albums looked through, and the photos asked for by themselves
  int listed = 0;

  void add(String album, MediaItem m) {
    (shelves[album] ??= []).add(m);
    changes.add((album, m.id));
  }

  @override
  Future<List<Album>> albums() async => [
        for (final e in shelves.entries)
          (
            listed++,
            Album(e.key, e.key, () async {
              whole.add(e.key);
              return e.value;
            }, some: (ids) async {
              some.addAll(ids);
              return [for (final m in e.value) if (ids.contains(m.id)) m];
            })
          ).$2,
      ];

  void forgetLooks() {
    whole.clear();
    some.clear();
    listed = 0;
  }
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late _Gallery phone;
  late List<String> sent;
  late Set<String> refused; // names the server does not take
  late bool folderGone;
  late int asked;
  int? done, noticed; // the phone's side: how many changes had been seen
  String? doneFor;
  final before = (photoNews, photosLooked, photosChanged, lockFile);

  Map<String, Set<String>> since(int n) {
    final out = <String, Set<String>>{};
    for (final (album, id) in phone.changes.skip(n)) {
      (out[album] ??= {}).add(id);
    }
    return out;
  }

  setUp(() {
    dir = Directory.systemTemp.createTempSync('news');
    Notify.off = true;
    lockFile = () async => File('${dir.path}/lock');
    PhoneCopies.instance.place = () async => dir;
    SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true});
    phone = _Gallery();
    sent = [];
    refused = {};
    folderGone = false;
    asked = 0;
    done = noticed = null;
    doneFor = null;
    photoNews = (key, albums, {required whole, required week}) async {
      noticed = phone.changes.length;
      return PhotoNews('${phone.changes.length}', whole || key != doneFor ? null : since(done!));
    };
    photosLooked = (news, key) async {
      done = int.parse(news.mark!);
      doneFor = key;
    };
    photosChanged = (key, albums) async => key != doneFor || since(noticed!).keys.any((a) => albums == null || albums.contains(a));
  });
  tearDown(() {
    photoNews = before.$1;
    photosLooked = before.$2;
    photosChanged = before.$3;
    lockFile = before.$4;
    dir.deleteSync(recursive: true);
  });

  MediaItem photo(String id, {bool readable = true}) => MediaItem(id, '$id.jpg', () async => readable ? (File('${dir.path}/$id')..writeAsStringSync('photo $id')) : null);

  Api server() => Api('https://k', token: 't', client: MockClient((r) async {
        asked++;
        final path = r.url.path;
        if (nothingThere(r.url) case final said?) return http.Response(said, 200);
        if (path.endsWith('/children') && r.method == 'POST') return http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1}), 200);
        if (path.endsWith('/children')) return http.Response(jsonEncode({'items': []}), 200);
        if (path.endsWith('/nodes/cam')) return folderGone ? http.Response('{"error":{"code":"not_found","message":"gone"}}', 404) : http.Response(jsonEncode({'id': 'cam', 'name': 'Camera', 'kind': 'dir', 'rev': 1, 'parent_id': 'root'}), 200);
        if (r.method == 'POST' && path.endsWith('/uploads')) {
          final name = utf8.decode(base64.decode(RegExp(r'filename (\S+?)(,|$)').firstMatch(r.headers['Upload-Metadata'] ?? r.headers['upload-metadata']!)![1]!));
          if (refused.contains(name)) return http.Response('{"error":{"code":"no","message":"no"}}', 422);
          sent.add(name);
          return http.Response('', 201, headers: {'kept-node-id': 'n-$name'});
        }
        return http.Response('{}', 200);
      }));

  Future<BackupResult> background() => BackupMonitor.runHere(server(), phone, 'root');

  test('one new photo: it alone is asked for, and no album is looked through', () async {
    for (var i = 0; i < 30; i++) {
      phone.add('album${i % 5}', photo('old$i'));
    }
    expect((await background()).sent, 30);
    expect(phone.whole, hasLength(6), reason: 'the first time all are');
    phone.forgetLooks();
    phone.add('album2', photo('new'));
    expect([(await background()).sent, sent.last], [1, 'new.jpg']);
    expect([phone.whole, phone.some], [isEmpty, ['new']]);
    // Nothing new: not even the albums are listed.
    phone.forgetLooks();
    expect((await background()).sent, 0);
    expect([phone.listed, phone.whole, phone.some], [0, isEmpty, isEmpty]);
  });

  test('a photo edited on the phone and saved over itself goes again, by itself; one that only changed its date does not', () async {
    phone.add('album', photo('edit'));
    phone.add('album', photo('date'));
    phone.lengths = {for (final id in ['edit', 'date']) id: 'photo $id'.length};
    expect((await background()).sent, 2);
    phone.forgetLooks();
    phone.shelves['album']![0] = MediaItem('edit', 'edit.jpg', () async => File('${dir.path}/edit')..writeAsStringSync('photo edit, made brighter'), version: '2');
    phone.lengths['edit'] = 'photo edit, made brighter'.length;
    phone.changes.addAll([('album', 'edit'), ('album', 'date')]);
    sent.clear(); // the first two go at the same time: either can be there first
    expect([(await background()).sent, sent], [1, ['edit.jpg']]);
    expect(phone.whole, isEmpty);
    // And once is enough.
    expect((await background()).sent, 0);
    phone.changes.add(('album', 'edit'));
    expect((await background()).sent, 0);
  });

  test('from a date on: an old photo that never went stays, also when edited; one that went goes again once edited, also after a try that failed', () async {
    MediaItem old(String id, String body) => MediaItem(id, '$id.jpg', () async => File('${dir.path}/$id')..writeAsStringSync(body), version: body, taken: DateTime(2024, 5).millisecondsSinceEpoch);
    phone.add('album', old('went', 'photo went'));
    phone.lengths = {'went': 'photo went'.length};
    expect((await background()).sent, 1);
    await saveRules((await loadRules()).copyWith(from: () => DateTime(2026)));
    phone.add('album', old('never', 'photo never'));
    phone.lengths['never'] = 'photo never'.length;
    sent.clear();
    expect((await background()).sent, 0);
    phone.shelves['album'] = [old('went', 'photo went, brighter'), old('never', 'photo never, brighter')];
    phone.lengths = {'went': 'photo went, brighter'.length, 'never': 'photo never, brighter'.length};
    phone.changes.addAll([('album', 'went'), ('album', 'never')]);
    refused = {'went.jpg'};
    expect((await background()).failed, 1);
    refused = {};
    expect([(await background()).sent, sent], [1, ['went.jpg']]);
    expect((await background()).sent, 0);
  });

  test('opening the app with nothing new does nothing, shows nothing and asks the server nothing', () async {
    phone.add('camera', photo('a'));
    final m = BackupMonitor(), api = server();
    await m.run(api, 'root', phone: phone);
    expect(sent, ['a.jpg']);
    phone.forgetLooks();
    asked = 0;
    var shown = false;
    m.addListener(() => shown = shown || m.live != null);
    await m.run(api, 'root', phone: phone);
    await m.goOn(api, 'root');
    expect([phone.listed, asked, shown], [0, 0, false]);
    // The button looks at everything, whatever is known.
    await m.run(api, 'root', allFolders: true, phone: phone);
    expect(phone.whole, ['camera']);
    // A photo taken meanwhile goes as the app opens.
    phone.forgetLooks();
    phone.add('camera', photo('b'));
    await m.run(api, 'root', phone: phone);
    expect([sent.last, phone.whole, phone.some], ['b.jpg', isEmpty, ['b']]);
  });

  test('a new photo in an album that is not backed up starts nothing', () async {
    phone.chosen = {'camera'};
    phone.add('camera', photo('a'));
    final m = BackupMonitor(), api = server();
    await m.run(api, 'root', phone: phone);
    phone.forgetLooks();
    phone.add('whatsapp', photo('w'));
    asked = 0;
    await m.run(api, 'root', phone: phone);
    expect([asked, phone.listed, sent], [0, 0, ['a.jpg']]);
    // Chosen now: what was in it before goes too.
    phone.chosen = {'camera', 'whatsapp'};
    await m.run(api, 'root', phone: phone);
    expect(sent, ['a.jpg', 'w.jpg']);
  });

  test('what waits for Wi-Fi, or was cut off, goes the next time though nothing changed since', () async {
    await saveRules(const MediaRules());
    phone.add('camera', photo('a'));
    await background();
    phone
      ..wifi = false
      ..add('camera', photo('b'));
    expect((await background()).stopped, 'wifi');
    phone.add('camera', photo('c'));
    expect((await background()).left, 2);
    phone.wifi = true;
    final m = BackupMonitor();
    await m.run(server(), 'root', phone: phone);
    expect(sent, unorderedEquals(['a.jpg', 'b.jpg', 'c.jpg']));

    phone.add('camera', photo('d'));
    phone.add('camera', photo('e'));
    var stop = false;
    await BackupMonitor.runHere(server(), phone, 'root', stop: () => stop, onLive: (l) => stop = true);
    expect(sent, hasLength(3), reason: 'stopped before the first');
    await background();
    expect(sent, unorderedEquals(['a.jpg', 'b.jpg', 'c.jpg', 'd.jpg', 'e.jpg']));
  });

  test('one that cannot be read, or that the server refused, is tried again, and does not make every look a long one', () async {
    phone.add('camera', photo('a'));
    await background();
    refused = {'bad.jpg'};
    phone
      ..add('camera', photo('bad'))
      ..add('camera', photo('gone', readable: false));
    expect((await background()).failed, 2);
    phone.forgetLooks();
    phone.add('camera', photo('b'));
    await background();
    expect([sent.last, phone.whole, phone.some.toSet()], ['b.jpg', isEmpty, {'bad', 'gone', 'b'}]);
    refused = {};
    await background();
    expect(sent.last, 'bad.jpg');
    phone.forgetLooks();
    phone.items.removeWhere((m) => m.id == 'gone');
    await background();
    await background();
    expect(phone.some, ['gone'], reason: 'no longer on the phone: asked for once more, and forgotten');
  });

  test('the folder on the server is gone: all go again, not only the new one', () async {
    phone
      ..add('camera', photo('a'))
      ..add('camera', photo('b'));
    await background();
    phone.places = {cameraFolder: 'cam'};
    folderGone = true;
    phone.add('camera', photo('c'));
    sent.clear();
    await background();
    expect(sent, unorderedEquals(['a.jpg', 'b.jpg', 'c.jpg']));
  });

  test('a phone that cannot say what changed is looked through as before', () async {
    photoNews = before.$1; // no such phone here
    photosLooked = before.$2;
    photosChanged = before.$3;
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const channel = MethodChannel('keptbox/folders');
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    phone.add('camera', photo('a'));
    final m = BackupMonitor(), api = server();
    await m.run(api, 'root', phone: phone);
    phone.add('camera', photo('b'));
    await m.run(api, 'root', phone: phone);
    expect([sent, phone.whole], [['a.jpg', 'b.jpg'], ['camera', 'camera']]);
    // It says nothing usable, or fails.
    for (final (i, fails) in [false, true].indexed) {
      messenger.setMockMethodCallHandler(channel, (c) async {
        if (!c.method.startsWith('photo')) return null;
        if (fails) throw PlatformException(code: 'folders');
        return c.method == 'photoNews' ? <String, Object>{} : null;
      });
      phone.add('camera', photo('x$i'));
      await m.run(api, 'root', phone: phone);
      expect(sent.last, 'x$i.jpg');
    }
  });

  test('chosen otherwise is another look; the order things were chosen in is not', () {
    String key({Set<String>? albums, Map<String, String> places = const {}, bool videos = true}) => lookKey('root', albums, places, videos: videos);
    expect(key(albums: {'a', 'b'}), key(albums: {'b', 'a'}));
    expect(key(places: {'a': '1', 'b': '2'}), key(places: {'b': '2', 'a': '1'}));
    expect({key(), key(albums: {}), key(albums: {'a'}), key(places: {'a': '1'}), key(videos: false), lookKey('other', null, const {}, videos: true)}, hasLength(6));
  });
}
