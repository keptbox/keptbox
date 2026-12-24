import 'dart:convert';
import 'dart:io';

import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'by_hand.dart';

// Lists of thousands (what was sent, what waits, what is in which album) in files of their own, not among the
// settings. Android writes all settings again for every one that changes, and hands all of them to the app each time
// they are read: with ten thousand photos in them, a backup rewrote and read half a megabyte several times a second,
// and the phone stood still now and then (the owner, 2026-12-22).

/// Where they are; tests put their own here.
Future<Directory> Function() listsPlace = getApplicationSupportDirectory;

Future<File?> _at(String name) async {
  try {
    return File('${(await listsPlace()).path}/$name');
  } on Exception {
    return null; // not on a phone
  }
}

/// All of it or none: never half a file, whenever the app ends.
Future<bool> _whole(File? f, String text, {bool flush = true}) async {
  if (f == null) return false;
  try {
    final next = File('${f.path}.next');
    await next.writeAsString(text, flush: flush);
    await next.rename(f.path);
    return true;
  } on FileSystemException {
    return false; // full: what was there before stands
  }
}

/// A set of ids. What is new is added at the end, so writing down a few costs the same however many there are.
class LongList {
  LongList(this.name, {required this.oldKey});
  final String name, oldKey; // [oldKey]: where it was among the settings, until 0.9.0

  Set<String>? _have; // as the file was when it was [_length] long
  var _length = -1;

  // A line counts only with its end: of a write that was cut off, "12" of "1234" would be another photo.
  static const _end = '\t';
  static String _lines(Iterable<String> ids) => [for (final id in ids) '$id$_end\n'].join();

  // [kept]: as this one left it will do, if it is as long still. For the run that writes it, which has the lock; whoever
  // only reads reads it anew, as another part of the app may have put another list of the same length there.
  Future<Set<String>?> _load(File? f, {bool kept = false}) async {
    try {
      if (f == null || !await f.exists()) return null;
      final length = await f.length();
      if (kept && _have != null && length == _length) return _have;
      final text = utf8.decode(await f.readAsBytes(), allowMalformed: true);
      _have = {for (final l in text.split('\n')) if (l.endsWith(_end)) l.substring(0, l.length - 1)};
      _length = length;
      return _have;
    } on FileSystemException {
      return null;
    }
  }

  Future<Set<String>> read() async {
    final f = await _at(name), there = await _load(f);
    final p = await SharedPreferences.getInstance();
    if (!p.containsKey(oldKey)) return {...?there};
    final all = {...?there, ...?p.getStringList(oldKey)};
    if (await _rewrite(f, all)) await p.remove(oldKey);
    return all;
  }

  Future<bool> _rewrite(File? f, Set<String> all) async {
    final ok = await _whole(f, _lines(all));
    _have = null;
    if (ok) await _load(f);
    return ok;
  }

  /// From now on it is [all].
  Future<void> write(Set<String> all) async {
    final f = await _at(name), there = await _load(f, kept: true);
    if (f == null) return;
    if (there == null || !all.containsAll(there)) {
      await _rewrite(f, all);
      return;
    }
    final added = all.difference(there);
    if (added.isEmpty) return;
    try {
      await f.writeAsString('\n${_lines(added)}', mode: FileMode.append);
      _have = {...there, ...added};
      _length = await f.length();
    } on FileSystemException {
      _have = null; // it is read again before the next
    }
  }

  Future<void> forget() async {
    _have = null;
    await _drop(name);
    await (await SharedPreferences.getInstance()).remove(oldKey);
  }
}

Future<void> _drop(String name) async {
  for (final n in [name, '$name.next']) {
    try {
      await (await _at(n))?.delete();
    } on FileSystemException {
      // Never written.
    }
  }
}

/// A map, written whole each time: not for after every photo.
class LongMap {
  LongMap(this.name);
  final String name;

  /// Null when it was never written, or cannot be read.
  Future<Map<String, dynamic>?> read() async {
    try {
      final f = await _at(name);
      return f == null || !await f.exists() ? null : jsonDecode(await f.readAsString()) as Map<String, dynamic>;
    } on Exception {
      return null;
    }
  }

  /// [flush]: also when the phone itself goes off the next moment. Not worth its time for what is soon out of date.
  Future<bool> write(Map<String, dynamic> all, {bool flush = true}) async => _whole(await _at(name), jsonEncode(all), flush: flush);
  Future<void> forget() => _drop(name);
}

/// The photos of this run that have not gone yet, for the marks on the phone's photos.
final cameraQueue = LongList('camera-queue', oldKey: 'camera-queue');

/// The files of the watched folders that went, with their size and time.
final folderSeen = LongMap('folder-seen.json');

/// Where the server keeps the beginning of each file on its way, to go on from there after the app was closed. Written
/// twice for every file, so not among the settings either. Only the run under way writes it.
final uploadsGoing = UploadsGoing();

class UploadsGoing {
  static const _name = 'uploads-going.json', _old = 'camera-upload-'; // among the settings until 0.9.0
  Map<String, String>? _all;
  Future<void>? _writing;

  Future<Map<String, String>> _load() async {
    if (_all case final all?) return all;
    final p = await SharedPreferences.getInstance();
    final all = (await LongMap(_name).read() ?? <String, dynamic>{}).cast<String, String>();
    final old = p.getKeys().where((k) => k.startsWith(_old)).toList();
    for (final k in old) {
      if (p.getString(k) case final at?) all[k.substring(_old.length)] = at;
    }
    if (old.isNotEmpty && await LongMap(_name).write(all)) {
      for (final k in old) {
        await p.remove(k);
      }
    }
    return _all ??= all;
  }

  /// Another part of the app may have had the run before this one.
  void anew() => _all = null;

  Future<String?> at(String key) async => (await _load())[key];

  Future<void> save(String key, String? at) async {
    final all = await _load();
    if (at == null ? all.remove(key) == null : all[key] == at) return;
    if (at != null) all[key] = at;
    final before = _writing;
    return _writing = () async {
      await before;
      await LongMap(_name).write(all, flush: false);
    }();
  }

  Future<void> forget() async {
    await _writing;
    _writing = null;
    _all = null;
    await _drop(_name);
  }
}

/// What the account that leaves had here.
Future<void> forgetLongLists() async {
  await cameraQueue.forget();
  await LongList('camera-sent', oldKey: 'camera-sent').forget();
  await folderSeen.forget();
  await uploadsGoing.forget();
  await ByHand.instance.forget();
}
