import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'network_wait.dart';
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
  OfflineRoot(this.id, this.name, this.isDir, {this.auto = true, this.checked});
  factory OfflineRoot.fromJson(Map<String, dynamic> j) => OfflineRoot(j['id'], j['name'], j['dir'] ?? false, auto: j['auto'] ?? true, checked: j['checked']);
  final String id, name;
  final bool isDir;
  bool auto;
  int? checked; // when it was last brought up to date
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'dir': isDir, 'auto': auto, if (checked != null) 'checked': checked};
}

class OfflineFile {
  OfflineFile(this.id, this.name, this.rev, this.size, this.mime, this.at, this.roots);
  factory OfflineFile.fromJson(Map<String, dynamic> j) => OfflineFile(j['id'], j['name'], j['rev'], j['size'], j['mime'], j['at'], {...(j['roots'] as List).cast<String>()});
  final String id, name, at; // at: its name in the folder of kept files
  final int rev, size;
  final String? mime;
  final Set<String> roots; // what it is kept for: a file can be in two kept folders
  Map<String, dynamic> toJson() => {'id': id, 'name': name, 'rev': rev, 'size': size, 'mime': mime, 'at': at, 'roots': roots.toList()};
}

/// What is kept on this phone to use without a connection. Private to the app, unlike what is saved
/// to Downloads, and kept up to date: a file that changed on the server comes again, and one that left
/// a kept folder goes. A kept file that is gone from the server stays until the person drops it.
class Offline extends ChangeNotifier {
  static final instance = Offline();

  Directory? _dir;
  final roots = <OfflineRoot>[];
  final files = <String, OfflineFile>{};
  final _saved = <String>{}; // name and size of what was saved to Downloads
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
  bool isKept(Node n) => kept(n.id) || keptWith(n).isNotEmpty;

  /// Whether a file is on the phone, kept or saved.
  bool onPhone(Node n) => !n.isDir && (files[n.id]?.rev == n.rev || _saved.contains(savedKey(n.name, n.size))) || kept(n.id);

  static String savedKey(String name, int size) => '$name|$size';

  void noteSaved(Iterable<String> keys) {
    _saved
      ..clear()
      ..addAll(keys);
    notifyListeners();
  }

  /// The kept copy of this very revision, if there is one.
  File? fileOf(Node n) {
    final f = files[n.id];
    return f == null || f.rev != n.rev ? null : pathOf(f);
  }

  File pathOf(OfflineFile f) => File('${_dir!.path}/${f.at}');

  int get bytes => files.values.fold(0, (sum, f) => sum + f.size);

  List<OfflineFile> filesOf(String root) => [
        for (final f in files.values)
          if (f.roots.contains(root)) f,
      ]..sort((a, b) => a.name.toLowerCase().compareTo(b.name.toLowerCase()));

  Future<void> keep(Api api, Node n) async {
    if (!kept(n.id)) roots.add(OfflineRoot(n.id, n.name, n.isDir));
    await _save();
    notifyListeners();
    await sync(api, only: n.id);
  }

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
    final d = _dir;
    if (d != null && await d.exists()) {
      await d.delete(recursive: true);
      await d.create(recursive: true);
    }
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
        try {
          final found = await _reach(root.id, () async => root.isDir ? await _walk(api, root.id) : [await api.node(root.id)], patient: only != null);
          got += await _bring(api, found, root.id, seen, patient: only != null);
        } on ApiError {
          continue;
        } on FileSystemException {
          continue;
        } on Cancelled {
          continue; // no longer kept: dropped while it came
        } finally {
          progress.remove(root.id);
          paused.remove(root.id);
          offline.remove(root.id);
          notifyListeners();
        }
        for (final f in files.values.toList()) {
          if (f.roots.contains(root.id) && !seen.contains(f.id)) {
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

  Future<List<Node>> _walk(Api api, String folder) async => [
        for (final n in await api.children(folder))
          if (n.isDir) ...await _walk(api, n.id) else n,
      ];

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
      old.roots.add(root);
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
    files[n.id] = OfflineFile(n.id, n.name, n.rev, n.size, n.mime, at, {...?old?.roots, root});
    await _save();
    notifyListeners();
    return 1;
  }
}
