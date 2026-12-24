import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'native_cipher.dart' show nativeSha256;
import 'phone.dart' show onIOS;
import 'share_in.dart' show platform;

/// A photo or a video of the locked folder that lies on this phone, in the app's own storage where no other app and no
/// gallery sees it (ADR 0064). Until it is backed up it is nowhere else.
class LockedCopy extends Node {
  LockedCopy(this.dir, this.key, this._j, int size)
      : super('$prefix$key', _j['name'] as String, false, size, _j['mime'] as String?, 0, _j['mtime'] as int, durationMs: _j['duration'] as int?) {
    locked = true;
  }

  static const prefix = 'phone-locked:';
  final String dir, key;
  final Map<String, dynamic> _j;

  File get file => File('$dir/$key.${_endOf(name)}');
  File get _picture => File('$dir/$key.thumb');
  File get _note => File('$dir/$key.json');

  /// A small picture of it, as the gallery had it. Null when there was none.
  late final File? picture = _picture.existsSync() ? _picture : null;

  String get sha256 => _j['sha256'];

  /// The gallery's file it came from, where that lay, and the folder in KeptBox it goes back to when it is taken out there.
  String get asset => _j['asset'];
  String? get path => _j['path'];
  String get dest => _j['dest'];
  bool get video => _j['video'] == true;

  /// What the gallery said of it, as the sheet of details shows it.
  Map<String, dynamic> get details => Map<String, dynamic>.from(_j['details'] as Map? ?? const {});

  /// Asked to be backed up, for which root folder of which server, and where its upload got to.
  bool get wanted => wantedFor != null;
  String? get wantedFor => _j['wanted'];
  String? get place => _j['place'];

  /// The file it is in KeptBox, once that holds the same bytes.
  String? get node => _j['node'];

  /// It was in both and is being taken out or deleted: with KeptBox's gone, this one is of no more use.
  bool get leaving => _j['leaving'] == true;
}

/// Only letters and digits: a name of a file on the phone is made with it.
String _endOf(String name) {
  final end = name.contains('.') ? name.split('.').last.toLowerCase() : '';
  return RegExp(r'^[a-z0-9]{1,5}$').hasMatch(end) && !const {'json', 'part', 'thumb', 'new'}.contains(end) ? end : 'bin';
}

/// What of the locked folder is on this phone. Each has its file, a picture and a note beside it, in a folder of the
/// account's own: with one note broken the others are still there, and signing out loses none of them.
class LockedPhone extends ChangeNotifier {
  static LockedPhone instance = LockedPhone();

  /// The app's own storage; tests put their own here.
  Future<Directory> Function() place = getApplicationSupportDirectory;

  /// Keeps a folder out of the backups of an iPhone, which can be read on a computer without the phone's lock. Android
  /// is told so for the whole app.
  Future<void> Function(String path) keepOutOfBackup = (path) async {
    if (onIOS) await platform.invokeMethod('keepOutOfBackup', path);
  };

  final _known = <String, Future<List<LockedCopy>>>{};

  Future<Directory> get _all async => Directory('${(await place()).path}/locked-files');
  Future<Directory> _dirOf(String account) async => Directory('${(await _all).path}/${base64Url.encode(utf8.encode(account)).replaceAll('=', '')}');

  /// All of that account, in no order.
  Future<List<LockedCopy>> of(String account) async {
    final reading = _known[account] ??= _read(account);
    try {
      return [...await reading];
    } on Object {
      if (identical(_known[account], reading)) _known.remove(account)?.ignore(); // not now: read again when asked again
      rethrow;
    }
  }

  /// How many are on this phone and nowhere else, of all accounts but this one. Throws when it cannot say.
  Future<int> aloneElsewhere(String account) async {
    final all = await _all, own = (await _dirOf(account)).path;
    if (!await all.exists()) return 0;
    var n = 0;
    await for (final d in all.list()) {
      if (d is! Directory || d.path == own) continue;
      final whose = utf8.decode(base64Url.decode(base64Url.normalize(d.uri.pathSegments.lastWhere((s) => s.isNotEmpty))));
      n += (await of(whose)).where((c) => c.node == null).length;
    }
    return n;
  }

  Future<List<LockedCopy>> _read(String account) async {
    final dir = await _dirOf(account), out = <LockedCopy>[];
    if (!await dir.exists()) return out;
    final files = {await for (final f in dir.list()) if (f is File) f.uri.pathSegments.last: f};
    await _finish(dir, files);
    for (final name in files.keys) {
      final dot = name.lastIndexOf('.'), key = name.substring(0, dot < 0 ? name.length : dot), end = name.substring(dot + 1);
      if (const {'json', 'thumb', 'part', 'new'}.contains(end)) continue;
      final size = await files[name]!.length();
      LockedCopy? c;
      try {
        c = LockedCopy(dir.path, key, jsonDecode(await files['$key.json']!.readAsString()), size);
        if (c.file.uri.pathSegments.last != name) c = null;
      } on Object {
        // Its note is gone or broken: the file is what counts, and is shown under the name it has here.
      }
      c ??= LockedCopy(dir.path, key, {
        'name': name,
        'mime': _mimeOf(end),
        'mtime': (await files[name]!.lastModified()).millisecondsSinceEpoch,
        'sha256': await nativeSha256(files[name]!),
        'asset': '',
        'dest': 'Camera',
        'video': _mimeOf(end).startsWith('video/'),
      }, size);
      out.add(c);
    }
    // Cut off before it was whole: the gallery still has it.
    final kept = {for (final c in out) c.key};
    for (final e in files.entries) {
      if (!kept.contains(e.key.split('.').first)) await _away(e.value);
    }
    return out;
  }

  // With the power gone the last names may not have reached the disk, though what is in the files has. By then the gallery
  // may have none any more: one that is all that its note says is given its name, and is no leftover.
  static Future<void> _finish(Directory dir, Map<String, File> files) async {
    for (final name in [...files.keys]) {
      if (!name.endsWith('.part')) continue;
      final key = name.substring(0, name.length - 5), part = files[name]!;
      for (final note in ['$key.json', '$key.new']) {
        try {
          final c = LockedCopy(dir.path, key, jsonDecode(await files[note]!.readAsString()), await part.length());
          if (await nativeSha256(part) != c.sha256) continue;
          if (note.endsWith('.new')) files['$key.json'] = await files.remove(note)!.rename(c._note.path);
          files.remove(name);
          files[c.file.uri.pathSegments.last] = await part.rename(c.file.path);
          break;
        } on Object {
          // None, or half of one: it was cut off before it was whole.
        }
      }
    }
  }

  static String _mimeOf(String end) => switch (end) {
        'mp4' || 'm4v' => 'video/mp4',
        'mov' => 'video/quicktime',
        'webm' => 'video/webm',
        'mkv' => 'video/x-matroska',
        '3gp' => 'video/3gpp',
        'png' || 'gif' || 'webp' || 'bmp' || 'heic' || 'avif' => 'image/$end',
        _ => 'image/jpeg',
      };

  static Future<void> _away(File f) async {
    try {
      await f.delete();
    } on FileSystemException {
      // Not there.
    }
  }

  /// Whether that mark of a gallery file ([LockedCopy.id]) still is a file here. For any isolate: it looks on the disk.
  Future<bool> holds(String id, {int? size}) async {
    if (!id.startsWith(LockedCopy.prefix)) return false;
    final key = id.substring(LockedCopy.prefix.length), all = await _all;
    if (!await all.exists()) return false;
    await for (final d in all.list()) {
      if (d is! Directory) continue;
      await for (final f in d.list()) {
        final name = f.uri.pathSegments.last;
        if (f is! File || !name.startsWith('$key.') || const {'json', 'thumb', 'part', 'new'}.contains(name.split('.').last)) continue;
        return size == null || await f.length() == size;
      }
    }
    return false;
  }

  /// Copies [from] into the app's own storage, on the disk and whole before it is said to be there. What is written
  /// down of it is the sum of the copy as it lies on the disk: whoever deletes the original compares it with that.
  Future<LockedCopy> put(
    String account,
    File from, {
    required String name,
    required String mime,
    required int mtime,
    required String asset,
    required String dest,
    required bool video,
    String? path,
    int? durationMs,
    Uint8List? picture,
    Map<String, dynamic> details = const {},
    void Function(int done)? progress,
    bool Function()? stop,
  }) async {
    await of(account); // what an earlier run left is cleared before anything new is written
    final dir = await _dirOf(account);
    await dir.create(recursive: true);
    await keepOutOfBackup((await _all).path); // before anything is in it
    final key = [for (var i = 0; i < 8; i++) Random.secure().nextInt(256).toRadixString(16).padLeft(2, '0')].join();
    final part = File('${dir.path}/$key.part'), thumb = File('${dir.path}/$key.thumb');
    LockedCopy? made;
    try {
      final size = await _copy(from, part, progress, stop);
      if (size != await from.length()) throw const FileSystemException('it changed meanwhile');
      if (picture != null) await thumb.writeAsBytes(picture, flush: true);
      made = LockedCopy(dir.path, key, {
        'name': name,
        'mime': mime,
        'mtime': mtime,
        'sha256': await nativeSha256(part),
        'asset': asset,
        'path': ?path,
        'dest': dest,
        'video': video,
        'duration': ?durationMs,
        if (details.isNotEmpty) 'details': details,
      }, size);
      if (stop?.call() ?? false) throw const Cancelled();
      await _write(made);
      await part.rename(made.file.path); // from here on it is there
      await _settle(made.file);
      (await _known[account]!).add(made);
    } on Object {
      for (final f in [part, thumb, if (made != null) ...[made._note, made.file]]) {
        await _away(f);
      }
      rethrow;
    }
    notifyListeners();
    return made;
  }

  static const _piece = 4 << 20;

  static Future<int> _copy(File from, File to, void Function(int done)? progress, bool Function()? stop) async {
    final a = await from.open(), piece = Uint8List(_piece);
    try {
      final b = await to.open(mode: FileMode.writeOnly);
      try {
        var done = 0;
        for (int n; (n = await a.readInto(piece)) > 0;) {
          if (stop?.call() ?? false) throw const Cancelled();
          await b.writeFrom(piece, 0, n);
          done += n;
          progress?.call(done);
        }
        await b.flush(); // on the disk, not on its way there
        return done;
      } finally {
        await b.close();
      }
    } finally {
      await a.close();
    }
  }

  // The new name of a file is on the disk too once the file is written out again.
  static Future<void> _settle(File f) async {
    final open = await f.open(mode: FileMode.append);
    try {
      await open.flush();
    } finally {
      await open.close();
    }
  }

  // One after the other: signing out while the last of a photo arrives writes it down from two sides, and the second of
  // two at once found its file renamed already (2026-12-22). Each writes what is known when its turn comes.
  static final _writing = <String, Future<void>>{};

  static Future<void> _write(LockedCopy c, {bool there = false}) async {
    final at = c._note.path, before = _writing[at];
    final mine = _writing[at] = () async {
      try {
        await before;
      } on Object {
        // Whoever asked for that one hears of it.
      }
      if (there && !await c.file.exists()) return;
      final next = File('${c.dir}/${c.key}.new');
      await next.writeAsString(jsonEncode(c._j), flush: true);
      await next.rename(at);
    }();
    try {
      await mine;
    } finally {
      if (identical(_writing[at], mine)) _writing.remove(at)?.ignore();
    }
  }

  /// Written down before it is said. One that is gone from here meanwhile stays gone.
  Future<void> note(LockedCopy c, {(String?,)? wanted, bool? leaving, (String?,)? place, (String?,)? node}) async {
    if (wanted != null) c._j['wanted'] = wanted.$1;
    if (leaving != null) c._j['leaving'] = leaving;
    if (place != null) c._j['place'] = place.$1;
    if (node != null) c._j['node'] = node.$1;
    await _write(c, there: true);
    if (wanted != null || node != null) notifyListeners();
  }

  /// For good.
  Future<void> remove(LockedCopy c) async {
    if (await c.file.exists()) await c.file.delete(); // first: without it the rest is nothing, and is cleared
    for (final all in [..._known.values]) {
      (await all).removeWhere((x) => x.id == c.id);
    }
    await _away(c._note);
    await _away(c._picture);
    notifyListeners();
  }
}
