import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

import 'api.dart';
import 'folder_backup.dart';
import 'shared_place.dart';

/// What the phone does for a folder whose files leave it once they are safe; separate so it can be tested.
abstract class ClearingPhone {
  Future<bool> canDelete(WatchedFolder f);

  /// What is in the file now. Null if it cannot be read.
  Future<String?> sum(WatchedFolder f, FolderEntry e);

  /// Deletes it if it is still as long and as old as when it was listed. False: it changed, or the phone said no.
  Future<bool> deleteAs(WatchedFolder f, FolderEntry e);
}

class RealClearing implements ClearingPhone {
  const RealClearing();
  @override
  Future<bool> canDelete(WatchedFolder f) => Folders.canDelete(f.uri);
  @override
  Future<String?> sum(WatchedFolder f, FolderEntry e) async {
    try {
      return await Folders.sha256(f.uri, e.id);
    } on PlatformException {
      return null;
    }
  }

  @override
  Future<bool> deleteAs(WatchedFolder f, FolderEntry e) => Folders.deleteAs(f.uri, e);
}

/// Removes from the phone what this folder sent long enough ago (ADR 0110). A file goes only if the server has just read
/// its own at that very place and it holds what the phone has just read, and the phone's is still as it was.
///
/// It is forgotten among those sent before it goes: cut off in between it is only looked for once more, whereas
/// one remembered would let the next file of its name take the place of the only copy.
Future<({int files, int bytes})> clearSent(Api api, FolderPhone phone, ClearingPhone clearing, String rootId, WatchedFolder f, {DateTime? now, bool Function()? stop, Future<void> Function(int files, int bytes)? gone, int batchFiles = 60, int batchBytes = 1 << 30}) async {
  var files = 0, bytes = 0;
  if (!f.clears || !await clearing.canDelete(f)) return (files: 0, bytes: 0);
  final seen = await phone.seen(), at = now ?? DateTime.now();
  final List<FolderEntry> listed;
  try {
    listed = await phone.list(f, stop: stop);
  } on ListingStopped {
    return (files: 0, bytes: 0);
  }
  final due = [for (final s in sentFiles(f, listed, seen)) if (f.ripe(s.file, s.at, at)) s];
  final inside = <String, Future<List<Node>>>{}, dirs = <String, Future<String?>>{'': Future.value(SharedPlace.of(f.place) == null ? rootId : null)};
  Future<List<Node>> list(String id) => inside[id] ??= api.children(id);
  // Only looked for, never made: a folder that is not there holds no copy.
  Future<String?> dir(String path) => dirs[path] ??= () async {
        final cut = path.lastIndexOf('/'), parent = await dir(cut < 0 ? '' : path.substring(0, cut));
        return parent == null ? null : (await list(parent)).where((n) => n.isDir && n.name == path.substring(cut + 1)).firstOrNull?.id;
      }();

  for (var i = 0; i < due.length;) {
    final asked = <({String id, String sha256, int size})>[], batch = <({FolderEntry file, String key, List<String> dirs, String name, int? at})>[];
    for (var size = 0; i < due.length && batch.length < batchFiles && size < batchBytes; i++) {
      if (stop?.call() ?? false) return (files: files, bytes: bytes);
      final s = due[i], place = await dir([...f.place.split('/'), ...s.dirs].where((p) => p.isNotEmpty).join('/'));
      final there = place == null ? null : (await list(place)).where((n) => !n.isDir && n.name == s.name).firstOrNull;
      if (there == null || there.size != s.file.size) continue;
      final sum = await clearing.sum(f, s.file);
      if (sum == null) continue;
      asked.add((id: there.id, sha256: sum, size: s.file.size));
      batch.add(s);
      size += s.file.size;
    }
    if (batch.isEmpty) continue;
    final said = await api.compareFiles(asked);
    if (said.length != asked.length) break;
    final same = [for (final (n, s) in batch.indexed) if (said[n] == 'same') s];
    if (same.isEmpty) continue;
    for (final s in same) {
      forgetSent(seen, s.key);
    }
    await phone.saveSeen(seen);
    final wasFiles = files, wasBytes = bytes;
    for (final s in same) {
      if (stop?.call() ?? false) break;
      try {
        if (!await clearing.deleteAs(f, s.file)) continue;
      } on PlatformException {
        continue;
      }
      files++;
      bytes += s.file.size;
    }
    if (files > wasFiles) await gone?.call(files - wasFiles, bytes - wasBytes); // batch by batch: a run can end at any moment
  }
  return (files: files, bytes: bytes);
}
