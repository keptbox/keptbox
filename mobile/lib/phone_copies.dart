import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'phone.dart' show onIOS, phoneFile;

typedef PhotoReceipt = ({String asset, int size});

/// Which files on the server are also on this phone (photos, videos, anything Android lists), so the viewer shows the phone's own copy, whole,
/// at once and without the network. Backups write down what they sent; anything else is looked up once
/// by name and size, and the answer, either way, is remembered.
class PhoneCopies {
  static PhoneCopies instance = PhoneCopies(); // tests put their own here

  /// Tests put their own here.
  Future<Directory> Function() place = getApplicationSupportDirectory;
  Future<String?> Function(String name, int size) find = (name, size) async {
    try {
      return await Folders.findPhoto(name, size);
    } catch (_) {
      return null; // not on a phone, or not allowed to read photos
    }
  };
  Future<File?> Function(String asset) open = (asset) async {
    try {
      if (onIOS) return await phoneFile(asset); // iOS gives no path to its own
      final path = await Folders.photoPath(asset);
      return path == null ? null : File(path);
    } catch (_) {
      return null;
    }
  };

  Map<String, String>? _known; // server file: phone asset
  final _missing = <String>{}; // looked for since the app started, and not there

  Future<File> get _file async => File('${(await place()).path}/phone-copies.json');

  // Written by the backup in the background too, which is another program to this one: what it added since is read, and
  // not written over with what was known here before. The length tells two writes within one second apart.
  (DateTime, int)? _knownAt;
  File? _kept;

  static (DateTime, int)? _stamp(File f) {
    final s = f.statSync(); // no wait: asked for each photo looked at
    return s.type == FileSystemEntityType.notFound ? null : (s.modified, s.size);
  }

  // Two that ask at once get one and the same: what one of them adds must not be lost in a second reading.
  Future<Map<String, String>>? _loading;
  Future<Map<String, String>> _load() => _loading ??= _loadNow().whenComplete(() => _loading = null);

  Future<Map<String, String>> _loadNow() async {
    if (_known case final k? when _kept == null) return k; // nowhere to keep it: not on a phone
    try {
      final f = _kept ??= await _file, at = _stamp(f); // where it is does not change: not asked of Android for each photo
      if (_known case final k? when at == _knownAt) return k; // null both: never written
      _known = at == null ? {} : (jsonDecode(await f.readAsString()) as Map).cast<String, String>();
      _knownAt = at;
    } catch (_) {
      _known ??= {};
    }
    return _known!;
  }

  Future<void>? _saving; // one at a time, the last with everything
  Future<void> _save() async {
    while (_saving != null) {
      await _saving;
    }
    await (_saving = _saveNow().whenComplete(() => _saving = null));
  }

  Future<void> _saveNow() async {
    try {
      final f = await _file, now = File('${f.path}.${identityHashCode(this)}.new');
      await now.writeAsString(jsonEncode(_known));
      now.renameSync(f.path); // whole or not at all: another program may be reading it
      _knownAt = _stamp(f);
    } catch (_) {
      // Only a shortcut: without it the phone is asked again.
    }
  }

  // The viewer cache also contains guesses. Only backup receipts may join two
  // tiles or identify the other copy in a delete. Append so a background run
  // need not rewrite the whole index and the foreground can read its work.
  Future<File> get _receipts async => File('${(await place()).path}/photo-receipts.jsonl');
  Future<void>? _writes;

  // Read as far as [_readTo]. While a backup goes the page of photos asks every few seconds, and only what was added
  // since is read: all of tens of thousands each time held the app up.
  final _read = <Object?>[];
  var _readTo = 0;
  Future<void>? _reading;

  Future<List<Object?>> _entries() async {
    while (_reading != null) {
      await _reading;
    }
    final done = Completer<void>();
    _reading = done.future;
    try {
      final f = await _receipts, length = await f.length();
      if (length < _readTo) {
        _read.clear(); // another account's, begun again
        _readTo = 0;
      }
      if (length > _readTo) {
        final read = BytesBuilder(copy: false);
        await f.openRead(_readTo, length).forEach(read.add);
        final bytes = read.takeBytes();
        final end = bytes.lastIndexOf(10) + 1; // a line being written is read once it is whole
        for (final line in utf8.decode(bytes.sublist(0, end), allowMalformed: true).split('\n')) {
          if (line.isEmpty) continue;
          try {
            _read.add(jsonDecode(line));
          } on FormatException {
            // An interrupted write.
          }
        }
        _readTo += end;
      }
      return _read;
    } finally {
      _reading = null;
      done.complete();
    }
  }

  Future<Map<String, PhotoReceipt>> receipts(Map<String, PhotoReceipt> recent, {bool keepTrashed = false}) async {
    await _writes;
    final out = {...recent};
    try {
      for (final entry in await _entries()) {
        switch (entry) {
          case [String node, String asset, int size]:
            out.remove(node);
            out[node] = (asset: asset, size: size);
          case [String node, String asset] when !out.containsKey(node):
            // Receipts from the first build of the merged timeline.
            out[node] = (asset: asset, size: -1);
          // Older builds wrote this when the server copy went out of sight.
          // Keep the upload record so a later restore can pair it again.
          case [String node] when !keepTrashed:
            out.remove(node);
        }
      }
    } on Exception {
      // No uploads yet.
    }
    return out;
  }

  /// Every photo of the phone the server has, and as which file. Two of the phone with the same bytes are one file there,
  /// and [receipts] knows the last of them only.
  Future<Map<String, String>> assets() async {
    await _writes;
    try {
      return {
        for (final entry in await _entries())
          if (entry case [String node, String asset, int _]) asset: node,
      };
    } on Exception {
      return {}; // no uploads yet
    }
  }

  /// Every photo that went, as long as it was, each time.
  Future<List<PhotoReceipt>> went() async {
    await _writes;
    try {
      return [
        for (final entry in await _entries())
          if (entry case [String _, String asset, int size]) (asset: asset, size: size),
      ];
    } on Exception {
      return const []; // no uploads yet
    }
  }

  /// The server files with a receipt that the server said are gone, and has not had back since.
  Future<Set<String>> gone() async {
    await _writes;
    final out = <String>{};
    try {
      for (final entry in await _entries()) {
        switch (entry) {
          case [String node]:
            out.add(node);
          case [String node, String _, ...]:
            out.remove(node);
        }
      }
    } on Exception {
      // No uploads yet.
    }
    return out;
  }

  Future<void> writeReceipts(Map<String, PhotoReceipt?> changes) async {
    if (changes.isEmpty) return;
    final previous = _writes;
    final next = _writes = () async {
      await previous;
      try {
        final lines = [
          for (final e in changes.entries)
            jsonEncode([e.key, if (e.value case final r?) ...[r.asset, r.size]]),
        ];
        await (await _receipts).writeAsString('\n${lines.join('\n')}\n', mode: FileMode.append);
      } on Exception {
        // The upload succeeded even if the shortcut could not be saved.
      }
    }();
    try {
      await next;
    } finally {
      if (identical(_writes, next)) _writes = null;
    }
  }

  /// Another account's, from now on.
  Future<void> forget() async {
    await _writes;
    try {
      await (await _receipts).delete();
    } on Exception {
      // No uploads yet.
    }
    _read.clear();
    _readTo = 0;
    _known = null;
    _missing.clear();
    try {
      await (await _file).delete();
    } catch (_) {
      // Never written, or not on a phone.
    }
  }

  /// The phone's own file of a server file, if it is known already: nothing is asked of Android.
  Future<String?> knownAsset(String id) async => (await _load())[id];

  /// The server files known to have a copy on the phone, without looking again.
  Future<Set<String>> knownIds() async => (await _load()).keys.toSet();

  /// A backup sent this phone photo as that server file.
  Future<void> note(String node, String asset) => noteAll({node: asset});

  /// Many found at once: written down in one go, not once each (K1765: thousands chosen).
  Future<void> noteAll(Map<String, String> found) async {
    if (found.isEmpty) return;
    final known = await _load();
    known.addAll(found);
    _missing.removeAll(found.keys);
    await _save();
  }

  /// The phone's own copy of this server file, if it is here and still the same size.
  Future<File?> fileOf(Node n) async {
    if (n.isDir || n.locked || _missing.contains(n.id)) return null;
    final known = await _load();
    var asset = known[n.id];
    if (asset != null) {
      final file = await open(asset);
      if (file != null && await file.length() == n.size) return file;
      known.remove(n.id); // gone, or changed since
      await _save();
    }
    asset = await find(n.name, n.size);
    final file = asset == null ? null : await open(asset);
    if (asset == null || file == null || await file.length() != n.size) {
      _missing.add(n.id);
      return null;
    }
    await noteAll({n.id: asset});
    return file;
  }
}
