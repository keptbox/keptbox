import 'dart:async';
import 'dart:io';

import 'long_lists.dart';

/// A file the person chose to upload, from the phone's storage or the copy the picker made of it.
class HandFile {
  HandFile(this.path, this.parent, this.name, {this.size = 0, this.mtime = 0, this.replace = false, this.removeAfter = false, this.at, this.again = false, this.album, this.node, this.gallery});

  /// Null when it is not there.
  static Future<HandFile?> of(File file, String parent, String name, {bool replace = false, bool removeAfter = false, String? album, Future<String?>? gallery}) async {
    final s = await file.stat();
    if (s.type != FileSystemEntityType.file) return null;
    return HandFile(file.path, parent, name, size: s.size, mtime: s.modified.millisecondsSinceEpoch, replace: replace, removeAfter: removeAfter, album: album, gallery: gallery);
  }

  factory HandFile._read(Map<String, dynamic> j) =>
      HandFile(j['path'], j['parent'], j['name'], size: j['size'], mtime: j['mtime'], replace: j['replace'] == true, removeAfter: j['remove'] == true, at: j['at'], again: true, album: j['album'], node: j['node']);

  final String path, parent, name;
  final int size, mtime;
  final bool replace, removeAfter;
  String? at; // where the server keeps what it has of it
  final String? album; // the album on the server it is for, once it has arrived
  String? node; // what it is there, once it has: only the album is missing then
  final Future<String?>? gallery; // the phone's gallery is getting it as well: which it is there, null when it did not
  bool again; // read back after the app had ended: it may have arrived just before that

  String get key => '$parent $path';
  Map<String, dynamic> _json() => {'path': path, 'parent': parent, 'name': name, 'size': size, 'mtime': mtime, if (replace) 'replace': true, if (removeAfter) 'remove': true, if (album != null) 'album': album, if (node != null) 'node': node, 'at': ?at};

  /// Still the file that was chosen: one that has changed must not be joined to the beginning of the other.
  Future<bool> stands() async {
    final now = await File(path).stat();
    return now.type == FileSystemEntityType.file && now.size == size && now.modified.millisecondsSinceEpoch == mtime;
  }
}

/// What the person sent by hand and has not arrived, written down so that it goes on after the app has ended: swiped
/// away, or ended by the phone (ADR 0067; the owner, 2026-12-22). What ends in order, or is cancelled, is taken off.
class ByHand {
  static ByHand instance = ByHand();

  static const _photosName = 'by-hand-photos.json', _filesName = 'by-hand-files.json', _sharedName = 'by-hand-shared.json', _albumsName = 'by-hand-albums.json', _soonName = 'by-hand-soon.json';

  /// As long as the server keeps the beginning of an upload.
  static const _kept = Duration(days: 7);

  // Photos of the phone: the app and Android's background task both send these, so the file is read each time.
  Future<void>? _photosTurn;

  Future<Map<String, String>> _photos() async => (await LongMap(_photosName).read() ?? const <String, dynamic>{}).cast<String, String>();

  Future<void> _changePhotos(void Function(Map<String, String>) change) {
    final before = _photosTurn;
    return _photosTurn = () async {
      await before;
      final all = {...await _photos()};
      change(all);
      await LongMap(_photosName).write(all);
    }();
  }

  Future<List<({String asset, String album})>> photos() async {
    await _photosTurn;
    return [for (final MapEntry(:key, :value) in (await _photos()).entries) (asset: key, album: value)];
  }

  Future<void> addPhotos(Iterable<({String asset, String album})> photos) => _changePhotos((all) => all.addAll({for (final p in photos) p.asset: p.album}));
  Future<void> dropPhotos(Set<String> assets) => _changePhotos((all) => all.removeWhere((asset, _) => assets.contains(asset)));

  // Photos of the phone chosen for albums on the server, by album: they go in once the server has them, whoever sends
  // them (the owner, 2026-12-23). One photo may wait for several.
  Future<void>? _albumsTurn;

  static Future<Map<String, Set<String>>> _readAlbums() async =>
      {for (final MapEntry(:key, :value) in (await LongMap(_albumsName).read() ?? const <String, dynamic>{}).entries) key: {...(value as List).cast<String>()}};

  Future<Map<String, Set<String>>> forAlbums() async {
    await _albumsTurn;
    return _readAlbums();
  }

  Future<void> _changeAlbum(String album, void Function(Set<String>) change) {
    final before = _albumsTurn;
    return _albumsTurn = () async {
      await before;
      final all = await _readAlbums();
      change(all[album] ??= {});
      all.removeWhere((_, assets) => assets.isEmpty);
      await LongMap(_albumsName).write({for (final MapEntry(:key, :value) in all.entries) key: value.toList()});
    }();
  }

  Future<void> addForAlbum(Iterable<String> assets, String album) => _changeAlbum(album, (all) => all.addAll(assets));
  Future<void> dropForAlbum(Iterable<String> assets, String album) => _changeAlbum(album, (all) => all.removeAll(assets.toList()));

  // Files: only the app itself sends these.
  late final _files = _Kept(_filesName), _shared = _Kept(_sharedName), _soon = _Kept(_soonName);

  Future<List<HandFile>> files() async => [for (final j in (await _files.all()).values) HandFile._read((j as Map).cast())];

  /// How long they are, for the backup, which may run beside the app and has only the list to go by: read each time.
  Future<Set<int>> lengths() async => {
        for (final j in [...?_files.known?.values, ...?(await LongMap(_filesName).read())?.values]) (j as Map)['size'] as int,
        for (final j in [...?(await LongMap(_soonName).read())?.values])
          if (DateTime.now().difference(DateTime.fromMillisecondsSinceEpoch((j as Map)['when'])).abs() < const Duration(hours: 1)) j['size'] as int,
      };

  /// [work] ends with this file on its way, or without; from now until then it counts among [lengths].
  Future<T> soon<T>(File file, Future<T> Function() work) async {
    final size = await file.length();
    await _soon.change((all) => all[file.path] = {'size': size, 'when': DateTime.now().millisecondsSinceEpoch});
    try {
      return await work();
    } finally {
      await _soon.change((all) => all.remove(file.path));
    }
  }

  Future<void> noteFiles(Iterable<HandFile> files) => _files.change((all) => all.addAll({for (final f in files) f.key: f._json()}));
  Future<void> dropFiles(Iterable<HandFile> files) => _files.change((all) {
        for (final f in files) {
          all.remove(f.key);
        }
      });

  /// What another app shared can be read only until the app ends. Shared again, the same file goes on from there.
  Future<String?> sharedAt(String key) async {
    final was = (await _shared.all())[key];
    return was is Map && DateTime.now().difference(DateTime.fromMillisecondsSinceEpoch(was['when'])).abs() < _kept ? was['at'] : null;
  }

  Future<void> noteShared(String key, String? at) => _shared.change((all) {
        final now = DateTime.now().millisecondsSinceEpoch;
        all.removeWhere((k, was) => k == key || now - (was['when'] as int) > _kept.inMilliseconds);
        if (at != null) all[key] = {'at': at, 'when': now};
      });

  /// Signed out: none of it is the next person's.
  Future<void> forget() async {
    await _photosTurn;
    _photosTurn = null;
    await LongMap(_photosName).forget();
    await _albumsTurn;
    _albumsTurn = null;
    await LongMap(_albumsName).forget();
    await _files.forget();
    await _shared.forget();
    await _soon.forget();
  }
}

/// A map in memory, with its file following: changes that come while it is written go with the next write, together.
class _Kept {
  _Kept(this.name);
  final String name;
  Map<String, dynamic>? _all;
  Map<String, dynamic>? get known => _all;
  Future<void>? _writing, _next;

  Future<Map<String, dynamic>> all() async {
    final read = _all == null ? await LongMap(name).read() ?? <String, dynamic>{} : null;
    return _all ??= read!;
  }

  Future<void> forget() async {
    await _writing;
    _all = _writing = null;
    await LongMap(name).forget();
  }

  Future<void> change(void Function(Map<String, dynamic>) change) async {
    change(await all());
    await (_next ??= _writing = _write(_writing));
  }

  Future<void> _write(Future<void>? before) async {
    await before;
    await null; // what changes in the same breath goes along
    _next = null;
    if (_all case final all?) await LongMap(name).write(all, flush: false);
  }
}
