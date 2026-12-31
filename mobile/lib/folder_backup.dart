import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart' show mapEquals;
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
import 'vault.dart' show Dropper, Vault, VaultError, chunkSize, sealDropped, sealForDrop, vaultFolder;
import 'share_in.dart' show noteError;
import 'waits.dart' show stopWord;

const backupsFolder = 'Backups';
const placesKey = 'folder-places', _foldersKey = 'camera-folders', _seenKey = 'camera-folder-seen';

/// Why a file stays on the phone: it went already (and may be gone from the vault again), or the folder says so.
enum Stays { sent, gone, folder, hidden, type, word, size, date }

/// A folder on the phone that is kept on the server, such as where Signal writes its backups.
class WatchedFolder {
  WatchedFolder(this.uri, this.name, {this.timing = const BackupTiming(), this.wifiOnly = true, this.lastRun, this.toVault = false, this.dest, this.keepVersions = serverKeeps, this.paused = false, this.hidden = false, this.skip = const [], this.chargerOnly = false, this.unfinished = false, this.goesOn = false, this.overAt, this.from, this.without = const [], this.words = const [], this.least, this.most, this.more = const [], this.fresh = false, this.heldUntil, this.clearAfter, bool cleared = false, this.forOpen = false, this.clearedFiles = 0, this.clearedBytes = 0}) : cleared = cleared || clearAfter != null;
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

  /// Sub-folders that stay on the phone with all below them, by their path in this one: `Telegram/Video`. A new one goes.
  final List<String> without;

  /// Files with one of these in their name stay on the phone. In small letters.
  final List<String> words;

  /// Files smaller, or larger, than this many bytes stay on the phone.
  final int? least, most;

  /// Its other times, after [timing]: it is due at each of them.
  final List<BackupTiming> more;
  List<BackupTiming> get timings => [timing, ...more];

  /// What was written down as sent is not believed until a run went to its end: each file is looked for on the server. In the
  /// vault by the id it has there ([_wentOf]), as nothing else can be asked of it.
  final bool fresh;

  /// Just added, and the person is still choosing what goes: it waits until its page is left ([lettingChoose] at most, should
  /// the app be closed on it). What was asked for by hand goes all the same, and once a run began nothing holds it any more.
  final DateTime? heldUntil;
  static const lettingChoose = Duration(minutes: 15);
  bool held(DateTime now) => heldUntil != null && heldUntil!.isAfter(now) && heldUntil!.difference(now) <= lettingChoose; // a clock set back holds nothing for long

  /// After this many days what was sent goes from the phone, once the server has the very same (folder_clear.dart). Null: never.
  final int? clearAfter;

  /// Files of it left the phone, or may have: what the server has can be the only copy. So a file that is new here never
  /// takes the place of another there, whatever its name: a recorder begins again at "Recording 1". True for good.
  final bool cleared;
  final int clearedFiles, clearedBytes; // so far

  /// Not for the vault, which the server cannot read, nor where somebody else may delete the only copy.
  bool get clears => clearAfter != null && !paused && !toVault && SharedPlace.of(place) == null;

  /// Whether a file has been there long enough to leave the phone: neither new or changed lately, nor sent lately
  /// ([sentAt]). An old file somebody downloaded today has its old date.
  bool ripe(FolderEntry e, int? sentAt, DateTime now) {
    if (clearAfter == null || e.size <= 0 || e.mtime <= 0) return false;
    final until = now.subtract(Duration(days: clearAfter!)).millisecondsSinceEpoch;
    return e.mtime <= until && (sentAt ?? 0) <= until;
  }

  bool get doubts => fresh && !toVault;

  /// Set when files were to go into a locked vault this phone cannot seal for: they go when it is opened here, and until then
  /// no run begins for them. Nothing went, so it is no "last backup" either.
  final bool forOpen;

  /// Why this file stays on the phone, whether it went already or not; null: it goes. The one place that says so, for the
  /// backup and for the look before it. One that went before ([before]) and changed goes again whatever its date, and so
  /// does one the phone has no date of.
  Stays? why(FolderEntry e, {required bool before}) {
    final parts = e.path.split('/'), name = parts.last.toLowerCase(), dot = name.lastIndexOf('.');
    if (without.any((w) => e.path.startsWith('$w/'))) return Stays.folder;
    if (!hidden && parts.any((p) => p.startsWith('.'))) return Stays.hidden;
    if (dot > 0 && skip.contains(name.substring(dot + 1))) return Stays.type;
    if (words.any(name.contains)) return Stays.word;
    if (e.size < (least ?? 0) || (most != null && e.size > most!)) return Stays.size;
    if (from != null && !before && e.mtime > 0 && e.mtime < from!.millisecondsSinceEpoch) return Stays.date;
    return null;
  }

  /// What people type: ".tmp, LOG part" becomes tmp, log, part.
  static List<String> endings(String typed) => {
        for (final w in typed.toLowerCase().split(RegExp(r'[\s,;]+')))
          if (w.replaceAll('.', '').isNotEmpty) w.replaceAll(RegExp(r'^\*?\.+'), ''),
      }.toList();

  bool due(DateTime now, {bool wifi = true}) {
    bool since(DateTime? last) => timings.any((t) => t.due(now, last));
    return !paused && !forOpen && !held(now) && (overAt != null && !wifi ? since(overAt) : goesOn || since(lastRun));
  }

  /// When it is next due, of all its times.
  DateTime next(DateTime now) => held(now) ? heldUntil! : [for (final t in timings) t.next(now, overAt ?? lastRun)].reduce((a, b) => b.isBefore(a) ? b : a);

  /// Due, and allowed now: one that waits for a charger is not, without one.
  bool dueNow(DateTime now, {required bool charging, bool wifi = true}) => due(now, wifi: wifi) && (!chargerOnly || charging);
  WatchedFolder copyWith({BackupTiming? timing, bool? wifiOnly, DateTime? lastRun, bool? toVault, String? dest, int? keepVersions, bool? paused, bool? hidden, List<String>? skip, bool? chargerOnly, bool? unfinished, bool? goesOn, DateTime? Function()? overAt, DateTime? Function()? from, List<String>? without, List<String>? words, int? Function()? least, int? Function()? most, List<BackupTiming>? more, bool? fresh, DateTime? Function()? heldUntil, int? Function()? clearAfter, bool? cleared, int? clearedFiles, int? clearedBytes, bool? forOpen}) =>
      WatchedFolder(uri, name, forOpen: (forOpen ?? this.forOpen) && (toVault ?? this.toVault), toVault: toVault ?? this.toVault, timing: timing ?? this.timing, wifiOnly: wifiOnly ?? this.wifiOnly, lastRun: lastRun ?? this.lastRun, dest: dest ?? this.dest, keepVersions: keepVersions ?? this.keepVersions, paused: paused ?? this.paused, hidden: hidden ?? this.hidden, skip: skip ?? this.skip, chargerOnly: chargerOnly ?? this.chargerOnly, unfinished: unfinished ?? this.unfinished, goesOn: goesOn ?? this.goesOn, overAt: overAt == null ? this.overAt : overAt(), from: from == null ? this.from : from(), without: without ?? this.without, words: words ?? this.words, least: least == null ? this.least : least(), most: most == null ? this.most : most(), more: more ?? this.more, fresh: fresh ?? this.fresh, heldUntil: heldUntil == null ? this.heldUntil : heldUntil(), clearAfter: clearAfter == null ? this.clearAfter : clearAfter(), cleared: cleared ?? this.cleared, clearedFiles: clearedFiles ?? this.clearedFiles, clearedBytes: clearedBytes ?? this.clearedBytes);

  Map<String, dynamic> toJson() => {'uri': uri, 'name': name, 'timing': timing.toJson(), 'wifi': wifiOnly, 'vault': toVault, 'last': lastRun?.millisecondsSinceEpoch, if (dest != null) 'dest': dest, if (keepVersions != serverKeeps) 'versions': keepVersions, if (paused) 'paused': true, if (hidden) 'hidden': true, if (skip.isNotEmpty) 'skip': skip, if (chargerOnly) 'charger': true, if (unfinished) 'cut': true, if (goesOn) 'on': true, if (overAt != null) 'over': overAt!.millisecondsSinceEpoch, if (from != null) 'from': from!.millisecondsSinceEpoch, if (without.isNotEmpty) 'without': without, if (words.isNotEmpty) 'words': words, 'least': ?least, 'most': ?most, if (more.isNotEmpty) 'more': [for (final t in more) t.toJson()], if (fresh) 'fresh': true, if (forOpen) 'open': true, if (heldUntil != null) 'held': heldUntil!.millisecondsSinceEpoch, 'clear': ?clearAfter, if (cleared) 'cleared': [clearedFiles, clearedBytes]};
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
        without: ((j['without'] as List?) ?? const []).cast<String>(),
        words: ((j['words'] as List?) ?? const []).cast<String>(),
        least: j['least'],
        most: j['most'],
        more: [for (final t in (j['more'] as List?) ?? const []) BackupTiming.fromJson(t)],
        fresh: j['fresh'] ?? false,
        forOpen: j['open'] ?? false,
        heldUntil: j['held'] == null ? null : DateTime.fromMillisecondsSinceEpoch(j['held']),
        clearAfter: j['clear'],
        cleared: j['cleared'] != null,
        clearedFiles: (j['cleared'] as List?)?.first ?? 0,
        clearedBytes: (j['cleared'] as List?)?.last ?? 0,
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

// Written after a file's path, among those sent, when it went with a number in its name.
const _numbered = '\n#';

// Beside a file's own entry, for a folder things leave the phone from: the name it was given there, and when it went.
const _calls = '\n=', _went = '\n@';

// The same for the vault: its id on the server, which cannot say anything else of what is in there.
const _there = '\n:';
bool _aside(String key) => key.endsWith(_calls) || key.contains(_went) || key.endsWith(_there);

/// Nothing is written down of this file any more: it is as if it had never gone.
void forgetSent(Map<String, String> seen, String key) => [key, '$key$_calls', '$key$_went', '$key$_there'].forEach(seen.remove);

/// The files of a folder that went, and are as they were then: under which key, where below its place, by which name, and
/// when if that was written down.
List<({FolderEntry file, String key, List<String> dirs, String name, int? at})> sentFiles(WatchedFolder f, List<FolderEntry> listed, Map<String, String> seen) {
  final prefix = '${f.uri}|', apart = _apart(listed, (path) => seen.containsKey('$prefix$path$_numbered'));
  final out = <({FolderEntry file, String key, List<String> dirs, String name, int? at})>[];
  for (final e in listed) {
    final own = apart[e.path], key = '$prefix${e.path}${own == null ? '' : _numbered}';
    if (seen[key] != _stamp(e) || f.why(e, before: true) != null) continue;
    final dirs = [for (final p in e.path.split('/')) serverName(p)], plain = dirs.removeLast();
    out.add((file: e, key: key, dirs: dirs, name: seen['$key$_calls'] ?? own ?? plain, at: int.tryParse(seen['$key$_went'] ?? '')));
  }
  return out;
}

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

/// What of a folder's files goes now, each with the key it is written down under and the name it has there if not its own.
/// [stays] hears of the others. The backup and the look before it go by this alone.
List<({FolderEntry file, String key, String? name})> sortOut(WatchedFolder f, List<FolderEntry> listed, Map<String, String> seen, {void Function(FolderEntry e, Stays why)? stays}) {
  final prefix = f.toVault ? 'vault|${f.uri}|' : '${f.uri}|';
  final apart = f.toVault ? const <String, String>{} : _apart(listed, (path) => seen.containsKey('$prefix$path$_numbered'));
  final out = <({FolderEntry file, String key, String? name})>[];
  for (final e in listed) {
    final name = apart[e.path], key = '$prefix${e.path}${name == null ? '' : _numbered}', was = seen[key];
    final why = f.why(e, before: was != null) ?? (was == _stamp(e) && !f.doubts ? Stays.sent : null);
    why == null ? out.add((file: e, key: key, name: name)) : stays?.call(e, why);
  }
  return out;
}

/// What a run would do with a folder.
class RunLook {
  int goes = 0, bytes = 0, sent = 0;
  final stays = <Stays, int>{}; // those the folder's own rules keep, by which
  final into = <String, (int, int)>{}; // the folder in it, '' for its own files: how many go, and how much
  int leaves = 0, leavesBytes = 0; // what may leave the phone after it, if the server has it all the same
}

/// Looks at what a run would do, by the phone's list and what was written down as sent. Nothing is opened, sent or written.
/// With the server ([api]) it also sees that the folder it goes to was deleted there: all of it goes again then.
Future<RunLook> lookOver(FolderPhone phone, WatchedFolder f, {Api? api, String rootId = '', void Function(int seen)? counted, bool Function()? stop}) async {
  final place = api == null || f.toVault ? null : phone.placeIds().then((ids) => findPlace(api, rootId, f.place, ids[f.place]));
  final look = RunLook(), listed = await phone.list(f, counted: counted, stop: stop), seen = {...await phone.seen()};
  if ((await place)?.gone ?? false) seen.removeWhere((k, _) => k.startsWith('${f.uri}|'));
  final went = api == null || !f.toVault ? null : await _wentOf(api, f, seen);
  if (went != null) _forget(f, went, seen);
  void stays(FolderEntry e, Stays why) {
    if (why == Stays.sent && (went?.gone.contains('vault|${f.uri}|${e.path}') ?? false)) why = Stays.gone;
    why == Stays.sent ? look.sent++ : look.stays[why] = (look.stays[why] ?? 0) + 1;
  }

  for (final g in sortOut(f, listed, seen, stays: stays)) {
    final cut = g.file.path.indexOf('/'), top = cut < 0 ? '' : g.file.path.substring(0, cut);
    final (n, size) = look.into[top] ?? (0, 0);
    look
      ..goes += 1
      ..bytes += g.file.size
      ..into[top] = (n + 1, size + g.file.size);
  }
  if (f.clears) {
    for (final s in sentFiles(f, listed, seen).where((s) => f.ripe(s.file, s.at, DateTime.now()))) {
      look
        ..leaves += 1
        ..leavesBytes += s.file.size;
    }
  }
  return look;
}

Future<String> _sum(WatchedFolder f, FolderEntry e) => Folders.sha256(f.uri, e.id);

/// Whether [name] is [own] with the number the server puts behind a name that is taken: "a (2).txt".
bool _numberOf(String own, String name) {
  final dot = own.lastIndexOf('.'), stem = dot > 0 ? own.substring(0, dot) : own, end = dot > 0 ? own.substring(dot) : '';
  return name.length > own.length && name.startsWith('$stem (') && name.endsWith(')$end') && int.tryParse(name.substring(stem.length + 2, name.length - end.length - 1)) != null;
}

String _stamp(FolderEntry e) => '${e.size}:${e.mtime}';

/// Whether this file went to the server as it is now, by what the backup wrote down ([RealFolders.seen]).
bool sentAlready(Map<String, String> seen, WatchedFolder f, FolderEntry e) => seen['${f.uri}|${e.path}'] == _stamp(e);

/// Where a phone keeps the key it drops into a locked vault with, by account.
String dropperKey(String rootId) => 'vault-dropper-$rootId';

/// Seals what is new or changed in the folders kept in the vault, into the open vault. A file that changed replaces its
/// older copy, once the new one is in.
Future<BackupResult> runVaultFolders(Vault vault, FolderPhone phone, List<WatchedFolder> folders,
    {MobileData? data, void Function(BackupProgress)? onProgress, void Function(String name, int size, String? id, String? node, [String? vault])? onSent, void Function(String name)? onFailed, void Function(String name)? onFile, bool Function()? stop, bool Function(String key)? skip}) async {
  final mine = folders.where((f) => !f.held(DateTime.now())).toList();
  if (!mine.any((f) => f.toVault && !f.paused)) return BackupResult();
  final known = await vault.list(), there = {for (final f in known) if (f.isFolder && !f.implied) f.path}, at = {for (final f in known) if (!f.isFolder) f.path: f};
  return _runSealed(vault.api, phone, mine, data: data, onProgress: onProgress, onSent: onSent, onFailed: onFailed, stop: () => (stop?.call() ?? false) || !vault.isOpen, skip: skip, look: (f, e, seen, key) {
    // Only the open vault can say what is in it: which file this is, of one sent by a version that did not write that down, or
    // that what went can be read by nobody (this phone was not on the list any more).
    final id = seen['$key$_there'], lies = at[_inVault(f, e)];
    if (id != null && vault.unread.contains(id) && vault.older == null) return forgetSent(seen, key);
    if ((id == null || f.fresh) && lies != null && lies.size == e.size && lies.meta['mtime'] == e.mtime) {
      seen
        ..[key] = _stamp(e)
        ..['$key$_there'] = lies.id;
    }
  }, put: (f, e, name, where, net, progress, cancelled) async {
    onFile?.call(name);
    return vault.keep(await phone.open(f, e), name: name, folder: where, mtime: e.mtime, net: net, known: known, there: there, progress: progress, cancelled: cancelled);
  });
}

/// Sends what is new or changed in the folders kept in the vault while the vault is locked: sealed with
/// a key of its own, named so that only the vault can read it and only this phone can have made it
/// (docs/adr/0029). When the vault next opens it takes them in. [temp] holds the file, unsealed for as
/// long as this takes, as when an open vault backs up.
Future<BackupResult> runDroppedFolders(Api api, FolderPhone phone, String rootId, Dropper dropper, List<WatchedFolder> folders, Directory temp,
    {MobileData? data, void Function(BackupProgress)? onProgress, void Function(String name, int size, String? id, String? node, [String? vault])? onSent, void Function(String name)? onFailed, bool Function()? stop, bool Function(String key)? skip}) async {
  Node? home;
  return _runSealed(api, phone, folders, data: data, onProgress: onProgress, onSent: onSent, onFailed: onFailed, stop: stop, skip: skip, put: (f, e, name, where, net, progress, cancelled) async {
    await temp.create(recursive: true);
    home ??= await api.mkdir(rootId, vaultFolder, existOk: true);
    final place = await temp.createTemp('drop');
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
      final node = await api.upload(sealed, home!.id, name: '${made.fileId.replaceAll(RegExp(r'[^A-Za-z0-9]'), '')}.kbv', onConflict: 'rename', before: net.before, cancelled: cancelled, progress: (sent, total) {
        net.sent(sent);
        progress(sent, total);
      });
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
      return node;
    } finally {
      await place.delete(recursive: true);
    }
  });
}

/// The folders kept in the vault, one file after the other, however it gets in: [put] sends one and answers with its id on the
/// server. [look] may say first what became of one that went.
Future<BackupResult> _runSealed(Api api, FolderPhone phone, List<WatchedFolder> folders,
    {required Future<String> Function(WatchedFolder f, FolderEntry e, String name, String where, FileNetwork net, void Function(int sent, int total) progress, bool Function() cancelled) put,
    void Function(WatchedFolder f, FolderEntry e, Map<String, String> seen, String key)? look,
    MobileData? data,
    void Function(BackupProgress)? onProgress,
    void Function(String name, int size, String? id, String? node, [String? vault])? onSent,
    void Function(String name)? onFailed,
    bool Function()? stop,
    bool Function(String key)? skip}) async {
  // Its name is said nowhere outside the vault, not in the notification, the list of what was sent or the log; only how many
  // went (review F6, the owner's choice).
  final res = BackupResult(), now = BackupProgress()
    ..inFolders = true
    ..name = ''
    ..sealed = true;
  final mine = folders.where((f) => f.toVault && !f.paused).toList();
  if (mine.isEmpty) return res;
  final wifi = await phone.onWifi(), seen = await phone.seen();
  final allowed = mine.where((f) => wifi || !f.wifiOnly).toList();
  res.waiting = mine.length - allowed.length;
  final todo = <(WatchedFolder, FolderEntry)>[];
  now.steps = allowed.length;
  for (final f in allowed) {
    if (stop?.call() ?? false) return res..stopped = 'paused';
    final prefix = 'vault|${f.uri}|';
    now
      ..where = f.name
      ..step += 1
      ..checked = 0
      ..expected = seen.keys.where((k) => k.startsWith(prefix) && !_aside(k)).length;
    onProgress?.call(now);
    try {
      final listed = await phone.list(f, counted: (n) {
        now.checked = n;
        onProgress?.call(now);
      }, stop: stop);
      final before = {...seen};
      _forget(f, await _wentOf(api, f, seen), seen);
      if (look != null) {
        for (final e in listed) {
          look(f, e, seen, '$prefix${e.path}');
        }
      }
      if (!mapEquals(before, seen)) await phone.saveSeen(seen);
      todo.addAll([for (final g in sortOut(f, listed, seen)) (f, g.file)]);
      now
        ..checked = listed.length
        ..found = todo.length;
      onProgress?.call(now);
    } on ListingStopped {
      return res..stopped = 'paused';
    } on PlatformException {
      res.failed++;
      onFailed?.call(f.name);
    }
  }
  now
    ..looking = false
    ..total = todo.length
    ..bytesTotal = todo.fold(0, (a, x) => a + x.$2.size);
  onProgress?.call(now);
  var finished = 0, unsaved = false;
  final written = Stopwatch()..start();
  try {
    for (final (f, e) in todo) {
      if (stop?.call() ?? false) return res..stopped = 'paused';
      final onWifi = await phone.onWifi(), key = 'vault|${f.uri}|${e.path}', live = LiveFile('$key@${_stamp(e)}', '', e.size);
      if (f.wifiOnly && !onWifi) return res..stopped = 'wifi';
      // Through with this one, sent or not.
      void through() {
        now
          ..files.remove(live.key)
          ..done += 1
          ..bytesDone += e.size;
        onProgress?.call(now);
      }

      void tooMuch() {
        res
          ..over += 1
          ..overIn.add(f.uri);
        through();
      }

      Future<void> failed(String note) async {
        await noteError('vault backup: $note');
        res.failed++;
        now.failed = res.failed;
        onFailed?.call('');
        through();
      }

      if (!onWifi && !(data?.fits(e.size) ?? true)) {
        tooMuch();
        continue;
      }
      final net = FileNetwork(phone.onWifi, onData: !f.wifiOnly, data: data);
      final where = _inVault(f, e), cut = where.lastIndexOf('/');
      now.where = f.name;
      now.files[live.key] = live;
      onProgress?.call(now);
      try {
        // How far is said of the file itself: sealed it is a little larger.
        final node = await put(f, e, where.substring(cut + 1), cut < 0 ? '' : where.substring(0, cut), net, (sent, total) {
          live.sent = total <= 0 ? 0 : e.size * sent ~/ total;
          now.bytes = finished + live.sent;
          onProgress?.call(now);
        }, () => (skip?.call(live.key) ?? false) || (stop?.call() ?? false));
        seen
          ..[key] = _stamp(e)
          ..['$key$_there'] = node;
        unsaved = true;
        // All of it is written each time. What a sudden end loses here goes once more, and the vault keeps the newer.
        if (written.elapsedMilliseconds >= 1000) {
          await phone.saveSeen(seen);
          written.reset();
          unsaved = false;
        }
        finished += e.size;
        res.sent++;
        now
          ..sent = res.sent
          ..bytes = finished;
        through();
        onSent?.call('', e.size, null, null, cut < 0 ? '' : where.substring(0, cut)); // sealed: only the vault opens it, in this folder
      } on ApiError catch (err) {
        if (hopeless(err)) {
          await noteError('vault backup: ${err.status} ${err.code} ${err.message}');
          return res
            ..stopped = stopWord(err)
            ..offline = err.status == 0 || err.status == 503;
        }
        await failed('${err.status} ${err.code} ${err.message}');
      } on PlatformException catch (err) {
        await failed(err.code);
      } on FileSystemException catch (err) {
        if (stop?.call() ?? false) return res..stopped = 'paused'; // locked meanwhile, and its place with it
        await failed('${err.osError?.errorCode ?? ''} ${err.message}');
      } on VaultError catch (err) {
        if (stop?.call() ?? false) return res..stopped = 'paused'; // likewise
        await failed(err.message);
      } on NeedsWifi catch (err) {
        if (err.why == 'wifi') return res..stopped = 'wifi';
        tooMuch();
      } on Cancelled {
        through(); // skipped by the person: it goes on the next run
      } finally {
        now.files.remove(live.key);
        net.end();
      }
    }
  } finally {
    if (unsaved) await phone.saveSeen(seen);
  }
  if (stop?.call() ?? false) return res..stopped = 'paused';
  if (res.over > 0) res.stopped = 'data';
  return res;
}

/// Where a file of the folder is in the vault, with its name.
String _inVault(WatchedFolder f, FolderEntry e) => [...f.place.split('/'), ...e.path.split('/')].where((p) => p.isNotEmpty).join('/');

typedef _Went = ({Set<String> gone, Set<String> unknown, bool all});

// Compared from the start, what is gone goes again too, and what nobody can say anything of.
void _forget(WatchedFolder f, _Went went, Map<String, String> seen) {
  if (went.all) {
    seen.removeWhere((k, _) => k.startsWith('vault|${f.uri}|'));
  } else if (f.fresh) {
    for (final key in {...went.gone, ...went.unknown}) {
      forgetSent(seen, key);
    }
  }
}

/// What became of a vault folder's files that went: those the server has no more ([gone]) and those nobody wrote down which
/// file they are there ([unknown], sent by a version before 0.10.7), each by its key. [all]: nothing of them is there, as when
/// the vault was emptied or started over: then all of it goes again, as when a folder of My files was deleted there. What was
/// deleted in the vault one by one does not come back. The server cannot read a name in there, but it knows its own ids.
Future<_Went> _wentOf(Api api, WatchedFolder f, Map<String, String> seen) async {
  final ids = <String, String>{}, unknown = <String>{}, gone = <String>{};
  for (final key in seen.keys.where((k) => k.startsWith('vault|${f.uri}|') && !_aside(k))) {
    final id = seen['$key$_there'];
    id == null ? unknown.add(key) : ids[key] = id;
  }
  const nothing = (gone: <String>{}, unknown: <String>{}, all: false);
  if (ids.isEmpty && unknown.isEmpty) return nothing;
  try {
    final keys = ids.keys.toList();
    for (var i = 0; i < keys.length; i += 500) {
      final part = keys.skip(i).take(500).toList(), lost = await api.goneOf([for (final k in part) ids[k]!]);
      gone.addAll(part.where((k) => lost.contains(ids[k])));
    }
    final all = gone.length == ids.length && (unknown.isEmpty || (await api.vaultItems()).isEmpty);
    return (gone: gone, unknown: unknown, all: all);
  } catch (_) {
    return (gone: const <String>{}, unknown: unknown, all: false); // a bad connection, or an old server, must not send everything again
  }
}

/// The server went back to a backup (ADR 0138). Of a plain folder's files the phone has no ids: none is taken for sent, and the next
/// run compares each with what lies there, by its name, length and date. The name one was given there stays, or it would go a second
/// time under another. Of the vault the server knows its own ids: those it never had are forgotten.
Future<void> forgetWentBack(Api api, Map<String, String> seen) async {
  final ids = <String, String>{for (final key in seen.keys) if (key.startsWith('vault|') && !_aside(key)) key: ?seen['$key$_there']};
  final keys = ids.keys.toList();
  for (var i = 0; i < keys.length; i += 500) {
    final part = keys.skip(i).take(500).toList(), lost = await api.neverHad([for (final k in part) ids[k]!]);
    part.where((k) => lost.contains(ids[k])).forEach((k) => forgetSent(seen, k));
  }
  seen.removeWhere((k, _) => !k.startsWith('vault|') && !k.endsWith(_calls));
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
      ..expected = seen.keys.where((k) => k.startsWith(prefix) && !_aside(k)).length;
    onProgress?.call(now);
    final watch = Stopwatch()..start();
    try {
      final listed = await phone.list(f, counted: (n) {
        now.checked = n;
        onProgress?.call(now);
      }, stop: stop);
      if (f.cleared) {
        // What is not on the phone any more is forgotten: another file of that name is another file.
        final here = {for (final e in listed) '$prefix${e.path}'};
        final left = seen.keys.where((k) => k.startsWith(prefix) && !here.contains(k.split('\n').first)).toList();
        left.forEach(seen.remove);
        if (left.isNotEmpty) await phone.saveSeen(seen); // now: with nothing to send, nothing else writes it down
      }
      for (final (file: e, :key, :name) in sortOut(f, listed, seen)) {
        if (name ?? seen['$key$_calls'] case final own?) named[key] = own;
        todo.add((f, e));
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
      var goes = (seen.containsKey(key) && !f.doubts) || !await same(f, e, inside[name]);
      final beside = f.cleared && !seen.containsKey(key) && inside.containsKey(name); // see [WatchedFolder.cleared]
      if (goes && beside) {
        // It may lie there with its number already, from before a reinstall.
        for (final n in inside.values.whereType<Node>().where((n) => _numberOf(name, n.name)).toList()) {
          if (!await same(f, e, n)) continue;
          seen['$key$_calls'] = n.name;
          goes = false;
          break;
        }
      }
      if (goes) {
        final kept = await phone.upload(uploadKey);
        // One that cannot fit is not opened either; the upload itself asks again, before each part.
        if (!wifi && kept == null && !(data?.fits(e.size) ?? true)) return tooMuch();
        final opened = await phone.open(f, e);
        final net = FileNetwork(phone.onWifi, onData: !f.wifiOnly, data: data);
        going[uploadKey] = 0;
        final live = now.files[uploadKey] = LiveFile(uploadKey, name, e.size);
        final String node;
        try {
          node = await api.uploadData(opened, target, name: name, onConflict: beside ? 'rename' : 'replace', mtime: e.mtime, resume: kept, started: (at) => phone.saveUpload(uploadKey, at), before: net.before,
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
        if (beside) {
          final given = (await api.node(node)).name;
          seen['$key$_calls'] = given;
          inside[given] = null;
        } else {
          inside[name] = null;
        }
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
    // Its days on the phone begin now, also for one the server had already: an old one brought back from there is wanted here.
    if (f.clearAfter != null && seen[key] != _stamp(e)) seen['$key$_went'] = '${DateTime.now().millisecondsSinceEpoch}';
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
  return _stored(p);
}

List<WatchedFolder> _stored(SharedPreferences p) => [
      for (final s in p.getStringList(_foldersKey) ?? <String>[])
        if (WatchedFolder.fromJson(jsonDecode(s)) case final f) f.cleared || !p.containsKey('$_clearedKey${f.uri}') ? f : f.copyWith(cleared: true),
    ];

/// That files left the phone out of a folder ([WatchedFolder.cleared]) is also written down apart, and never taken back: two that
/// write the list at one moment, the page and a run, can lose a setting of each other's, but not this. It outlives removing the folder.
const _clearedKey = 'camera-folder-cleared|';

Future<void> _saveFolders(List<WatchedFolder> list) async {
  final p = await SharedPreferences.getInstance();
  for (final f in list) {
    if (f.cleared && !p.containsKey('$_clearedKey${f.uri}')) await p.setBool('$_clearedKey${f.uri}', true);
  }
  await p.setStringList(_foldersKey, [for (final f in list) jsonEncode(f)]);
}

/// Adds a folder the person picked. Two of the same name get a number: each has its own place.
/// [like]: with the settings another phone had for it.
Future<List<WatchedFolder>> addFolder(PickedFolder picked, {WatchedFolder? like}) async {
  final list = await watchedFolders();
  if (list.any((f) => f.uri == picked.uri)) return list;
  final own = like?.name ?? picked.name;
  var name = own;
  for (var i = 2; list.any((f) => f.name == name); i++) {
    name = '$own ($i)';
  }
  // Into My files, under its own name; nothing excluded until the person says (the owner, 2026-11-12).
  await _saveFolders([...list, like == null ? WatchedFolder(picked.uri, name, dest: name, hidden: true, heldUntil: DateTime.now().add(WatchedFolder.lettingChoose)) : WatchedFolder.fromJson({...like.toJson(), 'uri': picked.uri, 'name': name, 'dest': like.place, 'last': null})]);
  return watchedFolders();
}

/// Saves a change to one folder, made on what is stored now: the background task writes too, and a page that wrote back
/// the folder it had read took away when it last went (the emulator, 2026-12-26).
Future<List<WatchedFolder>> updateFolder(String uri, WatchedFolder Function(WatchedFolder now) next) async {
  await _saveFolders([for (final x in await watchedFolders()) x.uri == uri ? next(x) : x]);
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

/// This many more left the phone out of a folder, from what is stored now.
Future<void> foldersCleared(String uri, int files, int bytes) async =>
    _saveFolders([for (final x in await watchedFolders()) x.uri == uri ? x.copyWith(cleared: true, clearedFiles: x.clearedFiles + files, clearedBytes: x.clearedBytes + bytes) : x]);

/// Remembers when folders were gone through, for their schedules.
Future<void> foldersRan(Iterable<WatchedFolder> done, DateTime at) async {
  final uris = {for (final f in done) f.uri};
  await _saveFolders([for (final x in await watchedFolders()) uris.contains(x.uri) ? x.copyWith(lastRun: at, unfinished: false, goesOn: false, overAt: () => null, fresh: false, forOpen: false, heldUntil: () => null) : x]);
}

/// A run begins to go through these: until it says how it ended, they are not through, and go on by themselves.
Future<void> foldersOpen(Iterable<WatchedFolder> begun) => foldersCut(begun, goOn: true);

/// Those whose run stopped before it was through (K1702): they say so until one goes to the end. [goOn]: and
/// they go on by themselves, see [WatchedFolder.goesOn]; [overAt], with Wi-Fi, see [WatchedFolder.overAt].
Future<void> foldersCut(Iterable<WatchedFolder> cut, {bool goOn = false, DateTime? overAt}) async {
  final uris = {for (final f in cut) f.uri};
  if (uris.isEmpty) return;
  await _saveFolders([for (final x in await watchedFolders()) uris.contains(x.uri) ? x.copyWith(unfinished: true, goesOn: goOn, overAt: () => overAt, heldUntil: () => null) : x]);
}

/// These wait for the vault to be opened on this phone ([WatchedFolder.forOpen]), or no longer do.
Future<void> foldersForOpen(Iterable<WatchedFolder> which, bool wait) async {
  final uris = {for (final f in which) f.uri};
  if (uris.isEmpty) return;
  await _saveFolders([for (final x in await watchedFolders()) uris.contains(x.uri) ? x.copyWith(forOpen: wait, goesOn: wait ? false : null, heldUntil: () => null) : x]);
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
