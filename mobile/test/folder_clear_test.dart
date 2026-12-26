import 'dart:convert';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:keptbox/api.dart';
import 'package:keptbox/folder_backup.dart';
import 'package:keptbox/folder_clear.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

import 'folder_backup_test.dart' show FakeFolders, FakeServer;

class _Clearing implements ClearingPhone {
  _Clearing(this.phone);
  final FakeFolders phone;
  bool allowed = true;
  final gone = <String>[];
  final sums = <String, String>{};
  void Function(FolderEntry e)? before; // just before one goes
  @override
  Future<bool> canDelete(WatchedFolder f) async => allowed;
  @override
  Future<String?> sum(WatchedFolder f, FolderEntry e) async => sums[e.path] ?? 'sum ${e.path}';
  @override
  Future<bool> deleteAs(WatchedFolder f, FolderEntry e) async {
    before?.call(e);
    final now = phone.files[f.uri]!.where((x) => x.id == e.id).firstOrNull;
    if (now == null || now.size != e.size || now.mtime != e.mtime) return false;
    phone.files[f.uri]!.remove(now);
    gone.add(e.path);
    return true;
  }
}

// What leaves the phone by itself (ADR 0110): never anything the server does not hold, at its place, byte for byte.
void main() {
  late Directory dir;
  setUp(() async => dir = await Directory.systemTemp.createTemp('clear'));
  tearDown(() => dir.delete(recursive: true));

  final now = DateTime(2026, 12, 26), day = const Duration(days: 1).inMilliseconds, today = now.millisecondsSinceEpoch;
  FolderEntry entry(String path, {int days = 40, int size = 3}) => FolderEntry(path.replaceAll('/', '_'), path, size, today - days * day);
  final rec = WatchedFolder('rec', 'Rec', dest: 'Rec', wifiOnly: false, clearAfter: 30);

  late FakeServer s;
  late FakeFolders p;
  late _Clearing c;
  Api api() => Api('https://k', token: 't', client: s.client);
  Future<dynamic> run([WatchedFolder? f]) => runFolderBackup(api(), p, 'root', [f ?? rec], sum: (_, e) async => 'sum ${e.path}');
  Future<({int files, int bytes})> clear([WatchedFolder? f]) => clearSent(api(), p, c, 'root', f ?? rec, now: now);

  /// The phone sent these before, and the server holds them.
  void given(List<FolderEntry> files, {Map<String, String> other = const {}}) {
    s = FakeServer()..folders['id-Rec'] = 'Rec';
    p = FakeFolders(dir, {'rec': [...files]});
    c = _Clearing(p);
    for (final e in files) {
      final cut = e.path.lastIndexOf('/'), at = cut < 0 ? 'Rec' : 'Rec/${e.path.substring(0, cut)}';
      if (cut >= 0) s.folders['id-${at.replaceAll('/', '_')}'] = at;
      (s.holds[at] ??= []).add({'id': 'n-${e.id}', 'name': e.path.substring(cut + 1), 'kind': 'file', 'size': e.size, 'mtime': e.mtime, 'rev': 1});
      s.sums['n-${e.id}'] = other[e.path] ?? 'sum ${e.path}';
      p.remembered['rec|${e.path}'] = '${e.size}:${e.mtime}';
    }
  }

  test('what is there long enough goes, also in sub-folders; the new, the unsent and the left out stay', () async {
    given([entry('old.m4a'), entry('Sub/old.m4a', size: 5), entry('new.m4a', days: 3), entry('unsent.m4a'), entry('.hidden')]);
    p.remembered.remove('rec|unsent.m4a');
    expect(await clear(), (files: 2, bytes: 8));
    expect(c.gone.toSet(), {'old.m4a', 'Sub/old.m4a'});
    expect(p.remembered.keys.toSet(), {'rec|new.m4a', 'rec|.hidden'});
  });

  test('nothing goes that the server does not hold the same at its place', () async {
    given([entry('other.m4a'), entry('longer.m4a'), entry('lost.m4a')], other: {'other.m4a': 'rotten'});
    s.holds['Rec']!.removeWhere((n) => n['name'] == 'lost.m4a');
    s.holds['Rec']!.firstWhere((n) => n['name'] == 'longer.m4a')['size'] = 4;
    expect((await clear()).files, 0);
    expect(c.gone, isEmpty);
    expect(p.remembered, hasLength(3), reason: 'and they are still known as sent');
    s.folders.clear();
    expect((await clear()).files, 0, reason: 'the whole folder is gone there');
    expect(s.folders, isEmpty, reason: 'and none is made by looking');
  });

  test('a server that does not answer, or not of all, deletes nothing', () async {
    given([entry('a.m4a')]);
    s.old = true;
    await expectLater(clear(), throwsA(isA<ApiError>()));
    expect(c.gone, isEmpty);
  });

  test('one that changes while it is compared stays, and so does one the phone cannot read', () async {
    given([entry('a.m4a')]);
    c.before = (e) => p.files['rec'] = [entry('a.m4a', days: 0, size: 9)];
    expect((await clear()).files, 0);
    expect(p.files['rec'], hasLength(1));
  });

  test('off, paused, in the vault, in a folder of somebody else or without leave to delete: nothing is even read', () async {
    given([entry('a.m4a')]);
    for (final f in [rec.copyWith(clearAfter: () => null), rec.copyWith(paused: true), rec.copyWith(toVault: true), rec.copyWith(dest: 'shared:x:Family')]) {
      expect((await clear(f)).files, 0);
    }
    c.allowed = false;
    expect((await clear()).files, 0);
    expect((p.listed.length, c.gone.length), (0, 0));
  });

  test('stopped while it lists, nothing goes and nothing is wrong', () async {
    given([entry('a.m4a')]);
    expect(await clearSent(api(), p, c, 'root', rec, now: now, stop: () => true), (files: 0, bytes: 0));
    expect(p.files['rec'], hasLength(1));
  });

  test('days count from when it went, too: an old file that came today stays', () {
    final e = entry('a.m4a');
    expect(rec.ripe(e, null, now), true);
    expect(rec.ripe(e, today - 29 * day, now), false);
    expect(rec.ripe(e, today - 30 * day, now), true);
    expect(rec.ripe(FolderEntry('x', 'x', 3, 0), null, now), false, reason: 'no date: nothing is guessed');
    expect(rec.ripe(entry('empty', size: 0), null, now), false);
  });

  group('the next file of the same name', () {
    test('never takes the place of the only copy: it goes beside it, and keeps that name', () async {
      given([entry('Recording 1.m4a')]);
      await clear();
      p.files['rec'] = [entry('Recording 1.m4a', days: 0, size: 7)];
      s.named = 'Recording 1 (2).m4a';
      await run();
      expect(s.uploads, ['Rec/Recording 1.m4a rename']);
      // It changes: the second one is replaced, not the first.
      p.files['rec'] = [entry('Recording 1.m4a', days: 0, size: 8)];
      await run();
      expect(s.uploads.last, 'Rec/Recording 1 (2).m4a replace');
    });

    test('also when the setting is off again, and when the person deleted the file', () async {
      given([entry('Recording 1.m4a')]);
      await clear();
      p.files['rec'] = [entry('Recording 1.m4a', days: 0, size: 7)];
      final off = WatchedFolder.fromJson(jsonDecode(jsonEncode(rec.copyWith(clearAfter: () => null).toJson())));
      expect((off.clearAfter, off.cleared), (null, true));
      await run(off);
      expect(s.uploads, ['Rec/Recording 1.m4a rename']);

      given([entry('Recording 1.m4a')]);
      p.files['rec'] = [];
      await run(off);
      expect(p.remembered, isEmpty);
      p.files['rec'] = [entry('Recording 1.m4a', days: 0, size: 7)];
      await run(off);
      expect(s.uploads, ['Rec/Recording 1.m4a rename']);
    });

    // The emulator, 2026-12-26: after a reinstall "Recording 1 (2)" went once more, as "Recording 1 (3)".
    test('one that lies there with a number is known again after a reinstall, and does not go twice', () async {
      given([entry('Recording 1.m4a')]);
      await clear();
      final second = entry('Recording 1.m4a', days: 0, size: 7);
      s.holds['Rec']!.addAll([
        {'id': 'n-2', 'name': 'Recording 1 (2).m4a', 'kind': 'file', 'size': 7, 'mtime': 5, 'rev': 1},
        {'id': 'n-3', 'name': 'Recording 1 (3).m4a', 'kind': 'file', 'size': 7, 'mtime': second.mtime, 'rev': 1},
      ]);
      s.sums['n-2'] = 'another';
      s.sums['n-3'] = 'sum Recording 1.m4a';
      p.files['rec'] = [second];
      await run();
      expect(s.uploads, isEmpty);
      p.files['rec'] = [entry('Recording 1.m4a', days: 0, size: 8)];
      await run();
      expect(s.uploads, ['Rec/Recording 1 (3).m4a replace'], reason: 'it is that one from now on');
    });

    test('one brought back from the server stays as long as the others, however old its date', () async {
      given([entry('a.m4a')]);
      await clear();
      expect(c.gone, ['a.m4a']);
      p.files['rec'] = [entry('a.m4a')];
      await run();
      expect(s.uploads, isEmpty);
      c.gone.clear();
      final at = DateTime.now();
      expect(await clearSent(api(), p, c, 'root', rec, now: at.add(const Duration(days: 29))), (files: 0, bytes: 0));
      expect(await clearSent(api(), p, c, 'root', rec, now: at.add(const Duration(days: 31))), (files: 1, bytes: 3));
    });

    test('cut off between forgetting and deleting: it is found on the server, and does not go twice', () async {
      given([entry('a.m4a')]);
      c.before = (_) => throw StateError('the app was killed');
      await expectLater(clear(), throwsStateError);
      expect(p.remembered, isEmpty, reason: 'forgotten first');
      await run();
      expect(s.uploads, isEmpty);
      expect(p.remembered.keys, contains('rec|a.m4a'));
    });

    test('in a folder nothing ever left, a changed file takes the place of the old one as before', () async {
      given([entry('db.kdbx')]);
      p.remembered.clear();
      p.files['rec'] = [entry('db.kdbx', days: 0, size: 7)];
      await run(WatchedFolder('rec', 'Rec', dest: 'Rec', wifiOnly: false));
      expect(s.uploads, ['Rec/db.kdbx replace']);
    });
  });
}
