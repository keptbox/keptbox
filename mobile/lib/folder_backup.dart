import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'names.dart';
import 'backup_log.dart';
import 'camera_backup.dart';
import 'data_limit.dart';
import 'long_lists.dart';
import 'pool.dart';
import 'shared_place.dart';
import 'vault.dart' show Dropper, Vault, chunkSize, sealDropped, sealForDrop, vaultFolder;
import 'share_in.dart' show noteError;
import 'waits.dart' show stopWord;

const backupsFolder = 'Backups';
const placesKey = 'folder-places', _foldersKey = 'camera-folders', _seenKey = 'camera-folder-seen';

/// A folder on the phone that is kept on the server, such as where Signal writes its backups.
class WatchedFolder {
  WatchedFolder(this.uri, this.name, {this.timing = const BackupTiming(), this.wifiOnly = true, this.lastRun, this.toVault = false, this.dest, this.keepVersions = serverKeeps, this.paused = false, this.hidden = false, this.skip = const [], this.chargerOnly = false, this.unfinished = false, this.goesOn = false, this.overAt, this.from});
  final String uri, name;

  /// Its last run stopped before it was through (Stop, no Wi-Fi, the server): "all backed up" would be a lie
  /// until one goes to the end (K1702). Its [lastRun] is the last that did.
  final bool unfinished;

  /// And it was not the person who stopped it: the app was closed, or the connection went. It goes on at the
  /// next chance, not at its next time.
  final bool goesOn;

  /// When its last run left files that would have gone over the limit on mobile data (K7207). Those wait for
  /// Wi-Fi: without it the folder is looked at again at its usual pace from here, not at every check.
  final DateTime? overAt;

  /// Goes only while the phone charges: at its time without a charger it waits, and goes when one comes.
  final bool chargerOnly;

  /// Where it goes: a folder path from the root of My files, or of the vault. Folders added before
  /// this could be chosen went to `Backups/name`, and keep going there.
  final String? dest;
  String get place => dest ?? '$backupsFolder/$name';
  final BackupTiming timing;
  final bool wifiOnly; // big backups wait for home
  final bool toVault; // sealed into the vault, which can only happen while it is open
  final DateTime? lastRun;

  /// How many older copies of a replaced file stay on the server. By default it decides by itself.
  static const serverKeeps = -1;
  final int keepVersions;

  /// Stopped by the person: it stays in the list, and nothing goes until it is turned on again.
  final bool paused;

  /// Whether files and folders whose name starts with a dot go too. Mostly what apps keep for themselves.
  final bool hidden;

  /// Endings of names that stay on the phone, without the dot, in small letters.
  final List<String> skip;

  /// What was last changed before this day stays on the phone, as with the photos ([MediaRules.from]). Null: everything goes.
  final DateTime? from;

  /// Whether this file goes. One that went before ([before]) and changed goes again whatever its date, and so does one the
  /// phone has no date of.
  bool goes(FolderEntry e, {required bool before}) => wants(e.path) && (from == null || before || e.mtime <= 0 || e.mtime >= from!.millisecondsSinceEpoch);

  /// Whether a file of this name goes.
  bool wants(String path) {
    final parts = path.split('/');
    if (!hidden && parts.any((p) => p.startsWith('.'))) return false;
    final name = parts.last.toLowerCase(), dot = name.lastIndexOf('.');
    return dot <= 0 || !skip.contains(name.substring(dot + 1));
  }

  /// What people type: ".tmp, LOG part" becomes tmp, log, part.
  static List<String> endings(String typed) => {
        for (final w in typed.toLowerCase().split(RegExp(r'[\s,;]+')))
          if (w.replaceAll('.', '').isNotEmpty) w.replaceAll(RegExp(r'^\*?\.+'), ''),
      }.toList();

  bool due(DateTime now, {bool wifi = true}) => !paused && (overAt != null && !wifi ? timing.due(now, overAt) : goesOn || timing.due(now, lastRun));

  /// Due, and allowed now: one that waits for a charger is not, without one.
  bool dueNow(DateTime now, {required bool charging, bool wifi = true}) => due(now, wifi: wifi) && (!chargerOnly || charging);
  WatchedFolder copyWith({BackupTiming? timing, bool? wifiOnly, DateTime? lastRun, bool? toVault, String? dest, int? keepVersions, bool? paused, bool? hidden, List<String>? skip, bool? chargerOnly, bool? unfinished, bool? goesOn, DateTime? Function()? overAt, DateTime? Function()? from}) =>
      WatchedFolder(uri, name, toVault: toVault ?? this.toVault, timing: timing ?? this.timing, wifiOnly: wifiOnly ?? this.wifiOnly, lastRun: lastRun ?? this.lastRun, dest: dest ?? this.dest, keepVersions: keepVersions ?? this.keepVersions, paused: paused ?? this.paused, hidden: hidden ?? this.hidden, skip: skip ?? this.skip, chargerOnly: chargerOnly ?? this.chargerOnly, unfinished: unfinished ?? this.unfinished, goesOn: goesOn ?? this.goesOn, overAt: overAt == null ? this.overAt : overAt(), from: from == null ? this.from : from());

  Map<String, dynamic> toJson() => {'uri': uri, 'name': name, 'timing': timing.toJson(), 'wifi': wifiOnly, 'vault': toVault, 'last': lastRun?.millisecondsSinceEpoch, if (dest != null) 'dest': dest, if (keepVersions != serverKeeps) 'versions': keepVersions, if (paused) 'paused': true, if (hidden) 'hidden': true, if (skip.isNotEmpty) 'skip': skip, if (chargerOnly) 'charger': true, if (unfinished) 'cut': true, if (goesOn) 'on': true, if (overAt != null) 'over': overAt!.millisecondsSinceEpoch, if (from != null) 'from': from!.millisecondsSinceEpoch};
  factory WatchedFolder.fromJson(Map<String, dynamic> j) => WatchedFolder(
        j['uri'],
        j['name'],
        timing: j['timing'] == null ? const BackupTiming() : BackupTiming.fromJson(j['timing']),
        wifiOnly: j['wifi'] ?? true,
        toVault: j['vault'] ?? false,
        lastRun: j['last'] == null ? null : DateTime.fromMillisecondsSinceEpoch(j['last']),
        dest: j['dest'],
        keepVersions: j['versions'] ?? serverKeeps,
        paused: j['paused'] ?? false,
        hidden: j['hidden'] ?? false,
        skip: ((j['skip'] as List?) ?? const []).cast<String>(),
        chargerOnly: j['charger'] ?? false,
        unfinished: j['cut'] ?? false,
        goesOn: j['on'] ?? false,
        overAt: j['over'] == null ? null : DateTime.fromMillisecondsSinceEpoch(j['over']),
        from: j['from'] == null ? null : DateTime.fromMillisecondsSinceEpoch(j['from']),
      );
}

/// What the rest of the phone gives folder backup; separate so it can be tested.
abstract class FolderPhone {
  Future<bool> onWifi();
  /// [counted] hears how many were seen so far while it lists; [stop] may end it, with a [ListingStopped].
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop});
  Future<UploadData> open(WatchedFolder f, FolderEntry e);

  /// What was sent, as a stamp for each file. A file whose stamp changed goes again.
  Future<Map<String, String>> seen();
  Future<void> saveSeen(Map<String, String> seen);

  /// The id of each folder things were sent to, by its path: to tell one that was deleted from one that was moved.
  Future<Map<String, String>> placeIds();
  Future<void> savePlaceIds(Map<String, String> ids);
  Future<String?> upload(String key);
  Future<void> saveUpload(String key, String? location);
}

/// Seals what is new or changed in the folders kept in the vault, into Backups in the vault. The key
/// is only there while the vault is open, so this runs then, never in the background. Answers with
/// how many went. A file that changed replaces its older copy, once the new one is in. One over the limit
/// on mobile data ([data]) is left for another time.
Future<int> runVaultFolders(Vault vault, FolderPhone phone, List<WatchedFolder> folders, {MobileData? data, void Function(String name)? onFile, bool Function()? stop}) async {
  final mine = folders.where((f) => f.toVault && !f.paused).toList();
  if (mine.isEmpty) return 0;
  final seen = await phone.seen();
  var sent = 0;
  for (final f in mine) {
    if (f.wifiOnly && !await phone.onWifi()) continue;
    final List<FolderEntry> listed;
    try {
      listed = await phone.list(f, stop: stop);
    } on ListingStopped {
      return sent;
    }
    for (final e in listed) {
      final key = 'vault|${f.uri}|${e.path}';
      if (!f.goes(e, before: seen.containsKey(key))) continue;
      if (stop?.call() ?? false) return sent;
      if (seen[key] == _stamp(e)) continue;
      final parts = e.path.split('/'), name = parts.removeLast();
      final where = [...f.place.split('/'), ...parts].where((p) => p.isNotEmpty).join('/');
      if (!await phone.onWifi() && (f.wifiOnly || !(data?.fits(e.size) ?? true))) continue;
      onFile?.call(name);
      final net = FileNetwork(phone.onWifi, onData: !f.wifiOnly, data: data);
      try {
        await vault.keep(await phone.open(f, e), name: name, folder: where, mtime: e.mtime, net: net);
      } on NeedsWifi {
        continue;
      } finally {
        net.end();
      }
      seen[key] = _stamp(e);
      await phone.saveSeen(seen);
      sent++;
    }
  }
  return sent;
}

// Written after a file's path, among those sent, when it went with a number in its name.
const _numbered = '\n#';

/// Two files whose names are one on the server: "note." goes with a dot that only looks the same, and "note．" may be there
/// too. The one took the other's place. The one whose own name it is keeps it, and the other gets a number, for good
/// ([before]: it had one already). Path: the name there, for those with a number only.
Map<String, String> _apart(List<FolderEntry> listed, bool Function(String path) before) {
  String full(String path) => path.split('/').map(serverName).join('/');
  final there = <String, List<String>>{};
  for (final e in listed) {
    (there[full(e.path)] ??= []).add(e.path);
  }
  final out = <String, String>{};
  for (final MapEntry(key: to, value: paths) in there.entries) {
    if (paths.length == 1 && (paths.single == to || !before(paths.single))) continue;
    paths.sort();
    final keeps = paths.contains(to) ? to : paths.where((p) => !before(p)).firstOrNull;
    var n = 2;
    for (final path in paths) {
      if (path == keeps) continue;
      final cut = to.lastIndexOf('/') + 1, name = to.substring(cut), dot = name.lastIndexOf('.');
      String numbered() => dot > 0 ? '${name.substring(0, dot)} ($n)${name.substring(dot)}' : '$name ($n)';
      while (there.containsKey('${to.substring(0, cut)}${numbered()}')) {
        n++;
      }
      out[path] = numbered();
      n++;
    }
  }
  return out;
}

Future<String> _sum(WatchedFolder f, FolderEntry e) => Folders.sha256(f.uri, e.id);

String _stamp(FolderEntry e) => '${e.size}:${e.mtime}';

/// Whether this file went to the server as it is now, by what the backup wrote down ([RealFolders.seen]).
bool sentAlready(Map<String, String> seen, WatchedFolder f, FolderEntry e) => seen['${f.uri}|${e.path}'] == _stamp(e);

/// Where a phone keeps the key it drops into a locked vault with, by account.
String dropperKey(String rootId) => 'vault-dropper-$rootId';

/// Sends what is new or changed in the folders kept in the vault while the vault is locked: sealed with
/// a key of its own, named so that only the vault can read it and only this phone can have made it
/// (docs/adr/0029). When the vault next opens it takes them in. [temp] holds the file, unsealed for as
/// long as this takes, as when an open vault backs up.
Future<BackupResult> runDroppedFolders(Api api, FolderPhone phone, String rootId, Dropper dropper, List<WatchedFolder> folders, Directory temp,
    {MobileData? data, void Function(BackupProgress)? onProgress, void Function(String name, int size, String? id, String? node, [String? vault])? onSent, void Function(String name)? onFailed, bool Function()? stop}) async {
  final res = BackupResult(), now = BackupProgress()..looking = false;
  final mine = folders.where((f) => f.toVault && !f.paused).toList();
  if (mine.isEmpty) return res;
  final wifi = await phone.onWifi(), seen = await phone.seen();
  final todo = <(WatchedFolder, FolderEntry)>[];
  for (final f in mine) {
    if (f.wifiOnly && !wifi) {
      res.waiting++;
      continue;
    }
    try {
      for (final e in await phone.list(f, stop: stop)) {
        final was = seen['vault|${f.uri}|${e.path}'];
        if (f.goes(e, before: was != null) && was != _stamp(e)) todo.add((f, e));
      }
    } on ListingStopped {
      return res..stopped = 'paused';
    } on PlatformException {
      res.failed++;
      onFailed?.call(f.name);
    }
  }
  now.total = todo.length;
  onProgress?.call(now);
  if (todo.isEmpty) return res;
  await temp.create(recursive: true);
  final home = await api.mkdir(rootId, vaultFolder, existOk: true);
  for (final (f, e) in todo) {
    if (stop?.call() ?? false) return res..stopped = 'paused';
    final onWifi = await phone.onWifi();
    if (f.wifiOnly && !onWifi) return res..stopped = 'wifi';
    void tooMuch() {
      res
        ..over += 1
        ..overIn.add(f.uri);
      now.done += 1;
    }

    if (!onWifi && !(data?.fits(e.size) ?? true)) {
      tooMuch();
      continue;
    }
    final net = FileNetwork(phone.onWifi, onData: !f.wifiOnly, data: data);
    final parts = e.path.split('/'), name = parts.removeLast();
    final where = [...f.place.split('/'), ...parts].where((p) => p.isNotEmpty).join('/');
    final place = await temp.createTemp('drop');
    // Sealed for the vault: its name is said nowhere outside it, not in the notification, the list of
    // what was sent or the log; only how many went (review F6, the owner's choice).
    now.name = '';
    onProgress?.call(now);
    try {
      final plain = File('${place.path}/plain'), sealed = File('${place.path}/sealed');
      final opened = await phone.open(f, e);
      try {
        final sink = plain.openWrite();
        final total = await opened.length();
        for (var at = 0; at < total; at += chunkSize) {
          sink.add(await opened.read(at, total - at < chunkSize ? total - at : chunkSize));
        }
        await sink.close();
      } finally {
        await opened.close();
      }
      final made = await sealForDrop(plain, sealed);
      await plain.delete(); // no longer needed: nothing unsealed waits for the network
      final node = await api.upload(sealed, home.id, name: '${made.fileId.replaceAll(RegExp(r'[^A-Za-z0-9]'), '')}.kbv', onConflict: 'rename', before: net.before, progress: (sent, _) => net.sent(sent));
      final meta = await sealDropped(dropper, {'file_id': made.fileId, 'name': name, 'type': '', 'size': e.size, 'mtime': e.mtime, if (where.isNotEmpty) 'folder': where, 'file_key': base64.encode(made.key)});
      made.key.fillRange(0, made.key.length, 0);
      // Without this the file is there but has no name: worth a few tries.
      for (var tries = 1;; tries++) {
        try {
          await api.setVaultItem(node, meta);
          break;
        } on ApiError {
          if (tries == 4) rethrow;
          await api.wait(Duration(seconds: tries));
        }
      }
      seen['vault|${f.uri}|${e.path}'] = _stamp(e);
      await phone.saveSeen(seen);
      res.sent++;
      now
        ..sent = res.sent
        ..done += 1;
      onProgress?.call(now);
      onSent?.call('', e.size, null, null, where); // sealed: only the vault opens it, in this folder
    } on ApiError catch (err) {
      await noteError('vault drop: ${err.status} ${err.code} ${err.message}');
      if (hopeless(err)) return res..stopped = stopWord(err)..offline = err.status == 0 || err.status == 503;
      res.failed++;
      onFailed?.call('');
    } on PlatformException catch (err) {
      await noteError('vault drop: ${err.code}');
      res.failed++;
      onFailed?.call('');
    } on FileSystemException catch (err) {
      await noteError('vault drop: ${err.osError?.errorCode ?? ''} ${err.message}');
      res.failed++;
      onFailed?.call('');
    } on NeedsWifi catch (err) {
      if (err.why == 'wifi') return res..stopped = 'wifi';
      tooMuch();
    } finally {
      net.end();
      await place.delete(recursive: true);
    }
  }
  if (res.over > 0) res.stopped = 'data';
  return res;
}

/// Sends what is new or changed in the folders to where each goes ([WatchedFolder.place]), a few
/// files at a time ([width]).
///
/// It only ever adds: what is deleted on the phone stays on the server. A file that changed
/// replaces the one there, whose old content stays in its version history. A folder that
/// cannot be read any more (the permission was taken away, or the card is out) is skipped.
/// When the folder it goes to was deleted on the server, everything goes again.
/// A file that would go over the limit on mobile data ([data]) is left, and smaller ones still go. [sum]: what is in one,
/// for a file the server may have already.
Future<BackupResult> runFolderBackup(Api api, FolderPhone phone, String rootId, List<WatchedFolder> folders,
    {MobileData? data, Future<String> Function(WatchedFolder f, FolderEntry e) sum = _sum, int width = 1, void Function(BackupProgress)? onProgress, void Function(String name, int size, String? id, String node)? onSent, void Function(String name)? onFailed, bool Function()? stop, bool Function(String key)? skip}) async {
  final res = BackupResult(), now = BackupProgress()..inFolders = true; // never "looking for new photos" here (K1702)
  onProgress?.call(now);
  final plain = folders.where((f) => !f.toVault && !f.paused).toList(); // those in the vault go when it is open
  if (plain.isEmpty) return res;
  final wifi = await phone.onWifi();
  final allowed = plain.where((f) => wifi || !f.wifiOnly).toList();
  res.waiting = plain.length - allowed.length;
  if (allowed.isEmpty) return res..stopped = 'wifi';
  final seen = await phone.seen();
  final ids = await phone.placeIds();
  var dropped = false;
  for (final f in allowed) {
    if (SharedPlace.of(f.place) case final shared? when await shareEnded(api, shared)) {
      res.ended.add(shared.label);
      res.endedIn.add(f.uri);
      continue;
    }
    final prefix = '${f.uri}|';
    if (!seen.keys.any((k) => k.startsWith(prefix))) continue;
    final found = await findPlace(api, rootId, f.place, ids[f.place]);
    found.id == null ? ids.remove(f.place) : ids[f.place] = found.id!;
    if (found.gone) {
      seen.removeWhere((k, _) => k.startsWith(prefix));
      dropped = true;
    }
  }
  allowed.removeWhere((f) => res.endedIn.contains(f.uri));
  await phone.savePlaceIds(ids);
  if (dropped) await phone.saveSeen(seen);
  final todo = <(WatchedFolder, FolderEntry)>[], named = <String, String>{}; // key: the name it has there, if not its own
  // Said as it goes (K1701): which folder, how many files looked at, of about how many (those sent before:
  // nothing to go by for a folder never backed up), and how many are new. Thousands of files take minutes.
  now
    ..inFolders = true
    ..steps = allowed.length;
  for (final f in allowed) {
    if (stop?.call() ?? false) return res..stopped = 'paused'; // heard between folders too (K1601)
    final prefix = '${f.uri}|';
    now
      ..where = f.name
      ..step += 1
      ..checked = 0
      ..expected = seen.keys.where((k) => k.startsWith(prefix)).length;
    onProgress?.call(now);
    final watch = Stopwatch()..start();
    try {
      final listed = await phone.list(f, counted: (n) {
        now.checked = n;
        onProgress?.call(now);
      }, stop: stop);
      final apart = _apart(listed, (path) => seen.containsKey('$prefix$path$_numbered'));
      for (final e in listed) {
        final name = apart[e.path], key = '$prefix${e.path}${name == null ? '' : _numbered}', was = seen[key];
        if (name != null) named[key] = name;
        if (f.goes(e, before: was != null) && was != _stamp(e)) todo.add((f, e));
      }
      now
        ..checked = listed.length
        ..found = todo.length;
      onProgress?.call(now);
      // How long a phone takes to list a folder is the first thing to know when a backup seems stuck (K1702).
      await BackupLog.add('listed ${f.name}: ${listed.length} files in ${(watch.elapsedMilliseconds / 1000).toStringAsFixed(1)} s, ${todo.length} new so far');
    } on ListingStopped {
      return res..stopped = 'paused'; // in the middle of a big folder (K1701)
    } on PlatformException {
      res.failed++;
      onFailed?.call(f.name);
    }
  }
  if (stop?.call() ?? false) return res..stopped = 'paused';
  now
    ..looking = false
    ..total = todo.length
    ..bytesTotal = todo.fold(0, (a, x) => a + x.$2.size); // how much is to go, known from the listing (K1702)
  onProgress?.call(now);
  if (todo.isEmpty) return res;

  // Each folder and its listing once, also when several files ask at the same moment.
  final dirs = <String, Future<String>>{}; // path on the server: its id
  final there = <String, Future<Map<String, Node?>>>{}; // folder id: what is in it; null: sent just now
  Future<String> dir(String path) => dirs[path] ??= () async {
        final cut = path.lastIndexOf('/');
        if (cut < 0) {
          if (SharedPlace.of(path) case final shared?) return shared.id;
        }
        final parent = cut < 0 ? rootId : await dir(path.substring(0, cut));
        final id = (await api.mkdir(parent, path.substring(cut + 1), existOk: true)).id;
        if (allowed.any((f) => f.place == path)) {
          ids[path] = id;
          await phone.savePlaceIds(ids);
        }
        return id;
      }();

  final going = <String, int>{};
  var finished = 0, unsaved = 0;
  final written = Stopwatch()..start();
  String? fatal;
  void tell(String name) {
    now
      ..name = name
      ..bytes = finished + going.values.fold(0, (a, b) => a + b);
    onProgress?.call(now);
  }

  Future<void> failed(String name, String note, [int size = 0]) async {
    await noteError(note);
    res.failed++;
    onFailed?.call(name);
    now
      ..failed = res.failed
      ..done += 1
      ..bytesDone += size;
  }

  // The same name and length on a server that is new to this phone, as after a reinstall. With the same date, which went up
  // with it, it is this file; else what is in both says it. It was taken for sent, and the newer one never went.
  Future<bool> same(WatchedFolder f, FolderEntry e, Node? n) async {
    if (n == null || n.size != e.size) return false;
    if (n.mtime == e.mtime) return true;
    final String mine;
    try {
      mine = await sum(f, e);
    } on Exception {
      return false; // it goes, and what is there stays among its versions
    }
    try {
      return const {'same', 'edited'}.contains((await api.compareFiles([(id: n.id, sha256: mine, size: e.size)], known: true)).single);
    } on ApiError catch (err) {
      if (err.status != 404 && err.status != 405) rethrow;
    }
    return (await api.verifyContents([(sha256: mine, size: e.size)], known: true)).isNotEmpty; // a server from before that question
  }

  Future<void> one((WatchedFolder, FolderEntry) item) async {
    final (f, e) = item;
    final wifi = await phone.onWifi();
    if (f.wifiOnly && !wifi) {
      fatal ??= 'wifi';
      return;
    }
    void tooMuch() {
      res
        ..over += 1
        ..overIn.add(f.uri);
      now
        ..done += 1
        ..bytesDone += e.size;
    }

    if (!wifi && (data?.full ?? false)) return tooMuch();
    // As the server will have them: a name it would refuse goes as one that looks the same (K1703).
    final parts = [for (final p in e.path.split('/')) serverName(p)], plain = parts.removeLast(), own = '${f.uri}|${e.path}';
    final key = named.containsKey('$own$_numbered') ? '$own$_numbered' : own, name = named[key] ?? plain, uploadKey = '${f.uri}|${e.path}@${_stamp(e)}';
    now.where = f.name;
    tell(name);
    try {
      final target = await dir([...f.place.split('/'), ...parts].where((p) => p.isNotEmpty).join('/'));
      final inside = await (there[target] ??= api.children(target).then((list) => {for (final n in list) if (!n.isDir) n.name: n}));
      // After a reinstall the phone remembers nothing, and the server decides.
      if (seen.containsKey(key) || !await same(f, e, inside[name])) {
        final kept = await phone.upload(uploadKey);
        // One that cannot fit is not opened either; the upload itself asks again, before each part.
        if (!wifi && kept == null && !(data?.fits(e.size) ?? true)) return tooMuch();
        final opened = await phone.open(f, e);
        final net = FileNetwork(phone.onWifi, onData: !f.wifiOnly, data: data);
        going[uploadKey] = 0;
        final live = now.files[uploadKey] = LiveFile(uploadKey, name, e.size);
        final String node;
        try {
          node = await api.uploadData(opened, target, name: name, onConflict: 'replace', mtime: e.mtime, resume: kept, started: (at) => phone.saveUpload(uploadKey, at), before: net.before,
              cancelled: () => (skip?.call(uploadKey) ?? false) || (stop?.call() ?? false), keep: () => stop?.call() ?? false, progress: (sent, _) {
            net.sent(sent);
            going[uploadKey] = live.sent = sent;
            tell(name);
          });
        } finally {
          net.end();
          going.remove(uploadKey);
          now.files.remove(uploadKey);
        }
        await phone.saveUpload(uploadKey, null);
        if (f.keepVersions != WatchedFolder.serverKeeps) {
          try {
            await api.trimVersions(node, f.keepVersions);
          } on ApiError catch (err) {
            await noteError('folder backup: trim ${e.path}: ${err.status} ${err.code}'); // what arrived arrived; the next replace tries again
          }
        }
        inside[name] = null;
        finished += e.size;
        res.sent++;
        now.sent = res.sent;
        onSent?.call(name, e.size, null, node);
      }
    } on ApiError catch (err) {
      if (hopeless(err)) {
        await noteError('folder backup: ${e.path}: ${err.status} ${err.code} ${err.message}');
        fatal ??= stopWord(err);
        res.offline = res.offline || err.status == 0 || err.status == 503;
        return;
      }
      return failed(name, 'folder backup: ${e.path}: ${err.status} ${err.code} ${err.message}', e.size);
    } on PlatformException catch (err) {
      return failed(name, 'folder backup: ${e.path}: $err', e.size);
    } on FileSystemException catch (err) {
      return failed(name, 'folder backup: ${e.path}: $err', e.size);
    } on NeedsWifi catch (err) {
      if (err.why == 'data') return tooMuch();
      fatal ??= 'wifi';
      return;
    } on Cancelled {
      return; // skipped by the person: it goes on the next run
    }
    seen[key] = _stamp(e);
    now
      ..done += 1
      ..bytesDone += e.size; // sent, or there already
    tell(name);
    // All of it is written each time: with thousands of small files not after every few. What a sudden end loses here
    // is found on the server by name and size.
    if (++unsaved >= 25 && written.elapsedMilliseconds >= 5000) {
      unsaved = 0;
      written.reset();
      await phone.saveSeen(seen);
    }
  }

  try {
    await eachAtOnce(todo, width, one, stop: () => (stop?.call() ?? false) || fatal != null);
  } finally {
    if (unsaved > 0) await phone.saveSeen(seen);
  }
  if (stop?.call() ?? false) return res..stopped = 'paused'..offline = false;
  if (fatal != null) return res..stopped = fatal;
  if (res.over > 0) res.stopped = 'data';
  return res;
}

class _Entry implements UploadData {
  _Entry(this.opened);
  final OpenedEntry opened;
  @override
  Future<int> length() async => opened.size;
  @override
  Future<List<int>> read(int offset, int count) => Folders.read(opened.key, offset, count);
  @override
  Future<void> close() => Folders.close(opened.key);
}

class RealFolders implements FolderPhone {
  RealFolders(this._onWifi);
  final Future<bool> Function() _onWifi;

  @override
  Future<bool> onWifi() => _onWifi();

  @override
  Future<List<FolderEntry>> list(WatchedFolder f, {void Function(int seen)? counted, bool Function()? stop}) => Folders.list(f.uri, counted: counted, stop: stop);

  @override
  Future<UploadData> open(WatchedFolder f, FolderEntry e) async => _Entry(await Folders.open(f.uri, e.id));

  Future<SharedPreferences> get _prefs async {
    final p = await SharedPreferences.getInstance();
    await p.reload(); // the app and the background task are separate worlds
    return p;
  }

  @override
  Future<Map<String, String>> seen() async {
    final p = await _prefs, old = p.getString(_seenKey);
    if (old == null) return (await folderSeen.read() ?? <String, dynamic>{}).cast<String, String>();
    final all = (jsonDecode(old) as Map).cast<String, String>(); // among the settings until 0.9.0
    if (await folderSeen.write(all)) await p.remove(_seenKey);
    return all;
  }

  @override
  Future<void> saveSeen(Map<String, String> seen) async {
    if (!await folderSeen.write(seen)) await (await _prefs).setString(_seenKey, jsonEncode(seen));
  }

  @override
  Future<Map<String, String>> placeIds() async => (jsonDecode((await _prefs).getString(placesKey) ?? '{}') as Map).cast<String, String>();

  @override
  Future<void> savePlaceIds(Map<String, String> ids) async => (await _prefs).setString(placesKey, jsonEncode(ids));

  @override
  Future<String?> upload(String key) => uploadsGoing.at(key);

  @override
  Future<void> saveUpload(String key, String? location) => uploadsGoing.save(key, location);
}

Future<List<WatchedFolder>> watchedFolders() async {
  final p = await SharedPreferences.getInstance();
  await p.reload();
  return [for (final s in p.getStringList(_foldersKey) ?? <String>[]) WatchedFolder.fromJson(jsonDecode(s))];
}

Future<void> _saveFolders(List<WatchedFolder> list) async => (await SharedPreferences.getInstance()).setStringList(_foldersKey, [for (final f in list) jsonEncode(f)]);

/// Adds a folder the person picked. Two of the same name get a number: each has its own place.
Future<List<WatchedFolder>> addFolder(PickedFolder picked) async {
  final list = await watchedFolders();
  if (list.any((f) => f.uri == picked.uri)) return list;
  var name = picked.name;
  for (var i = 2; list.any((f) => f.name == name); i++) {
    name = '${picked.name} ($i)';
  }
  // Into My files, under its own name; nothing excluded until the person says (the owner, 2026-11-12).
  await _saveFolders([...list, WatchedFolder(picked.uri, name, dest: name, hidden: true)]);
  return watchedFolders();
}

/// Saves a change to one folder. It works from what is stored now: the background task writes too.
Future<List<WatchedFolder>> updateFolder(WatchedFolder f) async {
  await _saveFolders([for (final x in await watchedFolders()) x.uri == f.uri ? f : x]);
  return watchedFolders();
}

/// "Only while charging", set for every folder at once from the Backup page. From what is stored now.
Future<List<WatchedFolder>> chargerForAll(bool only) async {
  await _saveFolders([for (final x in await watchedFolders()) x.copyWith(chargerOnly: only)]);
  return watchedFolders();
}

/// Where a folder is on the phone, as people say it: Download/Signal. Null when its address does not tell.
String? phonePlace(String uri) {
  final tree = RegExp(r'/tree/([^/]+)').firstMatch(uri)?.group(1);
  if (tree == null) return null;
  final String id;
  try {
    id = Uri.decodeComponent(tree);
  } on ArgumentError {
    return null;
  }
  final colon = id.indexOf(':');
  if (colon < 0 || colon == id.length - 1) return null;
  // primary is the phone's own storage; raw (from Downloads) gives a path on the disk.
  final path = id.substring(colon + 1).replaceFirst(RegExp(r'^/storage/emulated/0/'), '');
  return path.startsWith('/') || RegExp(r'^[a-z]*:?\d+$').hasMatch(path) ? null : path;
}

/// Remembers when folders were gone through, for their schedules.
Future<void> foldersRan(Iterable<WatchedFolder> done, DateTime at) async {
  final uris = {for (final f in done) f.uri};
  await _saveFolders([for (final x in await watchedFolders()) uris.contains(x.uri) ? x.copyWith(lastRun: at, unfinished: false, goesOn: false, overAt: () => null) : x]);
}

/// A run begins to go through these: until it says how it ended, they are not through, and go on by themselves.
Future<void> foldersOpen(Iterable<WatchedFolder> begun) => foldersCut(begun, goOn: true);

/// Those whose run stopped before it was through (K1702): they say so until one goes to the end. [goOn]: and
/// they go on by themselves, see [WatchedFolder.goesOn]; [overAt], with Wi-Fi, see [WatchedFolder.overAt].
Future<void> foldersCut(Iterable<WatchedFolder> cut, {bool goOn = false, DateTime? overAt}) async {
  final uris = {for (final f in cut) f.uri};
  if (uris.isEmpty) return;
  await _saveFolders([for (final x in await watchedFolders()) uris.contains(x.uri) ? x.copyWith(unfinished: true, goesOn: goOn, overAt: () => overAt) : x]);
}

/// The limit on mobile data is another now: what waited for Wi-Fi because of it goes at the next check.
Future<void> foldersFitAgain() async => _saveFolders([for (final x in await watchedFolders()) x.copyWith(overAt: () => null)]);

/// The person stopped a run that did not answer: what was under way waits for its time.
Future<void> foldersStopped() async => foldersCut((await watchedFolders()).where((f) => f.goesOn));

/// Stops watching. What was sent stays on the server.
Future<List<WatchedFolder>> removeFolder(WatchedFolder f) async {
  await _saveFolders((await watchedFolders()).where((x) => x.uri != f.uri).toList());
  try {
    await Folders.forget(f.uri);
  } on PlatformException {
    // It was gone already.
  }
  return watchedFolders();
}
