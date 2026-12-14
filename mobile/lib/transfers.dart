import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart' show MissingPluginException;
import 'package:flutter/widgets.dart';
import 'package:path_provider/path_provider.dart';
import 'package:share_plus/share_plus.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'backup_log.dart';
import 'notify.dart';
import 'local_copy.dart';
import 'network_wait.dart';
import 'offline.dart';
import 'pool.dart';
import 'i18n.dart';
import 'share_in.dart' show platform;
import 'vault.dart' show safeName;

/// A file on its way, in either direction.
class Transfer {
  Transfer(this.name, this.total, {this.up = true, this.vault = false, this.node, this.api, this.file});
  final String name;
  final bool up;

  /// Into or out of the vault: its name is not shown where the vault is not open (a notification).
  final bool vault;

  /// What it looks like in the list, where that is known.
  final Node? node;
  final Api? api;
  final File? file;

  int total, sent = 0;
  String? error; // it failed, and waits for a retry or to be taken away
  bool cancelled = false, paused = false;

  /// The server could not be reached: it waits for the network and goes on by itself (K1112).
  bool waiting = false;

  /// It can stop and go on later. Not what another part of the app moves itself, as the vault does, nor
  /// what is read from another app, which is one stream that can be read once.
  bool canPause = false;
  Future<void> Function()? _again, _gone;
  Completer<void>? _resumed;

  bool get failed => error != null;
  bool get canRetry => _again != null;
  bool get running => !failed && !paused && !cancelled;
  bool get _stop => cancelled || paused;

  DateTime _began = DateTime.now();
  int _from = 0;
  void _begin() {
    _began = DateTime.now();
    _from = sent;
  }

  double get fraction => total == 0 ? 0 : (sent / total).clamp(0, 1);

  /// Bytes a second, since it last started moving.
  double get speed {
    final ms = DateTime.now().difference(_began).inMilliseconds;
    return ms < 500 || !running ? 0 : (sent - _from) * 1000 / ms;
  }
}

/// Uploads and downloads, wherever they were started: one place shows them all.
class Transfers extends ChangeNotifier {
  static final instance = Transfers();
  final items = <Transfer>[];

  /// Goes up when something arrived on the server: lists showing it load again.
  final arrived = ValueNotifier(0);

  /// The list is on screen: the small bar over the pages would only say the same again.
  bool get listShown => _listShown;
  bool _listShown = false;
  set listShown(bool on) {
    _listShown = on;
    // Said from where a page is built or taken down, when nothing may be told yet.
    WidgetsBinding.instance.addPostFrameCallback((_) => notifyListeners());
    WidgetsBinding.instance.scheduleFrame();
  }

  /// What is still on its way: one that failed waits in the list, and holds nothing up.
  Iterable<Transfer> get active => items.where((x) => !x.failed);
  bool get busy => active.isNotEmpty;

  /// Something that moves bytes elsewhere (the vault) shows here too: [update] and [done] it.
  Transfer track(String name, int total, {bool up = true, bool vault = false}) {
    final item = Transfer(name, total, up: up, vault: vault);
    items.add(item);
    _changed();
    return item;
  }

  void update(Transfer item, int sent, [int? total]) {
    item.sent = sent;
    if (total != null) item.total = total;
    _moved();
  }

  DateTime _drawn = DateTime(0);

  // Hundreds of chunks a second on a good connection: ten pictures of that are plenty.
  void _moved() {
    final now = DateTime.now();
    if (now.difference(_drawn).inMilliseconds < 100) return;
    _drawn = now;
    _changed();
  }

  void done(Transfer item) {
    items.remove(item);
    _changed();
  }

  void cancelAll() {
    cancelQueue();
    for (final item in [...items]) {
      cancel(item);
    }
  }

  /// Files waiting their turn: a few go at once, the rest are counted here, so the list says at once
  /// that all of them are on their way, without a row for each of thousands.
  int queued = 0;
  bool _dropQueue = false;

  /// Does [work] for each, [width] at a time, counted as waiting until its turn.
  Future<void> queue<T>(List<T> all, int width, Future<void> Function(T) work) async {
    _dropQueue = false;
    queued += all.length;
    _changed();
    var left = all.length;
    try {
      await eachAtOnce(all, width, (x) async {
        queued--;
        left--;
        _moved();
        await work(x);
      }, stop: () => _dropQueue);
    } finally {
      queued = (queued - left).clamp(0, 1 << 30);
      _changed();
    }
  }

  /// Those not started yet do not start. Those going on go on, each with its own cancel.
  void cancelQueue() {
    if (queued == 0) return;
    _dropQueue = true;
    queued = 0;
    _changed();
  }

  /// Stops it where it is, to go on later from there.
  void pause(Transfer item) {
    if (!item.canPause || !item.running) return;
    item.paused = true;
    _changed();
  }

  void resume(Transfer item) {
    if (!item.paused) return;
    item.paused = false;
    item._resumed?.complete();
    item._resumed = null;
    _changed();
  }

  void pauseAll() => [...items].forEach(pause);
  void resumeAll() => [...items].forEach(resume);

  /// A file that failed goes once more, from where it got to.
  void retry(Transfer item) {
    final go = item._again;
    if (go == null) return;
    // Whoever asked first was told it failed; this one has nobody waiting, and the list says how it went.
    unawaited(go().catchError((_) {}));
  }

  DateTime _told = DateTime(0);

  bool _kept = false; // the phone asked to keep the app alive while something goes

  // While anything goes the app asks Android to keep it alive, with a notification of its own, even in
  // the background: a big move into the vault takes minutes, and some phones ended the app half way.
  // Android puts its own notice in the transfers' place as the app starts to keep alive: it carries the
  // same words, and the app's own is shown again at once after it (2026-12-06, the owner saw only
  // "KeptBox" while moving into the vault, which spends its first seconds locking the file).
  void _keepWorking(bool on, {String? title, String? text}) {
    if (on == _kept) return;
    _kept = on;
    unawaited(platform.invokeMethod('keepWorking', {'on': on, 'title': ?title, 'text': ?text}).then((_) {
      if (!on || !_kept) return;
      Notify.transfersAgain();
      _told = DateTime(0);
      _changed();
    }).catchError((_) => null));
  }

  // The notification follows, at most once a second: every chunk would flood it.
  void _changed() {
    notifyListeners();
    final now = DateTime.now();
    final going = items.where((x) => x.running).toList();
    if (going.isEmpty) {
      _keepWorking(false);
      _told = DateTime(0);
      unawaited(Notify.transfersDone());
      return;
    }
    final total = going.fold(0, (a, x) => a + x.total), sent = going.fold(0, (a, x) => a + x.sent);
    final first = going.first, part = total == 0 ? 0.0 : sent / total, up = going.every((x) => x.up);
    final name = first.vault ? t('Vault file') : first.name;
    _keepWorking(true, title: Notify.transfersTitle(going.length, part, up: up), text: name);
    if (now.difference(_told).inMilliseconds < 1000) return;
    _told = now;
    unawaited(Notify.transfers(going.length, part, name, up: up));
  }

  Future<T> _start<T>(Transfer item, Future<T> Function() work, {Future<void> Function()? gone}) {
    item._gone = gone;
    items.add(item);
    _changed();
    return _attempt(item, work);
  }

  // A pause ends the work in hand and waits here, so whoever asked for the file gets it in the end. A
  // failure tells them at once, and stays in the list with a way to try again.
  Future<T> _attempt<T>(Transfer item, Future<T> Function() work) async {
    item.error = null;
    item._again = null;
    _changed();
    while (true) {
      try {
        item._begin();
        final result = await work();
        await _leave(item);
        return result;
      } on Cancelled {
        // Only the two asks of this class stop it. Taken back in the meantime, it simply goes on.
        if (item.paused) await (item._resumed ??= Completer<void>()).future;
        if (item.cancelled) {
          await _leave(item);
          rethrow;
        }
      } catch (e) {
        if (item.cancelled) {
          await _leave(item);
          rethrow;
        }
        // Out of reach, not refused: it waits for the network and goes on from where it got to (K1112).
        if (unreachable(e)) {
          item.waiting = true;
          _changed();
          await untilOnline(stop: () => item._stop);
          item.waiting = false;
          _changed();
          if (item.paused) await (item._resumed ??= Completer<void>()).future;
          if (item.cancelled) {
            await _leave(item);
            throw const Cancelled();
          }
          continue;
        }
        item.paused = false;
        item.error = e is ApiError ? e.message : t('Something went wrong');
        unawaited(BackupLog.error('a transfer', e is ApiError ? '${e.status} ${e.code} ${e.message}' : e));
        item._again = () => _attempt(item, work);
        _changed();
        rethrow;
      }
    }
  }

  Future<void> _leave(Transfer item) async {
    items.remove(item);
    _changed();
    final gone = item._gone;
    item._gone = null;
    await gone?.call();
  }

  /// [replace]: a file of this name that is there already gets this one as its new version; otherwise
  /// the new one takes another name.
  Future<void> upload(Api api, File file, String parent, {required String name, bool removeAfter = false, bool replace = false}) async {
    final item = Transfer(name, await file.length(), file: file)..canPause = true;
    String? at; // the server keeps what it got, so going on starts from there
    Future<void> away() async {
      final left = at;
      if (item.cancelled && left != null) await api.dropUpload(left); // kept for a pause or a retry that will not come
      if (removeAfter && await file.exists()) await file.delete();
    }

    try {
      await _start(item, () async {
        await api.upload(file, parent, name: name, onConflict: replace ? 'replace' : 'rename', mtime: (await file.lastModified()).millisecondsSinceEpoch, resume: at, started: (l) async => at = l, cancelled: () => item._stop, keep: () => item.paused && !item.cancelled, progress: (sent, total) {
          item.sent = sent;
          _moved();
        });
        arrived.value++;
      }, gone: away);
    } on Cancelled {
      // Stopped by hand: nothing to report.
    }
  }

  /// The same from anything that can be read in parts, such as a file another app shared. Its size may
  /// take a moment to learn, so it is listed before that.
  Future<void> uploadData(Api api, UploadData data, String parent, {required String name, int? mtime, bool replace = false}) async {
    final item = Transfer(name, 0);
    try {
      await _start(item, () async {
        item.total = await data.length();
        await api.uploadData(data, parent, name: name, onConflict: replace ? 'replace' : 'rename', mtime: mtime, cancelled: () => item.cancelled, progress: (sent, total) {
          item.sent = sent;
          _moved();
        });
        arrived.value++;
      });
    } on Cancelled {
      // Stopped by hand: nothing to report.
    }
  }

  final _fetching = <String, Future<File>>{};

  /// Where files wait; tests have no phone to ask.
  Future<Directory> Function() temporary = getTemporaryDirectory;

  /// The file on this phone. A second tap joins the download going on, and a file already here
  /// comes at once: nobody should have to think about having tapped twice.
  Future<File> fetch(Api api, Node n) {
    final key = '${n.id}-${n.rev}';
    return _fetching[key] ??= _fetch(api, n, key).whenComplete(() {
      _fetching.remove(key);
    });
  }

  /// Copies made to open, send or save a file are kept a few days, so a second look costs nothing,
  /// then they go: the cache is not a second store. Kept-offline files live elsewhere.
  Future<void> prune({Duration after = const Duration(days: 3)}) async {
    try {
      final place = (await temporary()).path, old = DateTime.now().subtract(after);
      // Android's share sheet keeps a copy of whatever was shared, for good. A day is plenty for the
      // app that received it.
      final shared = Directory('$place/share_plus');
      if (await shared.exists()) {
        final recent = DateTime.now().subtract(const Duration(days: 1));
        await for (final e in shared.list()) {
          if ((await e.stat()).modified.isBefore(recent)) await e.delete(recursive: true);
        }
      }
      final dir = Directory('$place/files');
      if (!await dir.exists()) return;
      await for (final e in dir.list()) {
        if (e is Directory && (await e.stat()).modified.isBefore(old)) await e.delete(recursive: true);
      }
    } on FileSystemException {
      // Next time.
    }
  }

  /// The copy kept from opening this very revision, if it is whole.
  Future<File?> cachedCopy(Node n) async {
    final f = File('${(await temporary()).path}/files/${n.id}-${n.rev}/${safeName(n.name)}');
    return await f.exists() && await f.length() == n.size ? f : null;
  }

  /// Removes the copy kept for opening a file: one moved into the vault must not stay readable here.
  Future<void> forget(Node n) async {
    final dir = Directory('${(await temporary()).path}/files/${n.id}-${n.rev}');
    if (await dir.exists()) await dir.delete(recursive: true);
  }

  Future<File> _fetch(Api api, Node n, String key) async {
    final dir = Directory('${(await temporary()).path}/files/$key');
    await dir.create(recursive: true);
    final to = File('${dir.path}/${safeName(n.name)}');
    if (await to.exists() && await to.length() == n.size) return to;
    for (final old in items.where((x) => x.failed && x.node?.id == n.id && x.node?.rev == n.rev).toList()) {
      await _leave(old); // asked for again: this one takes its place
    }
    final item = Transfer(n.name, n.size, up: false, node: n, api: api)..canPause = true;
    return _start(
      item,
      () => api.download(n, to, resume: true, cancelled: () => item._stop, progress: (got) {
        item.sent = got;
        _moved();
      }),
      // What came so far is kept for going on; once it is given up there is no use for it.
      gone: () async {
        for (final f in [File('${to.path}.part'), File('${to.path}.part.tag')]) {
          if (await f.exists()) await f.delete();
        }
      },
    );
  }

  /// Takes it away, whatever state it is in. One still going stops at its next chunk.
  void cancel(Transfer item) {
    item.cancelled = true;
    final waiting = item._resumed;
    item._resumed = null;
    item.paused = false;
    if (waiting != null) {
      waiting.complete();
    } else if (item.failed) {
      unawaited(_leave(item));
    }
    notifyListeners();
  }

  /// To Downloads/KeptBox, where the phone's own file manager finds it. It is listed under On this
  /// phone too, which works without a connection.
  Future<SavedFile> saveToPhone(Api api, Node n) async {
    final file = await fetch(api, n);
    final at = await platform.invokeMethod<String>('saveToDownloads', {'path': file.path, 'name': safeName(n.name), 'mime': n.mime});
    if (at == null) throw ApiError(0, 'save', t('Could not save the file on this phone.'));
    final saved = SavedFile(n.name, n.size, n.mime, at, DateTime.now().millisecondsSinceEpoch);
    await SavedFiles.add(saved);
    return saved;
  }

  /// Where the person chooses, chosen first, with Android's own dialog: it comes in the background and
  /// goes there by itself. False if they went back.
  Future<bool> saveAs(Api api, Node n, {void Function()? started}) async {
    final target = await platform.invokeMethod<String>('pickSaveTarget', {'name': safeName(n.name), 'mime': n.mime});
    if (target == null) return false;
    started?.call();
    final file = await fetch(api, n);
    await platform.invokeMethod('copyToTarget', {'path': file.path, 'target': target});
    return true;
  }

  /// A folder on the phone to save into. Null if they went back.
  Future<String?> pickFolderToSave() => platform.invokeMethod<String>('pickSaveFolder');

  /// Files and whole folders into a folder of the phone, keeping what is inside as it is. Answers how many
  /// files went. What it needed to fetch only for this goes when it has been copied.
  Future<int> saveInto(Api api, List<Node> nodes, String folder) async {
    var done = 0;
    Future<void> one(Node n, String place) async {
      if (n.isDir) {
        final inside = await platform.invokeMethod<String>('makeFolderIn', {'folder': place, 'name': safeName(n.name)});
        for (final child in await api.children(n.id)) {
          await one(child, inside!);
        }
        return;
      }
      final had = await cachedCopy(n) != null;
      final file = await fetch(api, n);
      await platform.invokeMethod('copyInto', {'path': file.path, 'folder': place, 'name': safeName(n.name), 'mime': n.mime});
      if (!had) await forget(n);
      done++;
    }

    for (final n in nodes) {
      await one(n, folder);
    }
    return done;
  }

  /// One item out of an archive, to Downloads/KeptBox.
  Future<SavedFile> saveEntry(Api api, Node archive, String path) async {
    final name = safeName(path.split('/').last);
    final dir = Directory('${(await temporary()).path}/files/${archive.id}-${archive.rev}-entries');
    await dir.create(recursive: true);
    final file = await api.downloadEntry(archive, path, File('${dir.path}/$name'));
    final at = await platform.invokeMethod<String>('saveToDownloads', {'path': file.path, 'name': name, 'mime': null});
    if (at == null) throw ApiError(0, 'save', t('Could not save the file on this phone.'));
    final saved = SavedFile(name, await file.length(), null, at, DateTime.now().millisecondsSinceEpoch);
    await SavedFiles.add(saved);
    return saved;
  }

  Future<void> shareFile(Api api, Node n) => shareFiles(api, [n]);

  /// Several files to another app at once (folders are left out: Android shares files). The phone's own
  /// copy goes when there is one, as for photos, and only the others are downloaded first (K813).
  Future<void> shareFiles(Api api, List<Node> nodes) async {
    final files = [for (final n in nodes.where((n) => !n.isDir)) XFile((await localCopy(n) ?? await fetch(api, n)).path, mimeType: n.mime)];
    if (files.isEmpty) return;
    await SharePlus.instance.share(ShareParams(files: files));
  }
}

/// Hands a file of the app's own to another app, through Android's chooser: a PDF reader, VLC, a
/// printer's app. False when no app on the phone opens it.
Future<bool> openOutside(File file, {String? mime}) async {
  try {
    // An APK goes to Android's installer; the first time Android asks to allow KeptBox to offer it.
    return await platform.invokeMethod<bool>('openFile', {'path': file.path, 'mime': mime, 'allowText': t('Allow KeptBox to install apps, then open the file again.')}) ?? false;
  } on MissingPluginException {
    return false; // not on a phone
  }
}

/// What was saved on this phone.
class SavedFile {
  SavedFile(this.name, this.size, this.mime, this.at, this.when);
  final String name, at; // at: where it is, a content address or a path
  final String? mime;
  final int size, when;
  Map<String, dynamic> toJson() => {'n': name, 's': size, 'm': mime, 'a': at, 'w': when};
  factory SavedFile.fromJson(Map<String, dynamic> j) => SavedFile(j['n'], j['s'], j['m'], j['a'], j['w']);
}

class SavedFiles {
  static const _key = 'saved-files', _keep = 300;

  static Future<List<SavedFile>> all() async {
    final p = await SharedPreferences.getInstance();
    return [for (final s in p.getStringList(_key) ?? <String>[]) SavedFile.fromJson(jsonDecode(s))];
  }

  static Future<void> _store(List<SavedFile> list) async {
    await (await SharedPreferences.getInstance()).setStringList(_key, [for (final f in list.take(_keep)) jsonEncode(f)]);
    Offline.instance.noteSaved([for (final f in list) Offline.savedKey(f.name, f.size)]);
  }

  /// The newest first, and a file saved again is one entry.
  static Future<void> add(SavedFile f) async => _store([f, ...(await all()).where((x) => x.at != f.at && x.name != f.name)]);

  static Future<void> forget(SavedFile f) async => _store([...(await all()).where((x) => x.at != f.at)]);

  /// Only the list: the files themselves are the person's, in Downloads.
  static Future<void> forgetAll() async {
    await (await SharedPreferences.getInstance()).remove(_key);
    Offline.instance.noteSaved([]);
  }

  /// Where the app can read it, to show it itself: its own file in Downloads, or a copy when Android
  /// will not give that. Null if the file is gone from the phone.
  static Future<String?> path(SavedFile f) {
    return platform.invokeMethod<String>('savedFile', {'at': f.at});
  }

  /// In another app. False if the file is gone from the phone.
  static Future<bool> open(SavedFile f) async => await platform.invokeMethod<bool>('openSaved', {'at': f.at, 'mime': f.mime}) ?? false;

  static Future<void> delete(SavedFile f) async {
    await platform.invokeMethod('deleteSaved', {'at': f.at});
    await forget(f);
  }
}
