import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/backup_monitor.dart';
import 'package:keptbox/camera_backup.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/long_lists.dart';
import 'package:keptbox/native_cipher.dart' show nativeSha256;
import 'package:keptbox/notify.dart';
import 'package:keptbox/offline.dart';
import 'package:keptbox/phone_copies.dart';
import 'package:keptbox/photo_news.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'fake_phone.dart';

/// A server with a journal, whose state can be copied and put back, as from a backup.
class _Server {
  _Server([this.root = 'root']);
  final String root;
  var files = <String, ({String parent, String name, String text, int rev, bool dir})>{};
  var journal = <String>[]; // what each entry says
  var made = 0;
  bool old = false; // from before there was a mark
  bool noNever = false; // from before it said what it never had
  bool trouble = false; // it cannot say how far it is
  void Function()? afterMark; // somebody does something right after it said so
  int? sendsLeft; // then the line is gone
  var albums = <String, ({String name, Set<String> items})>{};
  final asked = <String>[];
  final _open = <String, ({String name, String parent, String? node})>{};

  ({Map<String, ({String parent, String name, String text, int rev, bool dir})> files, List<String> journal}) copy() => (files: {...files}, journal: [...journal]);
  void putBack(({Map<String, ({String parent, String name, String text, int rev, bool dir})> files, List<String> journal}) c) {
    files = {...c.files};
    journal = [...c.journal];
  }

  String put(String parent, String name, String text, {bool dir = false, String? id}) {
    id ??= '$root-${++made}';
    files[id] = (parent: parent, name: name, text: text, rev: (files[id]?.rev ?? 0) + 1, dir: dir);
    journal.add('$id ${files[id]!.rev} ${++made}');
    return id;
  }

  void remove(String id) {
    files.remove(id);
    journal.add('$id gone ${++made}');
  }

  Iterable<String> get texts => files.values.where((f) => !f.dir).map((f) => f.text);
  Map<String, dynamic> _json(String id) {
    final f = files[id]!;
    return {'id': id, 'name': f.name, 'parent_id': f.parent, 'kind': f.dir ? 'dir' : 'file', 'size': f.text.length, 'rev': f.rev, 'mtime': 5};
  }

  http.Response _say(Object o, [int status = 200]) => http.Response(jsonEncode(o), status, headers: {'content-type': 'application/json; charset=utf-8'});
  http.Response get _none => _say({'error': {'code': 'not_found', 'message': 'gone'}}, 404);
  static final _sums = <String, String>{};
  static Future<String> _sum(String text) async {
    if (_sums[text] case final known?) return known;
    final dir = await Directory.systemTemp.createTemp('sum'), file = File('${dir.path}/f')..writeAsStringSync(text);
    final sum = await nativeSha256(file);
    await dir.delete(recursive: true);
    return _sums[text] = sum;
  }

  Api api() => Api('https://k', token: 't', client: MockClient((r) async {
        final path = r.url.path.replaceFirst('/api/v1', ''), parts = path.split('/');
        asked.add('${r.method} $path');
        if (path == '/changes') {
          if (trouble) return _say({'error': {'code': 'internal', 'message': 'no'}}, 500);
          if (old) return _say({'changes': <Object>[], 'cursor': 0, 'has_more': false});
          final known = r.url.queryParameters['mark'] ?? '', n = int.tryParse(known.split('-').first) ?? 0;
          final back = n > journal.length || n > 0 && known != '$n-${journal[n - 1].hashCode}';
          final mark = journal.isEmpty ? '' : '${journal.length}-${journal.last.hashCode}', then = afterMark;
          afterMark = null;
          then?.call();
          return _say({'changes': <Object>[], 'cursor': 0, 'has_more': false, 'mark': mark, 'went_back': back});
        }
        if (parts[1] == 'nodes' && parts.last == 'children') {
          if (parts[2] != root && !files.containsKey(parts[2])) return _none;
          if (r.method == 'GET') return _say({'items': [for (final e in files.entries) if (e.value.parent == parts[2]) _json(e.key)]});
          final name = jsonDecode(r.body)['name'] as String;
          final there = files.entries.where((e) => e.value.parent == parts[2] && e.value.name == name).firstOrNull;
          return _say(_json(there?.key ?? put(parts[2], name, '', dir: true)), 201);
        }
        if (parts[1] == 'nodes' && parts.last == 'content') return files.containsKey(parts[2]) ? http.Response(files[parts[2]]!.text, 200) : _none;
        if (parts[1] == 'nodes' && parts.length == 3) return files.containsKey(parts[2]) ? _say(_json(parts[2])) : _none;
        if (path == '/files/sizes') return _say({'sizes': [for (final s in jsonDecode(r.body)['sizes'] as List) if (texts.any((t) => t.length == s)) s]});
        if (path == '/files/gone') {
          final j = jsonDecode(r.body) as Map, gone = [for (final id in j['ids'] as List) if (!files.containsKey(id)) id];
          if (j['never'] == true && noNever) return _say({'error': {'code': 'bad_request', 'message': 'unknown field'}}, 400);
          return _say({'gone': gone, if (j['never'] == true) 'never': [for (final id in gone) if (!journal.any((e) => e.startsWith('$id '))) id]});
        }
        if (path == '/albums' && r.method == 'GET') return _say({'items': [for (final e in albums.entries) {'id': e.key, 'name': e.value.name, 'mine': true, 'owner': {'id': 'me', 'username': 'me'}, 'count': e.value.items.length, 'members': 0}]});
        if (path == '/albums' && r.method == 'POST') {
          final id = '$root-album-${++made}';
          albums[id] = (name: jsonDecode(r.body)['name'] as String, items: {...(jsonDecode(r.body)['items'] as List? ?? []).cast<String>()});
          return _say({'id': id, 'name': albums[id]!.name, 'mine': true, 'owner': {'id': 'me', 'username': 'me'}, 'count': 0, 'members': 0}, 201);
        }
        if (parts[1] == 'albums' && parts.last == 'items' && r.method == 'POST') {
          final album = albums[parts[2]];
          if (album == null) return _none;
          album.items.addAll((jsonDecode(r.body)['items'] as List).cast<String>().where(files.containsKey));
          return _say({'added': 1, 'skipped': 0});
        }
        if (path == '/files/verify' || path == '/files/compare') {
          for (final t in texts.toList()) {
            await _sum(t);
          }
        }
        if (path == '/files/verify') {
          return _say({'items': [for (final i in jsonDecode(r.body)['items'] as List) for (final e in files.entries.where((e) => !e.value.dir && _sums[e.value.text] == i['sha256']).take(1)) {...i as Map, 'id': e.key}]});
        }
        if (path == '/files/compare') {
          return _say({'items': [for (final i in jsonDecode(r.body)['items'] as List) {'id': i['id'], 'state': !files.containsKey(i['id']) ? 'gone' : _sums[files[i['id']]!.text] == i['sha256'] ? 'same' : 'other'}]});
        }
        if (path == '/uploads' && r.method == 'POST') {
          if (sendsLeft case final n?) {
            if (n == 0) throw http.ClientException('down');
            sendsLeft = n - 1;
          }
          final m = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ').first: utf8.decode(base64.decode(kv.split(' ').last))};
          final at = '/api/v1/uploads/${_open.length}';
          _open['/uploads/${_open.length}'] = (name: m['filename']!, parent: m['parent_id']!, node: null);
          return http.Response('', 201, headers: {'location': at, 'upload-offset': '0'});
        }
        if (parts[1] == 'uploads' && r.method == 'PATCH') {
          final u = _open[path]!;
          final there = files.entries.where((e) => e.value.parent == u.parent && e.value.name == u.name).firstOrNull;
          final id = put(u.parent, u.name, r.body, id: there?.key);
          return http.Response('', 204, headers: {'kept-node-id': id, 'upload-offset': '${r.bodyBytes.length}'});
        }
        return _none;
      }))..wait = (_) async {};
}

class _Folder implements FolderPhone {
  _Folder(this.dir, this.files);
  final Directory dir;
  final Map<String, String> files; // path: what is in it
  Map<String, String> remembered = {}, places = {};
  @override
  Future<bool> onWifi() async => true;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async => [for (final e in files.entries) FolderEntry(e.key, e.key, e.value.length, 5)];
  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => FileData(File('${dir.path}/going-${e.path.hashCode}')..writeAsStringSync(files[e.path]!));
  @override
  Future<Map<String, String>> seen() async => {...remembered};
  @override
  Future<void> saveSeen(Map<String, String> seen) async => remembered = {...seen};
  @override
  Future<Map<String, String>> placeIds() async => {...places};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => places = {...ids};
  @override
  Future<String?> upload(String key) async => null;
  @override
  Future<void> saveUpload(String key, String? location) async {}
}

/// What the phone wrote down of the server is true of the server as it was. One set up anew at the same address, or put back from a
/// backup, has not got all of it (ADR 0138).
void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  setUp(() async {
    dir = await Directory.systemTemp.createTemp('back');
    Notify.off = true;
    lockFile = () async => File('${dir.path}/backup.lock');
    final place = Directory('${dir.path}/lists')..createSync(), before = (listsPlace, PhoneCopies.instance);
    listsPlace = () async => place;
    PhoneCopies.instance = PhoneCopies()..place = () async => place;
    addTearDown(() {
      listsPlace = before.$1;
      PhoneCopies.instance = before.$2;
    });
  });
  tearDown(() => dir.delete(recursive: true));

  MediaItem photo(String id) {
    final f = File('${dir.path}/$id')..writeAsStringSync('photo $id');
    return MediaItem(id, '$id.jpg', () async => f);
  }

  group('photos', () {
    setUp(() => SharedPreferences.setMockInitialValues({'camera-enabled': true, 'camera-photos-data': true}));
    Future<void> run(_Server s, FakePhone p) => BackupMonitor.runHere(s.api(), p, s.root, allFolders: true, folderPhone: _Folder(dir, {}));

    test('a server put back from a backup gets what it lost, though the folder is there', () async {
      final s = _Server(), phone = FakePhone([photo('a')]);
      await run(s, phone);
      final backup = s.copy();
      phone.items = [photo('a'), photo('b'), photo('c')];
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo a', 'photo b', 'photo c']));
      s.putBack(backup);
      expect(s.texts, ['photo a']);
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo a', 'photo b', 'photo c']), reason: 'and none twice');
    });

    test('it is seen too when the server has done as much since', () async {
      final s = _Server(), phone = FakePhone([photo('a')]);
      await run(s, phone);
      final backup = s.copy();
      phone.items = [photo('a'), photo('b')];
      await run(s, phone);
      final far = s.journal.length;
      s.putBack(backup);
      while (s.journal.length < far + 3) {
        s.put('root', 'other ${s.made}', 'other ${s.made}');
      }
      await run(s, phone);
      expect(s.texts, containsAll(['photo a', 'photo b']));
    });

    test('a server set up anew at the same address gets all of it, also where another phone made the folder before', () async {
      final s = _Server(), phone = FakePhone([photo('a'), photo('b')]);
      await run(s, phone);
      final anew = _Server('anew');
      anew.put('anew', cameraFolder, '', dir: true);
      while (anew.journal.length < s.journal.length + 5) {
        anew.put('anew', 'other ${anew.made}', 'other ${anew.made}');
      }
      await run(anew, phone);
      expect(anew.texts, containsAll(['photo a', 'photo b']));
    });

    test('also one that cannot say how far it is', () async {
      final s = _Server()..old = true, phone = FakePhone([photo('a'), photo('b')]);
      await run(s, phone);
      final anew = _Server('anew')..old = true;
      anew.put('anew', cameraFolder, '', dir: true); // another phone made it before
      await run(anew, phone);
      expect(anew.texts, containsAll(['photo a', 'photo b']));
    });

    test('an answer that makes no sense is not in the way of a backup', () async {
      final s = _Server(), phone = FakePhone([photo('a')]);
      s.afterMark = () => throw StateError('nonsense');
      await run(s, phone);
      expect(s.texts, ['photo a']);
    });

    test('one deleted there stays deleted: the server is the same, and nothing is looked at again', () async {
      final s = _Server(), phone = FakePhone([photo('a'), photo('b')]);
      await run(s, phone);
      s.remove(s.files.entries.firstWhere((e) => e.value.text == 'photo a').key);
      await run(s, phone);
      await run(s, phone);
      expect(s.texts, ['photo b']);
    });

    test('one deleted there before the backup was made stays deleted; one it lost goes again', () async {
      final s = _Server(), phone = FakePhone([photo('a'), photo('b')]);
      await run(s, phone);
      s.remove(s.files.entries.firstWhere((e) => e.value.text == 'photo a').key);
      final backup = s.copy();
      phone.items = [photo('a'), photo('b'), photo('c')];
      await run(s, phone);
      s.putBack(backup);
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo b', 'photo c']));
    });

    test('with a server that cannot say what it never had, all that is gone goes again: rather one too many', () async {
      final s = _Server()..noNever = true, phone = FakePhone([photo('a')]);
      await run(s, phone);
      final backup = s.copy();
      phone.items = [photo('a'), photo('b')];
      await run(s, phone);
      s.putBack(backup);
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo a', 'photo b']));
    });

    test('while it cannot say how far it is the backup goes on, and what was lost is found when it can again', () async {
      final s = _Server(), phone = FakePhone([photo('a')]);
      await run(s, phone);
      final backup = s.copy();
      phone.items = [photo('a'), photo('b')];
      await run(s, phone);
      s
        ..putBack(backup)
        ..trouble = true;
      phone.items = [photo('a'), photo('b'), photo('c')];
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo a', 'photo c']));
      s.trouble = false;
      await run(s, phone);
      expect(s.texts, unorderedEquals(['photo a', 'photo b', 'photo c']));
    });

    test('the line goes in the middle of sending them again: the next run looks at all, not only at what is new on the phone', () async {
      // A phone that says which photos changed since a look went to its end.
      final before = (photoNews, photosLooked);
      addTearDown(() {
        photoNews = before.$1;
        photosLooked = before.$2;
      });
      final s = _Server(), phone = FakePhone([photo('a')]);
      final looked = <String, Set<String>>{}; // of each key what a look that went to its end saw
      photoNews = (key, albums, {required whole, required week}) async {
        final now = {for (final m in phone.items) m.id}, then = looked[key];
        return PhotoNews(now.join(','), whole || then == null ? null : {'camera': now.difference(then)});
      };
      photosLooked = (news, key) async => looked[key] = news.mark!.split(',').toSet();
      var stopped = false;
      Future<void> small() async {
        try {
          await BackupMonitor.runHere(s.api(), phone, s.root, folderPhone: _Folder(dir, {}), stop: () => stopped);
        } on ApiError {
          // The line went.
        }
      }

      await small();
      final backup = s.copy();
      phone.items = [for (final id in ['a', 'b', 'c', 'd']) photo(id)];
      await small();
      expect(s.texts.length, 4);
      s
        ..putBack(backup)
        ..sendsLeft = 1;
      final cut = small();
      await Future<void>.delayed(const Duration(milliseconds: 700));
      stopped = true;
      await cut;
      stopped = false;
      expect(s.texts.length, 2);
      s.sendsLeft = null;
      await small();
      expect(s.texts, unorderedEquals(['photo a', 'photo b', 'photo c', 'photo d']));
    });

    test('an album made after the backup is made again with its photos, and in one from before are those that went again', () async {
      final s = _Server(), phone = FakePhone([])..shelves = {'Trip': [photo('a')]};
      await run(s, phone);
      final backup = s.copy(), albums = {for (final e in s.albums.entries) e.key: (name: e.value.name, items: {...e.value.items})};
      expect(albums.values.single.items.length, 1);
      phone.shelves = {'Trip': [photo('a'), photo('b')], 'Sea': [photo('c')]};
      await run(s, phone);
      expect(s.albums.length, 2);
      s.putBack(backup);
      s.albums = {...albums};
      await run(s, phone);
      expect({for (final a in s.albums.values) a.name: {for (final id in a.items) s.files[id]?.text}}, {'Trip': {'photo a', 'photo b'}, 'Sea': {'photo c'}});
    });

    test('a server from before there was a mark, or one that does not answer it, changes nothing', () async {
      final s = _Server()..old = true, phone = FakePhone([photo('a'), photo('b')]);
      await run(s, phone);
      s.remove(s.files.entries.firstWhere((e) => e.value.text == 'photo a').key);
      await run(s, phone);
      expect(s.texts, ['photo b']);
    });
  });

  group('folders', () {
    setUp(() => SharedPreferences.setMockInitialValues({
          'camera-folders': [jsonEncode(WatchedFolder('uri', 'Papers', dest: 'Papers', wifiOnly: false))],
        }));
    Future<void> run(_Server s, _Folder p) => BackupMonitor.runHere(s.api(), FakePhone([]), s.root, allFolders: true, folderPhone: p);

    test('a server put back from a backup gets what it lost, and what is there is not sent again', () async {
      final s = _Server(), phone = _Folder(dir, {'one.txt': 'first', 'in/two.txt': 'second'});
      await run(s, phone);
      final backup = s.copy();
      phone.files['in/three.txt'] = 'third';
      phone.files['one.txt'] = 'first, longer';
      await run(s, phone);
      s.putBack(backup);
      s.asked.clear();
      await run(s, phone);
      expect(s.texts, unorderedEquals(['first, longer', 'second', 'third']));
      expect(s.asked.where((a) => a == 'POST /uploads').length, 2);
    });

    test('one set up anew gets all of it', () async {
      final s = _Server(), phone = _Folder(dir, {'one.txt': 'first', 'in/two.txt': 'second'});
      await run(s, phone);
      final anew = _Server('anew');
      final papers = anew.put('anew', 'Papers', '', dir: true);
      anew.put(papers, 'one.txt', 'first');
      while (anew.journal.length < s.journal.length + 5) {
        anew.put('anew', 'other ${anew.made}', 'other ${anew.made}');
      }
      await run(anew, phone);
      expect(anew.texts, containsAll(['first', 'second']));
    });
  });

  group('kept on this phone', () {
    late Offline o;
    setUp(() async {
      SharedPreferences.setMockInitialValues({});
      o = Offline();
      await o.load(Directory('${dir.path}/offline')..createSync());
    });
    List<String> onPhone() => [for (final f in o.files.values) o.pathOf(f).readAsStringSync()]..sort();

    test('what a server put back from a backup has lost stays on the phone, by itself', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true);
      s.put(top, 'plan.txt', 'plan');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      final backup = s.copy();
      final late = s.put(top, 'tickets.txt', 'tickets');
      await o.sync(s.api());
      s.putBack(backup);
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'tickets']);
      expect(o.kept(late), true, reason: 'it is said to be on the phone, and goes when the person drops it');
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'tickets']);
      await o.drop(late);
      expect(onPhone(), ['plan']);
    });

    test('a newer one is not lost for the older one of the backup: both are there', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), plan = s.put(top, 'plan.txt', 'plan');
      final backup = s.copy();
      s.put(top, 'plan.txt', 'plan, much better', id: plan);
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      s.putBack(backup);
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'plan, much better']);
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'plan, much better']);
    });

    test('also when the one there has the same number and says something else', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), plan = s.put(top, 'plan.txt', 'plan');
      final backup = s.copy();
      s.put(top, 'plan.txt', 'mine', id: plan);
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      s.putBack(backup);
      s.put(top, 'plan.txt', 'else', id: plan);
      await o.sync(s.api());
      expect(onPhone(), ['else', 'mine']);
    });

    test('one in two kept folders, and one kept by itself: each stays once, and goes when it is dropped', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), sub = s.put(top, 'In', '', dir: true), plan = s.put(sub, 'plan.txt', 'plan');
      final backup = s.copy();
      s.put(sub, 'plan.txt', 'mine', id: plan);
      final late = s.put(sub, 'late.txt', 'late');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      await o.keep(s.api(), Node.fromJson(s._json(sub)));
      await o.keep(s.api(), Node.fromJson(s._json(plan)));
      s.putBack(backup);
      for (var i = 0; i < 3; i++) {
        await o.sync(s.api());
        expect(onPhone(), ['late', 'mine', 'plan']);
      }
      final again = Offline();
      await again.load(Directory('${dir.path}/offline'));
      expect({for (final r in again.roots) if (r.alone) r.name.replaceAll(RegExp(r'\d{4}-\d\d-\d\d'), 'DAY')}, {'late.txt', 'plan (DAY).txt'});
      expect(again.roots.where((r) => r.alone).every((r) => !r.auto), true);
      await o.drop(late);
      await o.forget(plan); // into the vault: nothing of it is to be read without it
      expect(onPhone(), isEmpty);
      expect(Directory('${dir.path}/offline').listSync().whereType<File>().map((f) => f.path.split('/').last), ['index.json']);
    });

    test('what was deleted there before the backup was made leaves the phone', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), plan = s.put(top, 'plan.txt', 'plan');
      s.put(top, 'b.txt', 'b');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      s.remove(plan);
      final backup = s.copy();
      s.put(top, 'c.txt', 'c');
      await o.sync(s.api(), only: 'nothing');
      final late = Offline();
      await late.load(Directory('${dir.path}/offline'));
      late.roots.single.mark = (await s.api().mark(null))!.mark; // as if it had come so far, and not seen the deletion
      s.putBack(backup);
      await late.sync(s.api());
      expect([for (final f in late.files.values) f.name], ['b.txt']);
    });

    test('while the server cannot say how far it is, nothing leaves the phone', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), backup = s.copy();
      s.put(top, 'plan.txt', 'plan');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      s
        ..putBack(backup)
        ..trouble = true;
      await o.sync(s.api());
      expect(onPhone(), ['plan']);
      s.trouble = false;
      await o.sync(s.api());
      expect(onPhone(), ['plan']);
    });

    test('the server has it again, as from a newer backup: it is kept up to date as before', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), old = s.copy(), plan = s.put(top, 'plan.txt', 'plan'), newer = s.copy();
      await o.keep(s.api(), Node.fromJson(s._json(plan)));
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      s.putBack(old);
      await o.sync(s.api());
      expect(onPhone(), ['plan']);
      s.putBack(newer);
      await o.sync(s.api());
      expect(onPhone(), ['plan']);
      expect(o.roots.any((r) => r.alone), false);
      s.put(top, 'plan.txt', 'plan 2', id: plan);
      await o.sync(s.api());
      expect(onPhone(), ['plan 2']);
    });

    test('what came to the server while it was brought up to date is not lost either', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true);
      s.put(top, 'plan.txt', 'plan');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      final backup = s.copy();
      s.afterMark = () => s.put(top, 'tickets.txt', 'tickets');
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'tickets']);
      s.putBack(backup);
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'tickets']);
    });

    test('a copy beside the server\'s is nothing to ask the server about', () async {
      final s = _Server(), plan = s.put('root', 'plan.txt', 'plan'), backup = s.copy();
      s.put('root', 'plan.txt', 'plan, longer', id: plan);
      await o.keep(s.api(), Node.fromJson(s._json(plan)));
      s.putBack(backup);
      await o.sync(s.api());
      expect(onPhone(), ['plan', 'plan, longer']);
      await o.sync(s.api());
      expect(s.asked.where((a) => a.contains('beside')), isEmpty);
    });

    group('what the server has no more', () {
      Future<void> Function(OfflineFile, String, Future<void> Function(String)) sending(_Server s, {Set<String> not = const {}}) => (f, into, there) async {
            if (not.contains(f.name)) throw ApiError(507, 'storage_full', 'full');
            await there(s.put(into, f.name, o.pathOf(f).readAsStringSync()));
          };

      test('is known to be on the phone alone, and no more so once it is there again', () async {
        final s = _Server(), plan = s.put('root', 'plan.txt', 'plan'), with_ = s.copy();
        await o.keep(s.api(), Node.fromJson(s._json(plan)));
        expect(o.aloneCount, 0);
        s.remove(plan);
        await o.sync(s.api());
        expect([onPhone(), o.aloneCount], [['plan'], 1]);
        o = Offline();
        await o.load(Directory('${dir.path}/offline'));
        expect(o.aloneCount, 1, reason: 'also after a new start');
        s.files = with_.files;
        await o.sync(s.api());
        expect([onPhone(), o.aloneCount], [['plan'], 0]);
      });

      test('a line that is down, or a page of something else at the address, says nothing of it', () async {
        final s = _Server(), plan = s.put('root', 'plan.txt', 'plan');
        await o.keep(s.api(), Node.fromJson(s._json(plan)));
        for (final answer in [http.Response('', 503), http.Response('404 page not found', 404), http.Response('<html>', 403)]) {
          await o.sync(Api('https://k', token: 't', client: MockClient((_) async => answer))..wait = (_) async {});
          expect([onPhone(), o.aloneCount], [['plan'], 0]);
        }
      });

      test('goes back to it, and is kept as what it is there from then on', () async {
        final s = _Server(), plan = s.put('root', 'plan.txt', 'plan');
        await o.keep(s.api(), Node.fromJson(s._json(plan)));
        s.remove(plan);
        await o.sync(s.api());
        final into = s.put('root', 'Papers', '', dir: true);
        await o.giveBack(s.api(), o.roots.single, into, sending(s));
        final now = s.files.entries.singleWhere((e) => e.value.text == 'plan');
        expect((now.value.parent, o.kept(plan), o.kept(now.key), o.aloneCount), (into, false, true, 0));
        s.put(into, 'plan.txt', 'plan 2', id: now.key);
        await o.sync(s.api());
        expect(onPhone(), ['plan 2']);
        await o.drop(now.key);
        expect(Directory('${dir.path}/offline').listSync().whereType<File>().map((f) => f.uri.pathSegments.last), ['index.json']);
      });

      test('a folder goes with what is in it, except what was moved out of it before', () async {
        final s = _Server(), top = s.put('root', 'Trip', '', dir: true), plan = s.put(top, 'plan.txt', 'plan'), tickets = s.put(top, 'tickets.txt', 'tickets');
        await o.keep(s.api(), Node.fromJson(s._json(top)));
        s.put('root', 'plan.txt', 'plan', id: plan);
        s.remove(tickets);
        s.remove(top);
        await o.sync(s.api());
        expect([onPhone(), o.aloneCount], [['plan', 'tickets'], 2]);
        await o.giveBack(s.api(), o.roots.single, 'root', sending(s));
        expect(s.texts, unorderedEquals(['plan', 'tickets']), reason: 'none twice');
        final folder = s.files.entries.singleWhere((e) => e.value.dir);
        expect((folder.value.name, s.files.values.singleWhere((f) => f.text == 'tickets').parent), ('Trip', folder.key));
        expect({for (final r in o.roots) r.id: r.isDir}, {folder.key: true, plan: false});
        expect(o.filesOf(plan).length, 1);
        await o.sync(s.api());
        expect([onPhone(), o.aloneCount], [['plan', 'tickets'], 0]);
      });

      test('one of it that was kept by itself as well is so afterwards', () async {
        final s = _Server(), top = s.put('root', 'Trip', '', dir: true), tickets = s.put(top, 'tickets.txt', 'tickets');
        await o.keep(s.api(), Node.fromJson(s._json(top)));
        await o.keep(s.api(), Node.fromJson(s._json(tickets)));
        s.remove(tickets);
        s.remove(top);
        await o.sync(s.api());
        await o.giveBack(s.api(), o.roots.singleWhere((r) => r.isDir), 'root', sending(s));
        final folder = s.files.entries.singleWhere((e) => e.value.dir).key, now = s.files.entries.singleWhere((e) => !e.value.dir).key;
        expect({for (final r in o.roots) r.id: r.alone}, {folder: false, now: false});
        await o.drop(folder);
        expect(onPhone(), ['tickets']);
      });

      test('what does not arrive stays on the phone as it was, and can go another time', () async {
        final s = _Server(), top = s.put('root', 'Trip', '', dir: true);
        for (final n in ['a', 'b', 'c']) {
          s.put(top, '$n.txt', 'text $n');
        }
        await o.keep(s.api(), Node.fromJson(s._json(top)));
        s.files.clear();
        await o.sync(s.api());
        await expectLater(o.giveBack(s.api(), o.roots.single, 'root', sending(s, not: {'b.txt'})), throwsA(isA<ApiError>()));
        expect([onPhone(), o.aloneCount], [['text a', 'text b', 'text c'], 2]);
        await o.giveBack(s.api(), o.roots.singleWhere((r) => r.alone), 'root', sending(s));
        expect(s.texts, unorderedEquals(['text a', 'text b', 'text c']));
        expect([onPhone(), o.aloneCount, o.roots.length], [['text a', 'text b', 'text c'], 0, 1]);
      });
    });

    test('with the server as it was, what left the folder leaves the phone', () async {
      final s = _Server(), top = s.put('root', 'Trip', '', dir: true), plan = s.put(top, 'plan.txt', 'plan');
      await o.keep(s.api(), Node.fromJson(s._json(top)));
      expect(onPhone(), ['plan']);
      s.remove(plan);
      await o.sync(s.api());
      expect(onPhone(), isEmpty);
    });
  });
}
