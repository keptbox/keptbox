import 'dart:convert';
import 'dart:io';

import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';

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
      final path = await Folders.photoPath(asset);
      return path == null ? null : File(path);
    } catch (_) {
      return null;
    }
  };

  Map<String, String>? _known; // server file: phone asset
  final _missing = <String>{}; // looked for since the app started, and not there

  Future<File> get _file async => File('${(await place()).path}/phone-copies.json');

  Future<Map<String, String>> _load() async {
    if (_known case final k?) return k;
    try {
      final f = await _file;
      _known = await f.exists() ? (jsonDecode(await f.readAsString()) as Map).cast<String, String>() : {};
    } catch (_) {
      _known = {};
    }
    return _known!;
  }

  Future<void> _save() async {
    try {
      await (await _file).writeAsString(jsonEncode(_known));
    } catch (_) {
      // Only a shortcut: without it the phone is asked again.
    }
  }

  /// Another account's, from now on.
  Future<void> forget() async {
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
  Future<void> note(String node, String asset) async {
    final known = await _load();
    if (known[node] == asset) return;
    known[node] = asset;
    _missing.remove(node);
    await _save();
  }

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
    if (n.isDir || _missing.contains(n.id)) return null;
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
    await note(n.id, asset);
    return file;
  }
}
