import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:cryptography/cryptography.dart' show Sha256;
import 'package:flutter/services.dart' show MissingPluginException, PlatformException;
import 'package:flutter/widgets.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'backup_log.dart';
import 'by_hand.dart';
import 'notify.dart';
import 'native_cipher.dart' show nativeSha256;
import 'network_wait.dart';
import 'offline.dart';
import 'patience.dart';
import 'phone.dart' show onIOS;
import 'phone_copies.dart';
import 'phone_match.dart';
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

  /// Another run sends now, and this one goes after it.
  bool turn = false;

  /// It can stop and go on later. Not what another part of the app moves itself, as the vault does, nor
  /// what is read from another app, which is one stream that can be read once.
  bool canPause = false;
  Future<void> Function()? _again, _gone;
  void Function()? _waits; // told the first time it is
  String? _shareDirectory;
  Completer<void>? _resumed;
  Completer<void>? _downloadAbort;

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

  void turnOf(Transfer item, {required bool waits}) {
    item.turn = waits;
    if (!waits) item._begin();
    _changed();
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
    if (go == null || !items.contains(item)) return;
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
      if (queued > 0) return; // between two files: let go of now, it could not be asked for again out of sight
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
    var waited = 0;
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
          item._waits?.call();
          item._waits = null;
          // A server away for ten minutes may be so all night, and the app lives on without its window.
          await untilOnline(stop: () => item._stop, most: Duration(seconds: ++waited > 40 ? 60 : 15));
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
        item._again = () {
          final attempt = _attempt(item, work);
          final dir = item._shareDirectory;
          if (dir == null) return attempt;
          return _fetching[dir] = attempt.then((file) => file as File).whenComplete(() {
            _fetching.remove(dir);
          });
        };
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
  /// the new one takes another name. [gallery]: the phone's gallery is getting this very file as well.
  /// [waits] is told, once, that the server is out of reach. [there] hears which file it is on the server.
  Future<void> upload(Api api, File file, String parent, {required String name, bool removeAfter = false, bool replace = false, String? album, Future<String?>? gallery, void Function()? waits, Future<void> Function(String node)? there}) async {
    final chosen = await HandFile.of(file, parent, name, replace: replace, removeAfter: removeAfter, album: album, gallery: gallery);
    if (chosen == null) throw FileSystemException('not there', file.path);
    await _upload(api, chosen, waits: waits, told: there);
  }

  /// All of them, [width] at a time. They are written down before the first goes, and go on after the app has ended.
  Future<void> uploadAll(Api api, List<HandFile> files, int width) async {
    await ByHand.instance.noteFiles(files);
    final begun = <HandFile>{};
    try {
      await queue(files, width, (f) {
        begun.add(f);
        return _upload(api, f);
      });
    } finally {
      await ByHand.instance.dropFiles(files.where((f) => !begun.contains(f))); // taken back, or given up with one that failed
    }
  }

  bool _wentOn = false;

  /// The app has started: the files that were on their way when it ended go on, once.
  Future<void> goOn(Api api) async {
    if (_wentOn) return;
    _wentOn = true;
    final left = await ByHand.instance.files(), there = <HandFile>[], lost = <HandFile>[];
    for (final f in left) {
      (await f.stands() ? there : lost).add(f);
    }
    if (lost.isNotEmpty) {
      await BackupLog.add('${lost.length} uploads cannot go on: the phone has let go of their files');
      await ByHand.instance.dropFiles(lost);
    }
    if (there.isEmpty) return;
    await BackupLog.add('${there.length} uploads go on after the app had ended');
    try {
      await uploadAll(api, there, await uploadWidth());
    } catch (_) {
      // Nobody waits for them: the list says which failed.
    }
  }

  /// Signed out.
  void end() => _wentOn = false;

  /// Reads a file's sum; tests have no phone to ask.
  Future<String> Function(File) sum = nativeSha256;

  // This very file in its folder, if it is there: the server had all of it, and the app ended before it was taken off the list.
  Future<String?> _arrived(Api api, HandFile f) async {
    try {
      for (final c in await api.verifyContents([(sha256: await sum(File(f.path)), size: f.size)])) {
        if ((await api.node(c.id)).parentId == f.parent) return c.id;
      }
    } on ApiError catch (e) {
      if (unreachable(e)) rethrow;
    }
    return null;
  }

  Future<void> _upload(Api api, HandFile f, {void Function()? waits, Future<void> Function(String node)? told}) async {
    final file = File(f.path), item = Transfer(f.name, f.size, file: file)..canPause = true.._waits = waits;
    await ByHand.instance.noteFiles([f]);
    Future<void> away() async {
      await ByHand.instance.dropFiles([f]);
      if (item.cancelled && f.at != null) await api.dropUpload(f.at!); // kept for a pause or a retry that will not come
      await f.gallery; // it reads the same file
      if (f.removeAfter && await file.exists()) await file.delete();
    }

    try {
      await _start(item, () async {
        // There, and for an album: said to it, again after a break until it has heard.
        Future<void> there(String node) async {
          if (f.album case final album?) {
            f.node = node;
            await ByHand.instance.noteFiles([f]);
            await api.addToAlbum(album, [node]);
          }
          // One on the page of photos, not two.
          if (await f.gallery case final asset?) {
            await PhoneCopies.instance.writeReceipts({node: (asset: asset, size: f.size)});
            await PhoneCopies.instance.note(node, asset);
            PhoneMatch.instance.joined.value++;
          }
          await told?.call(node);
          arrived.value++;
        }

        if (f.node case final node?) return there(node);
        if (f.again && f.at != null) {
          if (await api.uploadAt(f.at!) == null) {
            if (await _arrived(api, f) case final node?) return there(node);
            f.at = null;
          }
          f.again = false;
        }
        // The server keeps what it got, so going on starts from there.
        final node = await api.upload(file, f.parent, name: f.name, onConflict: f.replace ? 'replace' : 'rename', mtime: f.mtime, resume: f.at, started: (at) {
          f.at = at;
          return ByHand.instance.noteFiles([f]);
        }, cancelled: () => item._stop, keep: () => item.paused && !item.cancelled, progress: (sent, total) {
          item.sent = sent;
          _moved();
        });
        await there(node);
      }, gone: away);
    } on Cancelled {
      // Stopped by hand: nothing to report.
    }
  }

  /// The same from anything that can be read in parts, such as a file another app shared. Its size may
  /// take a moment to learn, so it is listed before that.
  /// [after]: when it is there or was taken away, and its bytes are not needed again. Not after a failure: that can be tried again.
  Future<void> uploadData(Api api, UploadData data, String parent, {required String name, int? mtime, bool replace = false, Future<void> Function()? after}) async {
    final item = Transfer(name, 0);
    String? key, at; // the same file, shared again after the app had ended, goes on too; without a date it could be another
    try {
      await _start(item, () async {
        item.total = await data.length();
        if (mtime != null) key ??= '$parent $replace $mtime ${item.total} $name';
        if (key != null) at ??= await ByHand.instance.sharedAt(key!);
        await api.uploadData(data, parent, name: name, onConflict: replace ? 'replace' : 'rename', mtime: mtime, resume: at, started: (now) async {
          at = now;
          if (key != null) await ByHand.instance.noteShared(key!, now);
        }, cancelled: () => item.cancelled, progress: (sent, total) {
          item.sent = sent;
          _moved();
        });
        arrived.value++;
      }, gone: () async {
        if (key != null) await ByHand.instance.noteShared(key!, null);
        await after?.call();
        if (item.cancelled && at != null) await api.dropUpload(at!);
      });
    } on Cancelled {
      // Stopped by hand: nothing to report.
    }
  }

  final _fetching = <String, Future<File>>{};
  final _sharing = <Set<String>>{};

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
    await pruneShares(after: shareRetention);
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
        if (e is Directory && !e.path.split(Platform.pathSeparator).last.startsWith('out-') && (await e.stat()).modified.isBefore(old)) await e.delete(recursive: true);
      }
    } on FileSystemException {
      // Next time.
    } on MissingPluginException {
      // No app cache here.
    }
  }

  Future<void>? _shareSweep;

  Future<void> pruneShares({Duration after = const Duration(minutes: 10)}) =>
      _shareSweep ??= _pruneShares(after).whenComplete(() => _shareSweep = null);

  static const shareRetention = Duration(days: 1);

  static DateTime? shareHandedAt(String directory) {
    final used = File('$directory/used').statSync();
    return used.type == FileSystemEntityType.file ? used.modified : null;
  }

  bool shareInUse(String directory) => _sharing.any((batch) => batch.contains(directory)) ||
      items.any((item) => !item.failed && item._shareDirectory == directory);

  Future<void> _pruneShares(Duration after) async {
    try {
      final place = (await temporary()).path;
      final now = DateTime.now();
      for (final (dir, legacy) in [(Directory('$place/share-out'), false), (Directory('$place/files'), true)]) {
        if (!await dir.exists()) continue;
        await for (final e in dir.list(followLinks: false)) {
          if (e is! Directory || (legacy && !e.path.split(Platform.pathSeparator).last.startsWith('out-'))) continue;
          final handedAt = shareHandedAt(e.path);
          // A retry finishes by renaming the file inside this folder, which updates its date.
          final payload = Directory('${e.path}/file').statSync();
          final modified = handedAt ?? (payload.type == FileSystemEntityType.directory ? payload.modified : e.statSync().modified);
          if (modified.isBefore(now.subtract(handedAt == null ? after : shareRetention)) && !shareInUse(e.path)) {
            e.deleteSync(recursive: true);
          }
        }
      }
    } on FileSystemException {
      // Next time.
    } on MissingPluginException {
      // No app cache here.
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
    return _fetchTo(api, n, File('${dir.path}/${safeName(n.name)}'));
  }

  Future<void> _discardFailedFetch(Node n, String? shareDirectory) async {
    for (final old in items.where((x) => x.failed && x._shareDirectory == shareDirectory && x.node?.id == n.id && x.node?.rev == n.rev).toList()) {
      await _leave(old); // asked for again: this one takes its place
    }
  }

  Future<File> _fetchTo(Api api, Node n, File to, {String? shareDirectory, ValueChanged<int>? progress, bool Function()? shareCancelled}) async {
    if (await to.exists() && await to.length() == n.size) return to;
    if (shareDirectory == null) await _discardFailedFetch(n, null);
    if (shareCancelled?.call() ?? false) throw const Cancelled();
    final item = Transfer(n.name, n.size, up: false, node: n, api: api)
      ..canPause = true
      .._shareDirectory = shareDirectory;
    Future<void> dropParts() async {
      for (final f in [File('${to.path}.part'), File('${to.path}.part.tag')]) {
        if (await f.exists()) await f.delete();
      }
    }

    return _start(
      item,
      () async {
        final abort = shareDirectory == null ? null : Completer<void>();
        item._downloadAbort = abort;
        try {
          await to.parent.create(recursive: true);
          return await api.download(n, to, resume: true, cancelled: () => item._stop, abort: abort?.future, progress: (got) {
            item.sent = got;
            progress?.call(got);
            _moved();
          });
        } catch (e) {
          if (shareDirectory != null && (item.cancelled || !item.paused && !unreachable(e))) await dropParts();
          if (item.cancelled && shareDirectory != null) throw const Cancelled();
          rethrow;
        } finally {
          item._downloadAbort = null;
        }
      },
      // What came so far is kept for going on; once it is given up there is no use for it.
      gone: dropParts,
    );
  }

  /// Takes it away, whatever state it is in. One still going stops at its next chunk.
  void cancel(Transfer item) {
    item.cancelled = true;
    final abort = item._downloadAbort;
    if (abort != null && !abort.isCompleted) abort.complete();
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
    final saved = SavedFile.of(n, at);
    await SavedFiles.add(saved);
    return saved;
  }

  /// Where the person chooses, chosen first, with Android's own dialog: it comes in the background and
  /// goes there by itself. False if they went back.
  Future<bool> saveAs(Api api, Node n, {void Function()? started}) =>
      saveCopyAs(n, () => fetch(api, n), started: started);

  Future<bool> saveCopyAs(Node n, Future<File> Function() open, {void Function()? started}) async {
    final target = await platform.invokeMethod<String>('pickSaveTarget', {'name': safeName(n.name), 'mime': n.mime});
    if (target == null) return false;
    started?.call();
    final file = await open();
    await platform.invokeMethod('copyToTarget', {'path': file.path, 'target': target});
    await SavedFiles.add(SavedFile.of(n, target, chosenPlace: true));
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
      final target = await platform.invokeMethod<String>('copyInto', {'path': file.path, 'folder': place, 'name': safeName(n.name), 'mime': n.mime});
      if (target == null) throw ApiError(0, 'save', t('Could not save the file on this phone.'));
      await SavedFiles.add(SavedFile.of(n, target, chosenPlace: true));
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

  /// Prepares the files through Transfers and keeps the copies through Android's handoff.
  Future<void> share(Api api, List<Node> files, ValueChanged<double> progress, Future<void> Function(List<String>) send, {Future<void>? dismissed}) async {
    await pruneShares();
    final held = <String>{}, unhanded = <String>{}, paths = <String>[];
    var preparing = true, cancelled = false, handed = false;
    dismissed?.then((_) {
      if (!preparing) return;
      cancelled = true;
      for (final item in [...items]) {
        if (!item.failed && held.contains(item._shareDirectory)) cancel(item);
      }
    });
    void checkCancelled() {
      if (cancelled) throw const Cancelled();
    }

    _sharing.add(held);
    try {
      final root = Directory('${(await temporary()).path}/share-out');
      final saved = await SavedFiles.all(includeChosen: true);
      for (final n in files) {
        checkCancelled();
        final kept = Offline.instance.fileOf(n);
        if (kept != null && await kept.exists() && await kept.length() == n.size) {
          paths.add(kept.path);
        } else {
          // A directory per server, item, revision and route, even when the names are equal.
          final key = base64Url.encode((await Sha256().hash(utf8.encode(jsonEncode([api.base, n.id, n.rev, n.album])))).bytes);
          await root.create(recursive: true);
          checkCancelled();
          var dir = '${root.path}/$key';
          final name = safeName(n.name);
          // A second sheet must be able to stop its own download without stopping the first one's.
          // If Android removed a handed-off file, do not put new bytes at its old address.
          if (_sharing.any((batch) => batch != held && batch.contains(dir)) ||
              (shareHandedAt(dir) != null && File('$dir/file/$name').statSync().size != n.size)) {
            dir = root.createTempSync('$key-').path;
          }
          held.add(dir);
          if (shareHandedAt(dir) == null) unhanded.add(dir);
          final at = paths.length;
          final to = File('$dir/file/$name');
          final file = await (_fetching[dir] ??= () async {
            await _discardFailedFetch(n, dir);
            if (await to.exists() && await to.length() == n.size) return to;
            final line = Patience(stop: () => cancelled);
            if (await Patience.held(line, () => _savedForShare(api, n, saved, to, checkCancelled))) return to;
            return _fetchTo(api, n, to, shareDirectory: dir, shareCancelled: () => cancelled, progress: (got) {
              if (preparing && !cancelled && n.size > 0) progress((at + (got / n.size).clamp(0, 1)) / files.length);
            });
          }().whenComplete(() {
            _fetching.remove(dir);
          }));
          paths.add(file.path);
        }
        checkCancelled();
        progress(paths.length / files.length);
      }
      checkCancelled();
      // Record the handoff before giving Android any read grants. A failed handoff removes new copies.
      for (final dir in held) {
        File('$dir/used').writeAsStringSync('');
      }
      await send(paths);
      handed = true;
    } finally {
      preparing = false; // retry still updates Transfers after this share has ended
      _sharing.remove(held);
      if (!handed) {
        for (final dir in unhanded) {
          final copy = Directory(dir);
          if (!shareInUse(dir) && copy.existsSync()) copy.deleteSync(recursive: true);
        }
      }
    }
  }

  Future<bool> _savedForShare(Api api, Node n, List<SavedFile> saved, File to, VoidCallback checkCancelled) async {
    final candidates = saved.where((f) => f.matches(n));
    if (candidates.isEmpty) return false;
    try {
      final (hash, rev) = await api.sha256(n.id);
      if (rev != n.rev) return false;
      await to.parent.create(recursive: true);
      final part = File('${to.path}.part');
      for (final f in candidates) {
        checkCancelled();
        try {
          final copied = await platform.invokeMethod<String>('copySavedForShare', {'at': f.at, 'path': part.path, 'size': n.size});
          checkCancelled();
          if (copied == hash && await part.length() == n.size) {
            await part.rename(to.path);
            return true;
          }
        } on PlatformException {
          // This entry may have been moved or deleted.
        } finally {
          if (await part.exists()) await part.delete();
        }
      }
    } on ApiError {
      // A saved copy can only stand in for a file when its contents match.
    } on MissingPluginException {
      // No Android Downloads here.
    }
    return false;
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

/// How the place for what is saved on this phone is called: Android's Downloads, or on an iPhone the app's folder in Files.
({String place, String where, String said, String empty}) get savedIn => onIOS
    ? (place: t('Files app'), where: t('In the Files app'), said: t('Saved in the Files app, under KeptBox'), empty: t('What you save goes to the Files app, under KeptBox, and is listed here. It opens without a connection.'))
    : (place: t('Downloads'), where: t('In Downloads'), said: t('Saved in Downloads/KeptBox'), empty: t('What you save goes to Downloads/KeptBox, and is listed here. It opens without a connection.'));

/// What was saved on this phone.
class SavedFile {
  SavedFile(this.name, this.size, this.mime, this.at, this.when, {this.nodeId, this.rev, this.date, this.chosenPlace = false});
  factory SavedFile.of(Node n, String at, {bool chosenPlace = false}) => SavedFile(n.name, n.size, n.mime, at, DateTime.now().millisecondsSinceEpoch, nodeId: n.id, rev: n.rev, date: n.when.millisecondsSinceEpoch, chosenPlace: chosenPlace);
  final String name, at; // at: where it is, a content address or a path
  final String? mime;
  final int size, when;
  final String? nodeId;
  final int? rev, date;
  final bool chosenPlace;
  bool matches(Node n) => nodeId == null ? name == n.name && size == n.size : nodeId == n.id && rev == n.rev;
  Map<String, dynamic> toJson() => {'n': name, 's': size, 'm': mime, 'a': at, 'w': when, 'id': ?nodeId, 'r': ?rev, 'date': ?date, if (chosenPlace) 'chosen': true};
  factory SavedFile.fromJson(Map<String, dynamic> j) => SavedFile(j['n'], j['s'], j['m'], j['a'], j['w'], nodeId: j['id'], rev: j['r'], date: j['date'], chosenPlace: j['chosen'] == true);
}

class SavedFiles {
  static const _key = 'saved-files';
  static Future<void>? _writing;
  static final changes = ValueNotifier(0);

  /// Clean up only looks in Downloads. A chosen location can belong to another provider.
  static Future<List<SavedFile>> all({bool includeChosen = false}) async {
    final p = await SharedPreferences.getInstance();
    final entries = (p.getStringList(_key) ?? <String>[]).map((s) => SavedFile.fromJson(jsonDecode(s)));
    return [for (final f in entries) if (includeChosen || !f.chosenPlace) f];
  }

  static void _publish(List<SavedFile> list) {
    Offline.instance.noteSaved(
      [for (final f in list) if (f.nodeId == null) Offline.savedKey(f.name, f.size)],
      revisions: [for (final f in list) if (f.nodeId != null && f.rev != null) (f.nodeId!, f.rev!)],
    );
  }

  static Future<void> load() async => _publish(await all(includeChosen: true));

  static Future<void> _change(List<SavedFile> Function(List<SavedFile>) change) {
    final write = (_writing ?? Future<void>.value()).then((_) async {
      final list = change(await all(includeChosen: true));
      final prefs = await SharedPreferences.getInstance();
      final stored = list.isEmpty
          ? await prefs.remove(_key)
          : await prefs.setStringList(_key, [for (final f in list) jsonEncode(f)]);
      if (!stored) throw const FileSystemException('Could not remember saved files');
      _publish(list);
      changes.value++;
    });
    final pending = write.then<void>((_) {}, onError: (Object _, StackTrace _) {});
    _writing = pending;
    return write.whenComplete(() {
      if (identical(_writing, pending)) _writing = null;
    });
  }

  /// The newest first, with one entry per destination.
  static Future<void> add(SavedFile f) => _change((list) => [f, ...list.where((x) => x.at != f.at)]);

  static Future<void> forget(SavedFile f) => _change((list) => list.where((x) => x.at != f.at).toList());

  /// Only the list goes. The copies belong to the person who saved them.
  static Future<void> forgetAll() => _change((_) => []);

  /// Where the app can read it, to show it itself: its own file in Downloads, or a copy when Android
  /// will not give that. Null if the file is gone from the phone.
  static Future<String?> path(SavedFile f) {
    return platform.invokeMethod<String>('savedFile', {'at': f.at});
  }

  /// In another app. False if the file is gone from the phone.
  static Future<bool> open(SavedFile f) async => await platform.invokeMethod<bool>('openSaved', {'at': f.at, 'mime': f.mime}) ?? false;

  /// Whether it is gone from the phone. One that would not go stays in the list; where another file lies in its place by
  /// now, only the list lets go of it.
  static Future<bool> delete(SavedFile f) async {
    final said = await platform.invokeMethod<Object>('deleteSaved', {'at': f.at, 'size': f.size, 'when': f.when});
    if (said == 'stays') return false;
    await forget(f);
    return said != 'other';
  }
}
