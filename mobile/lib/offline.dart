import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'aside.dart';
import 'locked_phone.dart' show LockedCopy;
import 'network_wait.dart';
import 'photo_list.dart' show monthsFromJson, monthsToJson;
import 'vault.dart' show safeName;

/// How much a folder holds, at any depth.
Future<int> folderSize(Directory d) async {
  if (!await d.exists()) return 0;
  var size = 0;
  await for (final e in d.list(recursive: true, followLinks: false)) {
    if (e is File) size += await e.length();
  }
  return size;
}

/// A file or folder the person asked to keep on the phone. By itself it stays up to date on Wi-Fi;
/// without [auto], only when asked.
class OfflineRoot {
  OfflineRoot(this.id, this.name, this.isDir, {this.auto = true, this.checked, this.ofOthers = false, this.sharedBy, this.album});
  factory OfflineRoot.fromJson(Map<String, dynamic> j) => OfflineRoot(j['id'], j['name'], j['dir'] ?? false, auto: j['auto'] ?? true, checked: j['checked'], ofOthers: j['of_others'] == true, sharedBy: j['shared_by'], album: j['album']);
  final String id, name;
  final bool isDir;
  final bool ofOthers;
  final String? sharedBy, album;
  bool auto;
  int? checked; // when it was last brought up to date
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'dir': isDir, 'auto': auto, if (checked != null) 'checked': checked, if (ofOthers) 'of_others': true, 'shared_by': ?sharedBy, 'album': ?album};
}

class OfflineFile {
  OfflineFile(this.id, this.name, this.rev, this.size, this.mime, this.at, this.roots, {this.ofOthers = false, this.sharedBy, this.album, this.date});
  factory OfflineFile.fromJson(Map<String, dynamic> j) => OfflineFile(j['id'], j['name'], j['rev'], j['size'], j['mime'], j['at'], {...(j['roots'] as List).cast<String>()}, ofOthers: j['of_others'] == true, sharedBy: j['shared_by'], album: j['album'], date: j['date']);
  final String id, name, at; // at: its name in the folder of kept files
  final int rev, size;
  final int? date;
  final String? mime;
  final bool ofOthers;
  final String? sharedBy, album;
  final Set<String> roots; // what it is kept for: a file can be in two kept folders
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'rev': rev, 'size': size, 'mime': mime, 'at': at, 'roots': roots.toList(), 'date': ?date, if (ofOthers) 'of_others': true, 'shared_by': ?sharedBy, 'album': ?album};

  Node node({int when = 0}) => Node(id, name, false, size, mime, rev, date ?? when)
    ..ofOthers = ofOthers
    ..sharedBy = sharedBy
    ..album = album
    ..ownershipUnknown = true; // older kept entries had no owner information
}

/// What is kept on this phone to use without a connection. Private to the app, unlike what is saved
/// to Downloads, and kept up to date: a file that changed on the server comes again, and one that left
/// a kept folder goes. A kept file that is gone from the server stays until the person drops it.
class Offline extends ChangeNotifier {
  static final instance = Offline();

  Directory? _dir;
  final roots = <OfflineRoot>[];
  final files = <String, OfflineFile>{};
  final _saved = <String>{}; // name and size from older saves
  final _savedRevisions = <(String, int)>{};
  bool syncing = false;

  /// How far each kept file or folder is, 0 to 1, while it comes.
  final progress = <String, double>{};
  final _waiting = <String?>{}; // asked for while another went on: null is all of them

  /// Stopped by hand, to go on later from the file in hand (K1112).
  final paused = <String>{};

  /// The server could not be reached: waiting for the network, to go on by itself (K1112).
  final offline = <String>{};
  final _resumed = <String, Completer<void>>{};

  void pause(String root) {
    if (!kept(root) || !progress.containsKey(root)) return;
    paused.add(root);
    notifyListeners();
  }

  void resume(String root) {
    if (!paused.remove(root)) return;
    _resumed.remove(root)?.complete();
    notifyListeners();
  }

  // A pause waits here; out of reach, one asked for by hand ([patient]) waits for the network, an automatic
  // round leaves it for the next; then [work] goes again. No longer kept, it ends with Cancelled.
  Future<T> _reach<T>(String root, Future<T> Function() work, {required bool patient}) async {
    while (true) {
      while (paused.contains(root) && kept(root)) {
        await (_resumed[root] ??= Completer<void>()).future;
      }
      if (!kept(root)) throw const Cancelled();
      try {
        return await work();
      } on Cancelled {
        if (!kept(root)) rethrow;
        // Paused in the middle of a file: round again, to wait for the resume.
      } catch (e) {
        if (!patient || !unreachable(e)) rethrow;
        offline.add(root);
        notifyListeners();
        await untilOnline(stop: () => !kept(root) || paused.contains(root));
        offline.remove(root);
        notifyListeners();
      }
    }
  }

  /// What is on its way to the phone right now, for the Transfers page.
  List<OfflineRoot> get coming => roots.where((r) => progress.containsKey(r.id)).toList();

  File get _index => File('${_dir!.path}/index.json');

  Future<void> load([Directory? dir]) async {
    final d = dir ?? Directory('${(await getApplicationSupportDirectory()).path}/offline');
    await d.create(recursive: true);
    _dir = d;
    roots.clear();
    files.clear();
    if (await _index.exists()) {
      final j = jsonDecode(await _index.readAsString());
      roots.addAll([for (final r in j['roots']) OfflineRoot.fromJson(r)]);
      files.addAll({for (final f in j['files']) f['id'] as String: OfflineFile.fromJson(f)});
    }
    notifyListeners();
  }

  Future<void> _save() => _index.writeAsString(jsonEncode({'roots': roots, 'files': files.values.toList()}));

  bool kept(String id) => roots.any((r) => r.id == id);

  /// The kept folders a file is on the phone for, besides being kept itself.
  List<OfflineRoot> keptWith(Node n) {
    final f = files[n.id];
    if (f == null) return const [];
    return [for (final r in roots) if (r.id != n.id && f.roots.contains(r.id)) r];
  }

  /// Kept on the phone, by itself or with a folder.
  bool isKept(Node n) => !n.locked && (kept(n.id) || keptWith(n).isNotEmpty);

  /// Whether a file is on the phone, kept or saved.
  bool onPhone(Node n) => !n.locked && (kept(n.id) || hasCopy(n));

  bool hasCopy(Node n) => !n.locked && !n.isDir &&
      (files[n.id]?.rev == n.rev || _savedRevisions.contains((n.id, n.rev)) || _saved.contains(savedKey(n.name, n.size)));

  static String savedKey(String name, int size) => '$name|$size';

  void noteSaved(Iterable<String> keys, {Iterable<(String, int)> revisions = const []}) {
    _savedRevisions
      ..clear()
      ..addAll(revisions);
    _saved
      ..clear()
      ..addAll(keys);
    notifyListeners();
  }

  /// The kept copy of this very revision, if there is one.
  File? fileOf(Node n) {
    if (n is LockedCopy) return n.file; // there without the network, too
    final f = n.locked ? null : files[n.id];
    return f == null || f.rev != n.rev ? null : pathOf(f);
  }

  File pathOf(OfflineFile f) => File('${_dir!.path}/${f.at}');

  int get bytes => files.values.fold(0, (sum, f) => sum + f.size);

  List<OfflineFile> filesOf(String root) => [
        for (final f in files.values)
          if (f.roots.contains(root)) f,
      ]..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));

  Future<void> keep(Api api, Node n) async {
    if (!kept(n.id)) roots.add(OfflineRoot(n.id, n.name, n.isDir, ofOthers: n.ofOthers, sharedBy: n.sharedBy, album: n.album));
    await _save();
    notifyListeners();
    await sync(api, only: n.id);
    if (_refused.remove(n.id) case final why?) throw why;
  }

  /// Those the server did not give when they were to be kept, and why.
  final _refused = <String, ApiError>{};

  /// Whether this one comes by itself on Wi-Fi.
  Future<void> setAuto(String root, bool on) async {
    for (final r in roots.where((r) => r.id == root)) {
      r.auto = on;
    }
    await _save();
    notifyListeners();
  }

  File _listingOf(String folder) => File('${_dir!.path}/listings/${safeName(folder)}.json');

  /// Remembers what a folder held, to show it when the server cannot be reached. Never in the way:
  /// without it only that view is missing.
  Future<void> saveListing(String folder, List<Node> items) async {
    if (_dir == null) return;
    try {
      final file = _listingOf(folder);
      await file.parent.create(recursive: true);
      await file.writeAsString(jsonEncode(items));
    } on FileSystemException {
      // No room on the phone: the list is only a convenience.
    }
  }

  /// Takes these out of every list kept for when there is no connection: they went where nothing shows them.
  Future<void> unlist(Set<String> ids) async {
    final dir = _dir;
    if (dir == null || ids.isEmpty) return;
    unlisted++;
    await _inTurn(() async {
      try {
        final lists = _listingOf('x').parent;
        if (!await lists.exists()) return;
        await for (final file in lists.list()) {
          if (file is! File) continue;
          final path = file.path;
          await _asideWithout(path, ids, await file.length());
        }
      } on FileSystemException {
        // Written anew the next time they are read from the server.
      }
    });
  }

  static Future<void> _asideWithout(String path, Set<String> ids, int size) => aside(size, () => _without(path, ids));

  static void _without(String path, Set<String> ids) {
    final file = File(path);
    final text = file.readAsStringSync();
    if (ids.length < 20 && !ids.any(text.contains)) return;
    try {
      final all = jsonDecode(text);
      if (all is! List) return;
      final left = [for (final j in all) if (j is! Map || !ids.contains(j['id'])) j];
      if (left.length < all.length) file.writeAsStringSync(jsonEncode(left));
    } on FormatException {
      file.deleteSync(); // no use to anyone, and it names them
    }
  }

  /// Goes up each time something is taken out of the kept lists: a list read before that is not to be kept after it.
  int unlisted = 0;
  Future<void>? _writing;
  Future<void> _inTurn(Future<void> Function() work) async {
    final before = _writing, mine = Completer<void>();
    _writing = mine.future;
    try {
      await before;
      await work();
    } finally {
      mine.complete(); // one that failed holds up none after it
      if (identical(_writing, mine.future)) _writing = null;
    }
  }

  /// The whole photo list by month (photo_list.dart), unless something was taken out of the lists since [read].
  Future<void> keepMonths(String name, List<ListedMonth> months, {required int read}) => _inTurn(() async {
        if (_dir == null || read != unlisted) return;
        final path = _listingOf(name).path, files = months.fold(0, (a, m) => a + m.items.length);
        try {
          await _asideWrite(path, months, files * 300);
        } on FileSystemException {
          // No room on the phone: the page reads it from the server, as before.
        }
      });

  static Future<void> _asideWrite(String path, List<ListedMonth> months, int size) => aside(size, () => _writeMonths(path, months));

  static void _writeMonths(String path, List<ListedMonth> months) {
    File(path).parent.createSync(recursive: true);
    final part = File('$path.part')..writeAsStringSync(jsonEncode(monthsToJson(months)));
    part.renameSync(path); // whole, or as it was
  }

  static Future<List<ListedMonth>?> _asideRead(String path, int size) => aside(size, () => monthsFromJson(jsonDecode(File(path).readAsStringSync())));

  Future<List<ListedMonth>?> monthsKept(String name) async {
    if (_dir == null) return null;
    await _writing;
    try {
      final path = _listingOf(name).path, file = File(path);
      if (!await file.exists()) return null;
      return await _asideRead(path, await file.length());
    } on FileSystemException {
      return null;
    } on FormatException {
      return null;
    } on TypeError {
      return null; // not as this app writes it
    }
  }

  /// A small answer of the server's kept as it came, shown at once next time (K1733: the home's storage).
  Future<void> saveAnswer(String name, Map<String, dynamic> answer) async {
    if (_dir == null) return;
    try {
      final file = _listingOf('answer-$name');
      await file.parent.create(recursive: true);
      await file.writeAsString(jsonEncode(answer));
    } on FileSystemException {
      // Only a convenience.
    }
  }

  Future<Map<String, dynamic>?> answer(String name) async {
    if (_dir == null) return null;
    try {
      final file = _listingOf('answer-$name');
      if (!await file.exists()) return null;
      return jsonDecode(await file.readAsString()) as Map<String, dynamic>;
    } on FileSystemException {
      return null;
    } on FormatException {
      return null;
    }
  }

  Future<List<Node>?> listing(String folder) async {
    if (_dir == null) return null;
    try {
      final file = _listingOf(folder);
      if (!await file.exists()) return null;
      return [for (final j in jsonDecode(await file.readAsString()) as List) Node.fromJson(j)];
    } on FileSystemException {
      return null;
    } on FormatException {
      return null;
    }
  }

  Future<void> drop(String root) async {
    roots.removeWhere((r) => r.id == root);
    paused.remove(root);
    _resumed.remove(root)?.complete(); // a paused one ends now
    for (final f in files.values.toList()) {
      if (f.roots.remove(root) && f.roots.isEmpty) await _remove(f);
    }
    await _save();
    notifyListeners();
  }

  /// A file that went into the vault: what was kept of it here could be read without the vault.
  Future<void> forget(String id) async {
    final f = files[id];
    if (f == null && !roots.any((r) => r.id == id)) return;
    roots.removeWhere((r) => r.id == id);
    paused.remove(id);
    _resumed.remove(id)?.complete();
    if (f != null) await _remove(f);
    await _save();
    notifyListeners();
  }

  Future<void> _remove(OfflineFile f) async {
    files.remove(f.id);
    final file = pathOf(f);
    if (await file.exists()) await file.delete();
  }

  /// Everything goes, as when signing out: what was kept is that person's.
  Future<void> clear() async {
    roots.clear();
    files.clear();
    _saved.clear();
    _savedRevisions.clear();
    unlisted++; // a list on its way in is not written any more
    final d = _dir;
    await _inTurn(() async {
      if (d != null && await d.exists()) {
        await d.delete(recursive: true);
        await d.create(recursive: true);
      }
    });
    notifyListeners();
  }

  /// Brings what is kept up to date, and answers with how many files came: [only] one, or those that
  /// come by themselves ([auto]), or all. What cannot be reached now stays as it is, for the next time:
  /// a broken connection must not take a copy away. Asked while another goes on, it goes after that.
  Future<int> sync(Api api, {String? only, bool auto = false}) async {
    if (syncing) {
      _waiting.add(only);
      return 0;
    }
    syncing = true;
    notifyListeners();
    var got = 0;
    try {
      for (final root in roots.where((r) => only == null ? (!auto || r.auto) : r.id == only).toList()) {
        final seen = <String>{};
        var whole = true;
        try {
          final found = await _reach(root.id, () async => root.isDir ? await _walk(api, root.id, () => whole = false) : [await api.node(root.id)], patient: only != null);
          for (final n in found) {
            n.ofOthers |= root.ofOthers;
            n.sharedBy ??= root.sharedBy;
            n.album ??= root.album;
          }
          got += await _bring(api, found, root.id, seen, patient: only != null);
        } on ApiError catch (e) {
          // Gone from the server, or not for this person, in the server's own words, and nothing of it here: it said that
          // it is kept, with nothing to open.
          if (const {403, 404}.contains(e.status) && e.code != 'http_error' && filesOf(root.id).isEmpty) {
            _refused[root.id] = e;
            await drop(root.id);
          }
          continue;
        } on Exception {
          continue; // the line went, no room on the phone, or no longer kept: dropped while it came
        } finally {
          progress.remove(root.id);
          paused.remove(root.id);
          offline.remove(root.id);
          notifyListeners();
        }
        for (final f in files.values.toList()) {
          if (whole && f.roots.contains(root.id) && !seen.contains(f.id)) {
            f.roots.remove(root.id);
            if (f.roots.isEmpty) await _remove(f);
          }
        }
        root.checked = DateTime.now().millisecondsSinceEpoch;
        await _save();
      }
    } finally {
      syncing = false;
      notifyListeners();
    }
    final next = _waiting.toList();
    _waiting.clear();
    for (final one in next) {
      got += await sync(api, only: one);
    }
    return got;
  }

  /// All files in a folder. One in it that went meanwhile is passed over and told ([lost]): the rest still comes, and what is here
  /// of it goes when the folder above lists it no more.
  Future<List<Node>> _walk(Api api, String folder, void Function() lost) async {
    final all = <Node>[];
    for (final n in await api.children(folder)) {
      if (!n.isDir) {
        all.add(n);
        continue;
      }
      try {
        all.addAll(await _walk(api, n.id, lost));
      } on ApiError catch (e) {
        if (e.status != 404 || e.code == 'http_error') rethrow;
        lost();
      }
    }
    return all;
  }

  bool _current(Node n) => files[n.id]?.rev == n.rev;

  Future<int> _bring(Api api, List<Node> found, String root, Set<String> seen, {required bool patient}) async {
    final coming = found.where((n) => !_current(n)).fold(0, (sum, n) => sum + n.size);
    var got = 0, done = 0;
    if (coming > 0) {
      progress[root] = 0;
      notifyListeners();
    }
    for (final n in found) {
      if (!kept(root)) break;
      final before = _current(n);
      got += await _reach(root, () => _fetch(api, n, root, seen, (sent) {
        if (coming == 0) return;
        final now = ((done + sent) / coming).clamp(0.0, 1.0);
        if (now - (progress[root] ?? -1) < .01) return; // not on every chunk
        progress[root] = now;
        notifyListeners();
      }), patient: patient);
      if (!before) done += n.size;
    }
    return got;
  }

  Future<int> _fetch(Api api, Node n, String root, Set<String> seen, void Function(int) sent) async {
    seen.add(n.id);
    final old = files[n.id];
    if (old != null && old.rev == n.rev && await pathOf(old).exists()) {
      files[n.id] = OfflineFile(old.id, old.name, old.rev, old.size, old.mime, old.at, {...old.roots, root},
        ofOthers: n.ofOthers || old.ofOthers, sharedBy: n.sharedBy ?? old.sharedBy, album: n.album ?? old.album, date: n.when.millisecondsSinceEpoch);
      return 0;
    }
    final at = '${n.id}-${safeName(n.name)}';
    final to = File('${_dir!.path}/$at');
    await api.download(n, to, progress: sent, cancelled: () => !kept(root) || paused.contains(root)); // the old copy stays until the new one is whole
    if (!kept(root)) {
      if (old == null) await to.delete();
      return 0;
    }
    if (old != null && old.at != at) await _remove(old);
    files[n.id] = OfflineFile(n.id, n.name, n.rev, n.size, n.mime, at, {...?old?.roots, root},
      ofOthers: n.ofOthers || (old?.ofOthers ?? false), sharedBy: n.sharedBy ?? old?.sharedBy, album: n.album ?? old?.album, date: n.when.millisecondsSinceEpoch);
    await _save();
    notifyListeners();
    return 1;
  }
}
