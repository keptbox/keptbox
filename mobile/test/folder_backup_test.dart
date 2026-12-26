import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:http/http.dart' as http;
import 'package:http/testing.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/camera_backup.dart' show BackupTiming;
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

class FakeFolders implements FolderPhone {
  FakeFolders(this.dir, this.files);
  final Directory dir;
  Map<String, List<FolderEntry>> files;
  Map<String, String> remembered = {};
  bool wifi = true, closedAll = true;
  final saved = <String, String>{};
  final broken = <String>{};
  int open_ = 0;

  @override
  Future<bool> onWifi() async => wifi;
  final listed = <String>[];
  void Function(String uri)? onList;
  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) async {
    listed.add(f.uri);
    onList?.call(f.uri);
    if (f.uri == 'gone') throw PlatformException(code: 'folders');
    // As the plugin: a count as it goes, and Stop heard in the middle of one folder (K1701).
    final all = files[f.uri]!;
    for (var i = 0; i < all.length; i++) {
      if (stop?.call() ?? false) {
        cutAt = i;
        throw const ListingStopped();
      }
      counted?.call(i + 1);
    }
    return all;
  }

  int? cutAt; // where a listing was stopped

  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async {
    if (broken.contains(e.path)) throw PlatformException(code: 'folders');
    open_++;
    return _Counted(FileData(await File('${dir.path}/${e.id}').writeAsBytes(List.filled(e.size, 1))), () => open_--);
  }

  @override
  Future<Map<String, String>> seen() async => {...remembered};
  @override
  Future<void> saveSeen(Map<String, String> seen) async => remembered = {...seen};
  Map<String, String> places = {};
  @override
  Future<Map<String, String>> placeIds() async => {...places};
  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => places = {...ids};
  @override
  Future<String?> upload(String key) async => saved[key];
  @override
  Future<void> saveUpload(String key, String? at) async => at == null ? saved.remove(key) : saved[key] = at;
}

class _Counted implements UploadData {
  _Counted(this.inner, this.closed);
  final UploadData inner;
  final void Function() closed;
  @override
  Future<int> length() => inner.length();
  @override
  Future<List<int>> read(int offset, int count) => inner.read(offset, count);
  @override
  Future<void> close() async {
    closed();
    await inner.close();
  }
}

/// A server that keeps what it is sent, by folder.
class FakeServer {
  final folders = <String, String>{}; // id: path
  final uploads = <String>[]; // "path/name conflict"
  final trims = <String>[]; // "node?keep"
  int trimFails = 0;
  final holds = <String, List<Map<String, dynamic>>>{};
  int fail = 0;
  Map<String, String> sums = {};
  bool old = false; // from before files were compared one by one
  String? named; // what the one sent last was called, when the server had to give it another name

  // In UTF-8 as the server's, names such as "odd．␠" too.
  static http.Response _utf8(String body, int status, {Map<String, String> headers = const {}}) => http.Response.bytes(utf8.encode(body), status, headers: {'content-type': 'application/json; charset=utf-8', ...headers});

  // As the server's rule (server/internal/names): no dot or space at the end.
  static bool refused(String name) => name.endsWith('.') || name.endsWith(' ');
  static final _invalidName = _utf8(jsonEncode({'error': {'code': 'invalid_name', 'message': 'invalid name: name cannot end with a space or a dot'}}), 400);
  late final client = MockClient((r) async {
    final path = r.url.path;
    if (path.endsWith('/children') && r.method == 'POST') {
      final parent = path.split('/')[4], name = jsonDecode(r.body)['name'] as String;
      if (refused(name)) return _invalidName;
      final full = parent == 'root' ? name : '${folders[parent]}/$name';
      final id = 'id-${full.replaceAll('/', '_')}';
      folders[id] = full;
      return _utf8(jsonEncode({'id': id, 'name': name, 'kind': 'dir', 'rev': 1}), 200);
    }
    if (path.contains('/nodes/') && r.method == 'GET' && !path.endsWith('/children')) {
      final id = path.split('/').last;
      if (id == 'n' && named != null) return _utf8(jsonEncode({'id': 'n', 'name': named, 'kind': 'file', 'rev': 1, 'mtime': 0}), 200);
      return folders.containsKey(id) ? _utf8(jsonEncode({'id': id, 'name': folders[id], 'kind': 'dir', 'rev': 1, 'mtime': 0}), 200) : _utf8(jsonEncode({'error': {'code': 'not_found', 'message': 'gone'}}), 404);
    }
    if (path.endsWith('/children')) {
      final parent = path.split('/')[4], here = parent == 'root' ? '' : '${folders[parent]}/';
      return _utf8(jsonEncode({'items': [
        for (final e in folders.entries)
          if (e.value.startsWith(here) && !e.value.substring(here.length).contains('/')) {'id': e.key, 'name': e.value.substring(here.length), 'kind': 'dir', 'rev': 1, 'mtime': 0},
        ...?holds[folders[parent]],
      ]}), 200);
    }
    if (path.endsWith('/files/compare')) {
      return old ? http.Response('', 404) : _utf8(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items']) {'id': i['id'], 'state': sums[i['id']] == i['sha256'] ? 'same' : 'other'}]}), 200);
    }
    if (path.endsWith('/files/verify')) return _utf8(jsonEncode({'items': [for (final i in jsonDecode(r.body)['items']) if (sums.containsValue(i['sha256'])) {...i, 'id': 'y'}]}), 200);
    if (path.endsWith('/uploads')) {
      if (fail > 0) return _utf8(jsonEncode({'error': {'code': fail == 507 ? 'disk_full' : 'bad', 'message': 'no'}}), fail);
      final meta = {for (final kv in r.headers['Upload-Metadata']!.split(',')) kv.split(' ')[0]: utf8.decode(base64.decode(kv.split(' ')[1]))};
      if (refused(meta['filename']!)) return _invalidName;
      uploads.add('${folders[meta['parent_id']]}/${meta['filename']} ${meta['on_conflict']}');
      return http.Response('', 201, headers: {'kept-node-id': 'n'});
    }
    if (path.endsWith('/versions') && r.method == 'DELETE') {
      if (trimFails > 0) return _utf8(jsonEncode({'error': {'code': 'bad', 'message': 'no'}}), trimFails);
      trims.add('${path.split('/')[4]}?${r.url.query}');
      return _utf8(jsonEncode({'deleted': 1}), 200);
    }
    return http.Response('', 404);
  });
}

void main() {
  late Directory dir;
  final signal = WatchedFolder('signal', 'Signal');

  setUp(() async => dir = await Directory.systemTemp.createTemp('folders'));
  tearDown(() => dir.delete(recursive: true));

  FolderEntry entry(String path, {int size = 3, int mtime = 1}) => FolderEntry(path.replaceAll('/', '_'), path, size, mtime);

  Future<dynamic> run(FakeServer s, FakeFolders p, {List<WatchedFolder>? folders, bool wifiOnly = false, bool Function()? stop, String Function(FolderEntry)? sum, WatchedFolder Function(WatchedFolder)? change}) => runFolderBackup(
      Api('https://k', token: 't', client: s.client), p, 'root', [for (final f in folders ?? [signal]) (change ?? (f) => f)(f.copyWith(wifiOnly: wifiOnly))],
      stop: stop, sum: (_, e) async => (sum ?? (_) => 'mine')(e));

  test('Stop is heard while folders are listed, before anything goes (K1601)', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup')], 'notes': [entry('n.txt')]});
    var stopped = false;
    p.onList = (uri) => stopped = true; // Stop said while the first folder was being listed
    final res = await run(s, p, folders: [signal, WatchedFolder('notes', 'Notes')], stop: () => stopped);
    expect(res.stopped, 'paused');
    expect(res.sent, 0);
    expect(p.listed, ['signal'], reason: 'the next folder is not listed once Stop was said');
  });

  test('while it looks, it says which folder, how many files of about how many, and how many are new (K1701)', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')], 'notes': [entry('n.txt')]});
    await run(s, p, folders: [signal]); // both sent before
    p.files['signal'] = [entry('a.backup'), entry('b.backup'), entry('c.backup')];
    final said = <String>[];
    await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [signal, WatchedFolder('notes', 'Notes')], onProgress: (n) {
      if (n.looking) said.add('${n.inFolders} ${n.where} ${n.step}/${n.steps} ${n.checked}/${n.expected} new ${n.found}');
    });
    expect(said, containsAllInOrder([
      'true Signal 1/2 0/2 new 0', // in it, of about the two sent before
      'true Signal 1/2 2/2 new 0', // counting
      'true Signal 1/2 3/2 new 1', // through it: one new
      'true Notes 2/2 0/0 new 1', // never sent: nothing to go by
      'true Notes 2/2 1/0 new 2',
    ]));
  });

  test('how much is to go is known from the listing, and all of it is through at the end (K1702)', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup', size: 300), entry('b.backup', size: 700)]});
    final seen = <(bool, int, int, String?)>[];
    await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [signal], onProgress: (n) => seen.add((n.inFolders, n.bytesTotal, n.bytesDone, n.where)));
    expect(seen.first.$1, true, reason: 'folders from the very start, never "looking for new photos"');
    expect(seen.where((x) => x.$2 > 0).first.$2, 1000);
    expect(seen.last.$3, 1000);
    expect(seen.last.$4, 'Signal', reason: 'which folder goes');
  });

  test("WhatsApp's names with a dot at the end go, as ones that look the same, and only once (K1703)", () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('Sent/DOC-20250916-WA0008.'), entry('odd. /AUD-1.'), entry('ok.txt')]});
    final res = await run(s, p);
    expect(res.failed, 0, reason: 'the server refused every one of them');
    expect(res.sent, 3);
    expect(s.uploads.map((u) => u.split('/').last.split(' ').first), containsAll(['DOC-20250916-WA0008．', 'AUD-1．', 'ok.txt']));
    expect(s.uploads.any((u) => u.contains('odd．␠/')), true, reason: 'a folder of such a name too');
    expect((await run(s, p)).sent, 0, reason: 'remembered: not sent again');
  });

  test('Stop is heard in the middle of one big folder, and nothing goes (K1701)', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [for (var i = 0; i < 500; i++) entry('$i.backup')]});
    var stopped = false;
    final res = await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [signal], stop: () => stopped, onProgress: (n) {
      if (n.checked >= 40) stopped = true; // pressed while it counts
    });
    expect(res.stopped, 'paused');
    expect(p.cutAt, 40, reason: 'the listing itself ended there, not after the 500');
    expect(s.uploads, isEmpty);
  });

  test('each folder has its own network: the big one waits, the small one goes', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup')], 'notes': [entry('n.txt')]})..wifi = false;
    final res = await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [signal, WatchedFolder('notes', 'Notes', wifiOnly: false)]);
    expect((res.sent, res.waiting), (1, 1));
  });

  group('older copies', () {
    Future<(FakeServer, int)> run(WatchedFolder f, {int fail = 0}) async {
      final s = FakeServer()..trimFails = fail, p = FakeFolders(dir, {f.uri: [entry('a.backup')]});
      final res = await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [f]);
      return (s, res.sent);
    }

    test('are left to the server unless the folder says', () async {
      expect((await run(signal)).$1.trims, isEmpty);
    });

    test('are trimmed to what the folder says, also to none', () async {
      expect((await run(signal.copyWith(keepVersions: 3))).$1.trims, ['n?keep=3']);
      expect((await run(signal.copyWith(keepVersions: 0))).$1.trims, ['n?keep=0']);
    });

    test('a server that cannot trim does not make the file fail', () async {
      final (s, sent) = await run(signal.copyWith(keepVersions: 1), fail: 404);
      expect(s.trims, isEmpty);
      expect(sent, 1);
    });

    test('the choice survives being stored, and an old folder leaves it to the server', () {
      expect(WatchedFolder.fromJson(jsonDecode(jsonEncode(signal.copyWith(keepVersions: 0)))).keepVersions, 0);
      expect(WatchedFolder.fromJson(jsonDecode(jsonEncode(signal))).keepVersions, WatchedFolder.serverKeeps);
      expect(signal.copyWith(keepVersions: 1).copyWith(wifiOnly: false).keepVersions, 1);
    });
  });

  group('left out', () {
    test('hidden files and folders stay unless asked for, and chosen endings stay', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('.cache'), entry('.thumbs/t.jpg'), entry('b.TMP'), entry('c.log'), entry('noext')]});
      final res = await run(s, p, folders: [signal.copyWith(skip: WatchedFolder.endings('.tmp, LOG'))]);
      expect(s.uploads, ['Backups/Signal/a.backup replace', 'Backups/Signal/noext replace']);
      expect(res.sent, 2);
      final s2 = FakeServer();
      await run(s2, p..remembered = {}, folders: [signal.copyWith(hidden: true)]);
      expect(s2.uploads.length, 6, reason: 'hidden files asked for, nothing left out');
    });

    // As for the photos (the owner, 2026-12-25: "klasörlere uygulamadın mı").
    test('from a date on: older files stay on the phone, and one the phone has no date of goes', () async {
      int at(int y, int m, int d, [int h = 0]) => DateTime(y, m, d, h).millisecondsSinceEpoch;
      final all = [entry('old.txt', mtime: at(2024, 5, 1)), entry('sub/eve.txt', mtime: at(2026, 12, 24, 23)), entry('sub/day.txt', mtime: at(2026, 12, 25)), entry('new.txt', mtime: at(2026, 12, 26)), entry('none.txt', mtime: 0)];
      final s = FakeServer(), p = FakeFolders(dir, {'signal': all});
      final late = signal.copyWith(from: () => DateTime(2026, 12, 25));
      final res = await run(s, p, folders: [late]);
      expect(s.uploads, unorderedEquals(['Backups/Signal/sub/day.txt replace', 'Backups/Signal/new.txt replace', 'Backups/Signal/none.txt replace']));
      expect((res.sent, res.failed, res.stopped), (3, 0, null), reason: 'the older ones wait for nothing');
      expect(p.remembered.keys, everyElement(isNot(contains('old.txt'))), reason: 'nothing says it was sent: free up space goes by that');
      // One that went before goes again when it changed, whatever its date: an older copy put in its place.
      p.files['signal'] = [...all.take(3), entry('new.txt', size: 5, mtime: at(2020, 1, 1)), all.last];
      s.uploads.clear();
      await run(s, p, folders: [late]);
      expect(s.uploads, ['Backups/Signal/new.txt replace']);
      // Without the date the older ones go after all.
      s.uploads.clear();
      await run(s, p, folders: [late.copyWith(from: () => null)]);
      expect(s.uploads, unorderedEquals(['Backups/Signal/old.txt replace', 'Backups/Signal/sub/eve.txt replace']));
    });

    test('the date is kept with the folder, and another setting leaves it', () {
      WatchedFolder again(WatchedFolder f) => WatchedFolder.fromJson(jsonDecode(jsonEncode(f)));
      final late = again(signal.copyWith(from: () => DateTime(2026, 12, 25)));
      expect(late.from, DateTime(2026, 12, 25));
      expect(again(late.copyWith(wifiOnly: false)).from, DateTime(2026, 12, 25));
      expect(again(late.copyWith(from: () => null)).from, isNull);
      expect(again(signal).from, isNull);
    });

    test('a sub-folder left out stays with all below it, and one whose name only begins the same goes', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('Telegram/a.txt'), entry('Telegram/Video/b.txt'), entry('Telegram2/c.txt'), entry('Work/Telegram/d.txt'), entry('Telegram')]});
      await run(s, p, change: (f) => f.copyWith(without: ['Telegram']));
      expect(p.remembered.keys.toSet(), {'signal|Telegram2/c.txt', 'signal|Work/Telegram/d.txt', 'signal|Telegram'}, reason: 'a file of that name is no folder');
    });

    test('by size and by words in the name', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('small.txt', size: 5), entry('right.txt', size: 50), entry('big.txt', size: 500), entry('My DRAFT one.txt', size: 50), entry('draft/x.txt', size: 50)]});
      await run(s, p, change: (f) => f.copyWith(least: () => 10, most: () => 100, words: ['draft']));
      expect(p.remembered.keys.toSet(), {'signal|right.txt', 'signal|draft/x.txt'}, reason: 'words are looked for in the name of the file');
      final edge = WatchedFolder('content://x', 'X', least: 10, most: 100);
      expect([9, 10, 100, 101].map((n) => edge.why(entry('a', size: n), before: false)), [Stays.size, null, null, Stays.size]);
    });

    test('all of it survives being stored, and a folder of before has none of it', () {
      final f = WatchedFolder('content://x', 'X', without: ['A/B'], least: 1, most: 2, words: ['draft'], more: [const BackupTiming(mode: 'days', days: {6, 7}, minute: 600)], fresh: true);
      final back = WatchedFolder.fromJson(jsonDecode(jsonEncode(f.toJson())));
      expect((back.without, back.least, back.most, back.words, back.fresh).toString(), (['A/B'], 1, 2, ['draft'], true).toString());
      expect((back.more.single.mode, back.more.single.minute, back.more.single.days.length), ('days', 600, 2));
      final old = WatchedFolder.fromJson({'uri': 'content://x', 'name': 'X'});
      expect((old.without.isEmpty, old.least, old.most, old.words.isEmpty, old.more.isEmpty, old.fresh), (true, null, null, true, true, false));
      final none = back.copyWith(least: () => null, most: () => null);
      expect((none.least, none.most, none.words.single), (null, null, 'draft'));
    });

    test('what people type becomes endings', () {
      expect(WatchedFolder.endings(' .tmp, LOG;*.part  ..bak ,, '), ['tmp', 'log', 'part', 'bak']);
      expect(WatchedFolder.endings(''), isEmpty);
    });

    test('a paused folder sends nothing, is never due, and the pause survives being stored', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup')]});
      final paused = signal.copyWith(paused: true);
      final res = await run(s, p, folders: [paused]);
      expect(res.sent, 0);
      expect(s.uploads, isEmpty);
      expect(paused.due(DateTime(2030)), false);
      final back = WatchedFolder.fromJson(jsonDecode(jsonEncode(paused.copyWith(skip: ['tmp'], hidden: true))));
      expect((back.paused, back.hidden, back.skip.join()), (true, true, 'tmp'));
      final old = WatchedFolder.fromJson(jsonDecode(jsonEncode(signal)));
      expect((old.paused, old.hidden, old.skip.length), (false, false, 0));
    });
  });

  test('files go to Backups under the name of the folder, with what is below it', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('old/b.backup')]});
    final res = await run(s, p);
    expect(res.sent, 2);
    expect(s.uploads, ['Backups/Signal/a.backup replace', 'Backups/Signal/old/b.backup replace']);
    expect(p.open_, 0); // everything opened was closed
  });

  test('a folder given a place goes there, several files at once, each once', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [for (var i = 0; i < 6; i++) entry('f$i.backup'), entry('old/b.backup')]});
    final res = await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [signal.copyWith(dest: 'Phone/Signal', wifiOnly: false)], width: 3);
    expect(res.sent, 7);
    expect(s.uploads.toSet(), {for (var i = 0; i < 6; i++) 'Phone/Signal/f$i.backup replace', 'Phone/Signal/old/b.backup replace'});
    expect(s.uploads.length, 7);
    expect(p.open_, 0);
  });

  test('the folder deleted on the server gets everything again; moved, it does not', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')]});
    await run(s, p);
    s.uploads.clear();
    // Renamed: it is alive under another name, and new files go to a new one as before.
    final id = s.folders.keys.firstWhere((k) => s.folders[k] == 'Backups/Signal');
    s.folders[id] = 'Backups/Old Signal';
    expect((await run(s, p)).sent, 0);
    s.folders[id] = 'Backups/Signal';
    s.folders.remove(id);
    expect((await run(s, p)).sent, 2);
    expect(s.uploads, ['Backups/Signal/a.backup replace', 'Backups/Signal/b.backup replace']);
  });

  test('a second run sends nothing, and a changed or new file goes again', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')]});
    await run(s, p);
    s.uploads.clear();
    expect((await run(s, p)).sent, 0);
    p.files = {'signal': [entry('a.backup', mtime: 2), entry('b.backup'), entry('c.backup')]};
    await run(s, p);
    expect(s.uploads, ['Backups/Signal/a.backup replace', 'Backups/Signal/c.backup replace']);
  });

  test('deleted on the phone, nothing is asked of the server', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup')]});
    await run(s, p);
    p.files = {'signal': []};
    s.uploads.clear();
    final res = await run(s, p);
    expect(res.sent + res.failed, 0);
    expect(s.uploads, isEmpty);
  });

  test('after a reinstall what is on the server is not sent again', () async {
    final s = FakeServer()..holds['Backups/Signal'] = [{'id': 'x', 'name': 'a.backup', 'kind': 'file', 'size': 3, 'mtime': 1}];
    final p = FakeFolders(dir, {'signal': [entry('a.backup')]});
    expect((await run(s, p, sum: (_) => throw StateError('the date says it: nothing is read'))).sent, 0);
    expect(s.uploads, isEmpty);
    expect(p.remembered, isNotEmpty);
  });

  // A note with another word in it can be just as long.
  test('of another date it is read, and goes if it is not the same', () async {
    for (final (there, old, sent) in [('mine', false, 0), ('another', false, 1), ('mine', true, 0), ('another', true, 1)]) {
      final s = FakeServer()
        ..holds['Backups/Signal'] = [{'id': 'x', 'name': 'a.backup', 'kind': 'file', 'size': 3, 'mtime': 5}]
        ..sums = {'x': there}
        ..old = old;
      final p = FakeFolders(dir, {'signal': [entry('a.backup')]});
      expect((await run(s, p, sum: (_) => 'mine')).sent, sent, reason: '$there, an ${old ? 'old' : 'up to date'} server');
      expect(p.remembered, isNotEmpty);
    }
    final s = FakeServer()..holds['Backups/Signal'] = [{'id': 'x', 'name': 'a.backup', 'kind': 'file', 'size': 3, 'mtime': 5}]..sums = {'x': 'mine'};
    expect((await run(s, FakeFolders(dir, {'signal': [entry('a.backup')]}), sum: (_) => throw PlatformException(code: 'folders'))).sent, 1, reason: 'one that cannot be read whole goes');
  });

  // The server takes no dot at the end, so it goes with one that looks the same; another file may have that very name.
  test('two files whose names become one on the server both go, now and later', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.'), entry('n/b.txt'), entry('n/b．'), entry('n/b.')]});
    expect((await run(s, p)).sent, 4);
    expect(s.uploads, unorderedEquals(['Backups/Signal/a． replace', 'Backups/Signal/n/b.txt replace', 'Backups/Signal/n/b． replace', 'Backups/Signal/n/b． (2) replace']));
    s.uploads.clear();
    p.files['signal'] = [entry('a.'), entry('a．'), entry('n/b.txt'), entry('n/b.', mtime: 2)];
    expect((await run(s, p)).sent, 3);
    expect(s.uploads, unorderedEquals(['Backups/Signal/a． (2) replace', 'Backups/Signal/a． replace', 'Backups/Signal/n/b． (2) replace']), reason: 'the first goes again beside the new one, and one with a number keeps it');
    s.uploads.clear();
    expect((await run(s, p)).sent, 0);
  });

  test('a folder that cannot be read is skipped, and the others go', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup')]});
    final res = await run(s, p, folders: [WatchedFolder('gone', 'Gone'), signal]);
    expect(res.sent, 1);
    expect(res.failed, 1);
  });

  test('one file that fails does not stop the rest, and goes again next time', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')]})..broken.add('a.backup');
    final res = await run(s, p);
    expect((res.sent, res.failed), (1, 1));
    p.broken.clear();
    s.uploads.clear();
    await run(s, p);
    expect(s.uploads, ['Backups/Signal/a.backup replace']);
  });

  test('a full server stops the run, and nothing counts as sent', () async {
    final s = FakeServer()..fail = 507, p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')]});
    final res = await run(s, p);
    expect(res.stopped, isNotNull);
    expect(p.remembered, isEmpty);
    expect(p.open_, 0);
  });

  test('without Wi-Fi it waits, and a pause stops after the file in hand', () async {
    final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('a.backup'), entry('b.backup')]})..wifi = false;
    expect((await run(s, p, wifiOnly: true)).stopped, 'wifi');
    expect(s.uploads, isEmpty);
    final res = await run(s, p, stop: () => s.uploads.isNotEmpty); // pressed while the first file goes up
    expect(res.stopped, 'paused');
    expect(s.uploads, hasLength(1));
    expect(p.remembered.keys, ['signal|a.backup']);
  });

  test('a folder that waits for a charger is due only with one, and remembers it', () {
    final at = DateTime(2026, 11, 12, 3);
    final f = WatchedFolder('content://x', 'Signal', chargerOnly: true);
    expect(f.due(at), true);
    expect(f.dueNow(at, charging: false), false, reason: 'its time came without a charger: it waits');
    expect(f.dueNow(at, charging: true), true);
    expect(WatchedFolder('content://x', 'Other').dueNow(at, charging: false), true, reason: 'the others do not wait with it');
    final back = WatchedFolder.fromJson(jsonDecode(jsonEncode(f.toJson())));
    expect(back.chargerOnly, true);
    expect(WatchedFolder.fromJson(jsonDecode(jsonEncode(f.copyWith(unfinished: true).toJson()))).unfinished, true, reason: 'kept (K1702)');
    expect(back.unfinished, false);
    expect(WatchedFolder.fromJson(jsonDecode(jsonEncode(back.copyWith(chargerOnly: false).toJson()))).chargerOnly, false);
  });

  group('a look before it starts', () {
    test('says what goes and why the rest stays, and the run does just that', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('old.txt', size: 10), entry('sent.txt', size: 10)]});
      await run(s, p);
      p.files['signal'] = [entry('sent.txt', size: 10), entry('new.txt', size: 20), entry('Sub/new2.txt', size: 30), entry('Telegram/x.txt', size: 99), entry('.hidden', size: 1), entry('a.tmp', size: 1), entry('huge.txt', size: 9000), entry('draft.txt', size: 5)];
      final f = WatchedFolder('signal', 'Signal', wifiOnly: false, without: ['Telegram'], skip: ['tmp'], most: 1000, words: ['draft']);
      final before = {...p.remembered}, uploads = s.uploads.length;
      final look = await lookOver(p, f);
      expect((look.goes, look.bytes, look.sent), (2, 50, 1));
      expect(look.stays, {Stays.folder: 1, Stays.hidden: 1, Stays.type: 1, Stays.size: 1, Stays.word: 1});
      expect(look.into, {'': (1, 20), 'Sub': (1, 30)}, reason: 'by the first folder it lies in');
      expect(p.remembered, before, reason: 'nothing is touched');
      expect((s.uploads.length, p.open_), (uploads, 0));
      final res = await runFolderBackup(Api('https://k', token: 't', client: s.client), p, 'root', [f]);
      expect(res.sent, look.goes);
    });

    test('of a folder in the vault it goes by what went there', () async {
      final p = FakeFolders(dir, {'signal': [entry('a.txt'), entry('b.txt')]});
      p.remembered = {'signal|a.txt': '10:1', 'vault|signal|b.txt': '${entry('b.txt').size}:${entry('b.txt').mtime}'};
      final look = await lookOver(p, WatchedFolder('signal', 'Signal', toVault: true));
      expect((look.goes, look.sent), (1, 1));
    });
  });

  group('compared from the start', () {
    test('what the server lost goes again, what it has does not, and a normal run would not have seen it', () async {
      final s = FakeServer(), p = FakeFolders(dir, {'signal': [entry('kept.txt'), entry('lost.txt')]});
      await run(s, p);
      s.holds['Backups/Signal'] = [
        {'id': 'n1', 'name': 'kept.txt', 'kind': 'file', 'size': entry('kept.txt').size, 'mtime': entry('kept.txt').mtime, 'rev': 1},
      ];
      s.uploads.clear();
      expect((await run(s, p)).sent, 0, reason: 'by what was written down, all is there');
      expect((await run(s, p, change: (f) => f.copyWith(fresh: true))).sent, 1);
      expect(s.uploads.single, contains('lost.txt'));
    });

    test('is over when a run went to its end, not when one was cut off', () async {
      SharedPreferences.setMockInitialValues({'camera-folders': [jsonEncode(WatchedFolder('a', 'A', fresh: true))]});
      await foldersCut(await watchedFolders(), goOn: true);
      expect((await watchedFolders()).single.fresh, true);
      await foldersRan(await watchedFolders(), DateTime(2026, 12, 26));
      expect((await watchedFolders()).single.fresh, false);
    });
  });

  group('several times', () {
    // Weekdays at 23:00, at the weekend at 10:00. 2026-12-25 is a Friday.
    final f = WatchedFolder('content://x', 'X', timing: const BackupTiming(mode: 'days', days: {1, 2, 3, 4, 5}, minute: 23 * 60), more: [const BackupTiming(mode: 'days', days: {6, 7}, minute: 10 * 60)]);
    test('it is due at each of them, once', () {
      final friday = f.copyWith(lastRun: DateTime(2026, 12, 24, 23, 1));
      expect(friday.due(DateTime(2026, 12, 25, 22, 59)), false);
      expect(friday.due(DateTime(2026, 12, 25, 23)), true);
      final went = f.copyWith(lastRun: DateTime(2026, 12, 25, 23, 1));
      expect(went.due(DateTime(2026, 12, 26, 9, 59)), false);
      expect(went.due(DateTime(2026, 12, 26, 10)), true);
      expect(f.copyWith(lastRun: DateTime(2026, 12, 26, 10, 1)).due(DateTime(2026, 12, 26, 23, 30)), false, reason: 'not at the weekday time on a Saturday');
    });

    test('the alarm is for the next of them', () {
      expect(f.copyWith(lastRun: DateTime(2026, 12, 25, 23, 1)).next(DateTime(2026, 12, 25, 23, 5)), DateTime(2026, 12, 26, 10));
      expect(f.copyWith(lastRun: DateTime(2026, 12, 27, 10, 1)).next(DateTime(2026, 12, 27, 11)), DateTime(2026, 12, 28, 23));
    });
  });

  test('held while one chooses: not due, and next at its end; a clock set back does not hold it for days', () {
    final now = DateTime(2026, 12, 26, 12), f = WatchedFolder('u', 'U', heldUntil: now.add(const Duration(minutes: 15)));
    expect((f.due(now), f.next(now)), (false, f.heldUntil));
    expect(f.due(f.heldUntil!), true);
    expect(f.due(now.subtract(const Duration(days: 3))), true);
    expect(WatchedFolder.fromJson(jsonDecode(jsonEncode(f))).heldUntil, f.heldUntil);
    expect(f.copyWith(heldUntil: () => null).heldUntil, null);
  });
}
