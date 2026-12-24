import 'dart:async';
import 'dart:io';

import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'transfers.dart';

/// What the app keeps of the server's on the phone, and how much it may (K1403, on the Clean-up page by the
/// owner's choice): the small pictures of the lists, the viewer's larger previews, and copies of files opened
/// or sent. All of it can come again from the server. What is kept offline lives elsewhere (the app's support
/// folder) and is never counted here nor let go.
class CacheLimit {
  CacheLimit._();
  static final instance = CacheLimit._();

  /// The limits on offer, in MB, as the owner asked (K1706, 2026-12-22): 1 GB unless chosen otherwise, and none at all.
  static const unlimited = 0;
  static const choices = [1024, 5 * 1024, 16 * 1024, unlimited];
  static const _key = 'cache-limit-mb';

  /// Where the caches are; the temporary folder by default, a test's folder in tests.
  Future<Directory> Function() place = getTemporaryDirectory;

  /// One that was on offer before (250 MB to 2 GB, and 32 GB) counts as the nearest of them.
  Future<int> limitMb() async {
    final chosen = (await SharedPreferences.getInstance()).getInt(_key);
    if (chosen == 32 * 1024) return 16 * 1024;
    return chosen != null && choices.contains(chosen) ? chosen : choices.first;
  }

  Future<void> setLimitMb(int mb) async {
    await (await SharedPreferences.getInstance()).setInt(_key, mb);
    await enforce();
  }

  // The kinds, in the order they go when over the limit: copies of opened files first (the largest, the
  // least looked at again), then previews, then the small pictures the lists need most.
  Future<List<(String, List<Directory>)>> _kinds() async {
    final p = (await place()).path;
    return [
      ('copies', _copies(p)),
      ('previews', [Directory('$p/keptbox-views'), Directory('$p/libCachedImageData')]),
      ('pictures', [Directory('$p/keptbox-thumbs')]),
    ];
  }

  List<Directory> _copies(String path) => [
    Directory('$path/files'),
    Directory('$path/share_plus'),
    Directory('$path/share-out'),
  ];

  /// An explicit clear can remove handed-off copies. It skips shares still being prepared.
  Future<void> clearCopies() async {
    final [files, legacy, shares] = _copies((await place()).path);
    for (final dir in [files, legacy]) {
      if (await dir.exists()) await dir.delete(recursive: true);
    }
    if (!await shares.exists()) return;
    await for (final entry in shares.list(followLinks: false)) {
      if (!Transfers.instance.shareInUse(entry.path) && entry.existsSync()) entry.deleteSync(recursive: true);
    }
  }

  Future<List<File>> _files(List<Directory> dirs) async {
    final out = <File>[];
    for (final d in dirs) {
      if (!await d.exists()) continue;
      await for (final e in d.list(recursive: true, followLinks: false)) {
        if (e is File) out.add(e);
      }
    }
    return out;
  }

  /// Bytes by kind: copies, previews, pictures.
  Future<Map<String, int>> sizes() async {
    final out = <String, int>{};
    for (final (kind, dirs) in await _kinds()) {
      var n = 0;
      for (final f in await _files(dirs)) {
        try {
          n += await f.length();
        } on FileSystemException {
          // gone meanwhile
        }
      }
      out[kind] = n;
    }
    return out;
  }

  /// Down to the limit: the oldest of each kind first, the kinds in their order. A picture let go comes
  /// again from the server when it is next wanted.
  Future<void> enforce({int? bytes}) async {
    try {
      final mb = bytes == null ? await limitMb() : null;
      if (mb == unlimited) return; // no limit: nothing goes by itself, Clear still empties it
      final limit = bytes ?? mb! * 1024 * 1024;
      var total = (await sizes()).values.fold(0, (a, b) => a + b);
      if (total <= limit) return;
      final shareRoot = '${(await place()).path}/share-out/';
      for (final (_, dirs) in await _kinds()) {
        final files = <(File, DateTime, int)>[];
        for (final f in await _files(dirs)) {
          try {
            final s = await f.stat();
            files.add((f, s.modified, s.size));
          } on FileSystemException {
            // gone meanwhile
          }
        }
        files.sort((a, b) => a.$2.compareTo(b.$2));
        for (final (f, _, size) in files) {
          if (total <= limit) return;
          try {
            if (f.path.startsWith(shareRoot)) {
              final directory = shareRoot + f.path.substring(shareRoot.length).split('/').first;
              final handedAt = Transfers.shareHandedAt(directory);
              if (Transfers.instance.shareInUse(directory) ||
                  (handedAt != null && DateTime.now().difference(handedAt) <= Transfers.shareRetention)) {
                continue;
              }
              if (!f.existsSync()) continue;
              f.deleteSync();
            } else {
              await f.delete();
            }
            total -= size;
          } on FileSystemException {
            // in use: the next one
          }
        }
      }
    } on Exception {
      // Not on a phone, or the folder not there: nothing to do.
    }
  }
}
