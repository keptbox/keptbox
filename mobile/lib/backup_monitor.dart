import 'dart:math';
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

import 'backup_log.dart';
import 'camera_backup.dart';
import 'data_limit.dart';
import 'folder_backup.dart';
import 'i18n.dart';
import 'notify.dart';
import 'phone_albums.dart';
import 'phone_copies.dart';
import 'patience.dart';
import 'phone.dart';
import 'pool.dart';
import 'run_lock.dart';
import 'ui/widgets.dart' show formatCount, formatSize;
import 'vault.dart' show Dropper;
import 'vault_key.dart';

export 'run_lock.dart';

const _liveKey = 'camera-live', _recentKey = 'camera-recent';
const _keep = 40; // files listed as sent

/// Where a file is sealed for a locked vault, unsealed for as long as that takes. Not in the vault's
/// own folder, which goes when the vault locks: this runs in another isolate, whatever the vault does.
Future<Directory> Function() dropPlace = () async => Directory('${(await getTemporaryDirectory()).path}/vault-drop');

Future<File> Function() lockFile = () async => File('${(await getApplicationSupportDirectory()).path}/backup.lock');

/// Whether a backup that starts by itself waits while the phone is hot (K1039): off to start with.
const pauseHotKey = 'backup-pause-hot';

/// How hot the phone is: 0 fine, 1 too hot for what starts by itself, 2 too hot for anything. Tests put
/// their own here. Not knowing is no reason to stop.
Future<({int level, double celsius})> Function() phoneHeat = () async {
  try {
    return await Folders.heat();
  } catch (_) {
    return (level: 0, celsius: 0.0);
  }
};

const _waitsCoolKey = 'backup-waits-cool';

/// Whether the last run stopped for the heat, so Android should look again until the phone has cooled.
Future<bool> waitsToCool() async => (await SharedPreferences.getInstance()).getBool(_waitsCoolKey) ?? false;

String? _trouble(BackupResult r) {
  if (r.stopped == 'hot') return null; // said by itself
  if (r.failed > 0) return t('{n} files could not be sent. They go again on the next run.', {'n': r.failed});
  return const {null, 'wifi', 'data', 'paused', 'permission'}.contains(r.stopped) ? null : r.stopped;
}

/// A file that arrived.
class SentFile {
  SentFile(this.name, this.size, this.at, {this.id, this.node, this.vault, this.failed = false});
  final String name;
  final int size, at;
  final String? id; // the photo on the phone, for its small picture
  final String? node; // the file on the server, to open it
  final String? vault; // went into the vault, sealed: the vault's folder it is in ('' at the top)
  final bool failed;
  Map<String, dynamic> toJson() => {'n': name, 's': size, 'a': at, 'i': id, 'f': failed, if (node != null) 'd': node, if (vault != null) 'v': vault};
  factory SentFile.fromJson(Map<String, dynamic> j) => SentFile(j['n'], j['s'], j['a'], id: j['i'], node: j['d'], vault: j['v'], failed: j['f'] ?? false);
}

/// A run seen from outside, which may be going on in the background task: the two are
/// separate Dart worlds, and share only what is written down.
class LiveBackup {
  LiveBackup({this.total = 0, this.done = 0, this.sent = 0, this.failed = 0, this.name, this.speed = 0, this.looking = false, this.at = 0, this.bytes = 0, this.files = const [], this.where, this.inFolders = false, this.step = 0, this.steps = 0, this.checked = 0, this.expected = 0, this.found = 0, this.bytesTotal = 0, this.bytesDone = 0});
  final int total, done, sent, failed, at;
  final String? name;
  final double speed; // bytes a second
  final bool looking;
  final int bytes; // sent in this run
  final List<LiveFile> files; // on their way now
  // While looking (K1701): the album or folder, which of how many, files looked at of about how many, new ones.
  final String? where;
  final bool inFolders;
  final int step, steps, checked, expected, found;
  // How much in bytes (K1702): all that is to go (0: not known, as photos before each is opened), and what
  // is through of it, sent or there already.
  final int bytesTotal, bytesDone;

  /// What is through, with what the files on their way have sent so far.
  int get bytesThrough => bytesDone + files.fold(0, (a, f) => a + f.sent);

  /// How far the looking is, when there is something to go by: files looked at of those expected, or else
  /// albums or folders done of how many. Null: nothing to go by (a ring that turns).
  double? get lookedPart {
    if (expected > 0 && checked <= expected) return (checked / expected).clamp(0.0, .99); // past it: more than before
    if (steps > 1 && step > 0) return ((step - 1) / steps).clamp(0.0, .99);
    return null;
  }
  /// How far, counting the files on their way by how far each is: a few large videos would otherwise
  /// sit at 0% for minutes.
  double get fraction => bytesTotal > 0
      ? (bytesThrough / bytesTotal).clamp(0.0, 1.0) // by size: a few large videos weigh what they weigh
      : total == 0
          ? 0
          : ((done + files.fold(0.0, (a, f) => a + f.fraction)) / total).clamp(0.0, 1.0);
  Map<String, dynamic> toJson() => {'t': total, 'd': done, 's': sent, 'f': failed, 'n': name, 'v': speed, 'l': looking, 'a': at, 'b': bytes, 'g': files, if (where != null) 'w': where, if (inFolders) 'fd': true, 'i': step, 'k': steps, 'c': checked, 'e': expected, 'o': found, 'bt': bytesTotal, 'bd': bytesDone};
  factory LiveBackup.fromJson(Map<String, dynamic> j) => LiveBackup(
        total: j['t'],
        done: j['d'],
        sent: j['s'],
        failed: j['f'],
        name: j['n'],
        speed: (j['v'] as num).toDouble(),
        looking: j['l'],
        at: j['a'],
        bytes: j['b'] ?? 0,
        files: [for (final f in (j['g'] as List?) ?? const []) LiveFile.fromJson(f as List)],
        where: j['w'],
        inFolders: j['fd'] ?? false,
        step: j['i'] ?? 0,
        steps: j['k'] ?? 0,
        checked: j['c'] ?? 0,
        expected: j['e'] ?? 0,
        found: j['o'] ?? 0,
        bytesTotal: j['bt'] ?? 0,
        bytesDone: j['bd'] ?? 0,
      );

  /// About how long the rest takes: what is left of the files on their way, and the others at the
  /// average size of those seen so far. Null while there is nothing to go by.
  Duration? get left {
    if (speed <= 0 || total <= done) return null;
    if (bytesTotal > 0) return Duration(seconds: (max(0, bytesTotal - bytesThrough) / speed).round());
    final moving = files.fold(0, (a, f) => a + f.size), movingSent = files.fold(0, (a, f) => a + f.sent);
    final seen = done + files.length;
    if (seen == 0) return null;
    final average = (bytes - movingSent + moving) / seen;
    final rest = moving - movingSent + max(0, total - done - files.length) * average;
    return Duration(seconds: (rest / speed).round());
  }
}

/// What the app shows about camera backup, whoever is doing it.
class BackupMonitor extends ChangeNotifier {
  static final instance = BackupMonitor();
  static const _stale = Duration(seconds: 25); // a run that said nothing for this long has ended

  LiveBackup? live;
  (DateTime, BackupResult)? last;
  List<SentFile> recent = [];
  bool enabled = false; // photos and videos
  bool timed = false; // they go at set times, not as they come
  bool noneChosen = false; // on, with no album to back up: nothing will ever go
  PhotoState? photoState;
  int folders = 0;
  int foldersNever = 0; // watched folders that never finished a backup: "all backed up" would be a lie (K1601)
  List<String> foldersBehind = const []; // their names; also those whose last run stopped before the end (K1702)
  List<WatchedFolder> cutFolders = const []; // those whose last run stopped before the end, to go on with
  bool get active => enabled || folders > 0;
  bool _pause = false;
  @visibleForTesting
  bool holdForLook = false; // tool/look_test.dart draws a run that is not going on
  bool _runningHere = false;
  bool _runningAll = false; // the run going on is the button's, through all the folders
  bool _resume = false; // a folder's press stopped a run: it goes on after (K1701)
  Future<void> Function()? _again;
  Timer? _waiting;
  Timer? _poll;

  bool get running => live != null;

  static bool _fresh(LiveBackup l) => DateTime.now().millisecondsSinceEpoch - l.at < _stale.inMilliseconds;

  /// Keeps up with a run in the background while the app is on screen.
  void watch() {
    _poll ??= Timer.periodic(const Duration(seconds: 2), (_) => refresh());
    refresh();
  }

  bool get watching => _poll != null;

  void unwatch() {
    _poll?.cancel();
    _poll = null;
  }

  Future<void> refresh() async {
    final p = await SharedPreferences.getInstance();
    await p.reload();
    enabled = p.getBool(enabledKey) ?? false;
    timed = p.getString(cameraTimingKey) != null;
    noneChosen = (p.getStringList(albumsKey) ?? const ['all']).isEmpty;
    photoState = await loadPhotoState();
    final watched = await watchedFolders();
    folders = watched.length;
    final behind = watched.where((f) => !f.paused && (f.lastRun == null || f.unfinished)).toList();
    foldersNever = behind.length;
    foldersBehind = [for (final f in behind) f.name];
    cutFolders = [for (final f in watched) if (!f.paused && f.unfinished) f];
    last = await loadLast();
    recent = _recent(p);
    if (!_runningHere && !holdForLook) {
      final saved = p.getString(_liveKey);
      final found = saved == null ? null : LiveBackup.fromJson(jsonDecode(saved));
      final lock = await lockFile();
      // The lock says whether it lives, not how lately it spoke: without a network it has nothing to say for
      // minutes, and one that died with the app may have spoken a moment ago.
      live = RunLock.held(lock)
          ? found ?? LiveBackup(looking: true, at: DateTime.now().millisecondsSinceEpoch)
          : found != null && _fresh(found) && !RunLock.left(lock)
              ? found
              : null;
    }
    notifyListeners();
  }

  static List<SentFile> _recent(SharedPreferences p) {
    final list = [for (final s in p.getStringList(_recentKey) ?? <String>[]) SentFile.fromJson(jsonDecode(s))];
    // Names of what went into the vault were kept by builds before review F6: gone, now and here.
    if (list.any((f) => f.vault != null && f.name.isNotEmpty)) {
      final clean = [for (final f in list) f.vault != null ? SentFile('', f.size, f.at, vault: f.vault, failed: f.failed) : f];
      p.setStringList(_recentKey, [for (final f in clean) jsonEncode(f)]);
      return clean;
    }
    return list;
  }

  /// Starts a run now, unless one is going on. It stops after the file in hand when paused.
  /// [allFolders] is the button: it goes through the folders whatever their schedule says. [folder] is a
  /// folder's own Back up now (K1701): that folder alone, whatever its schedule, and nothing else. A press
  /// while something runs stops that run and goes at once; what it stopped goes on after. Presses are
  /// written down until their run starts, so leaving the app does not lose them (K1601).
  /// Photos on a schedule go when it says so, unless [photosNow] or the button asks for them.
  Future<void> run(Api api, String rootId, {bool allFolders = false, bool photosNow = false, Phone? phone, String? folder, @visibleForTesting FolderPhone? folderPhone}) async {
    // One at a time decides: the app's start and its first screen ask in the same moment, and each took the
    // other for a run that was to end.
    final before = _door, through = Completer<void>();
    _door = through.future;
    await before;
    final ({bool all, bool photos, Set<String> only, int me})? start;
    try {
      start = await _begin(api, rootId, allFolders, photosNow, phone, folder, folderPhone);
    } finally {
      through.complete();
    }
    if (start == null) return;
    final (:all, :photos, :only, :me) = start;
    final p = await SharedPreferences.getInstance();
    var elsewhere = false;
    try {
      await BackupLog.add('run by the app: photos $photos, ${only.isNotEmpty ? '${only.length} folder(s) by their own button' : all ? 'by the button' : 'by itself'}');
      final result = await runHere(api, phone ?? RealPhone(), rootId, photos: photos, allFolders: all, only: only.isEmpty ? null : only, folderPhone: folderPhone, onScreen: true, stop: () => _pause || me != _turn, onLive: (l) {
        if (me != _turn) return;
        live = l;
        notifyListeners();
      });
      elsewhere = result.elsewhere;
      // Android is told what is left, or nothing would go on with it until the next photo.
      if (!elsewhere && me == _turn) await armBackup();
    } on ApiError catch (e) {
      if (me == _turn) await saveLast(BackupResult()..stopped = e.message);
    } finally {
      if (me == _turn) {
        _runningHere = false;
        _runningAll = false;
        _pause = false;
        _late?.cancel();
        _late = null;
        live = null;
        await refresh();
      }
    }
    if (me != _turn) return; // given up on meanwhile: what comes after it is under way already
    if (elsewhere) {
      if (only.isNotEmpty) await p.setStringList(_foldersAskedKey, {...?p.getStringList(_foldersAskedKey), ...only}.toList());
      if (all) await p.setBool(_askedKey, true);
      _again = () => run(api, rootId, photosNow: photosNow, phone: phone, folderPhone: folderPhone);
      _waitForTheOtherRun();
    } else {
      // Another press came meanwhile, or what a folder's press stopped is to go on.
      if (_again == null && ((p.getStringList(_foldersAskedKey)?.isNotEmpty ?? false) || (p.getBool(_askedKey) ?? false) || _resume)) {
        _again = () => run(api, rootId, phone: phone, folderPhone: folderPhone);
      }
      _goAgain();
    }
  }

  Future<void> _door = Future.value();

  // Whether a run begins now, and which. Null: not now, or one is going on and this comes after it.
  Future<({bool all, bool photos, Set<String> only, int me})?> _begin(Api api, String rootId, bool allFolders, bool photosNow, Phone? phone, String? folder, FolderPhone? folderPhone) async {
    await refresh();
    final p = await SharedPreferences.getInstance();
    await _takeUpCut(p);
    if (allFolders) await p.setBool(_askedKey, true);
    if (folder != null) await p.setStringList(_foldersAskedKey, {...?p.getStringList(_foldersAskedKey), folder}.toList());
    if (_runningHere || live != null) {
      _again = () => run(api, rootId, photosNow: photosNow, phone: phone, folderPhone: folderPhone); // what was asked is read back then
      // A press stops what goes on, a long look through the photos most of all, and starts again at once
      // with what is chosen now; before, it waited behind it and seemed to do nothing for minutes (K1601).
      if (allFolders || folder != null) {
        // What a folder's press stops goes on after it: all the folders when that was the button's run,
        // the photos and what is due otherwise.
        if (folder != null && _runningAll) await p.setBool(_askedKey, true);
        if (folder != null) _resume = true;
        await _tellStop();
      }
      if (!_runningHere) _waitForTheOtherRun();
      return null;
    }
    final only = (p.getStringList(_foldersAskedKey) ?? const <String>[]).toSet();
    final all = only.isEmpty && (p.getBool(_askedKey) ?? false);
    if (only.isNotEmpty) await p.remove(_foldersAskedKey);
    if (all) await p.remove(_askedKey);
    final resume = _resume && only.isEmpty && !all;
    if (resume) _resume = false;
    // A folder's press: that folder, and neither the photos nor the others. The button always runs.
    // Otherwise photos may wait for a charger, and each folder has its own say.
    final photos = only.isEmpty && enabled && (all || resume || ((photosNow || (photoState?.open ?? false) || await photosDue(DateTime.now())) && !await waitsForCharger()));
    final charging = all || await chargingNow();
    if (only.isEmpty && !photos && !all) {
      final folders = await watchedFolders();
      // Asked only where it matters: what went over the limit on mobile data waits for it.
      final wifi = !folders.any((f) => f.overAt != null) || await (phone ?? RealPhone()).onWifi();
      if (!folders.any((f) => f.dueNow(DateTime.now(), charging: charging, wifi: wifi))) return null;
    }
    final me = ++_turn;
    _runningHere = true;
    _runningAll = all;
    _pause = false;
    _late?.cancel();
    _late = null;
    // Said at once, before anything is known; photos only when they are to go (K1702: "looking for new photos"
    // with photos off).
    live = LiveBackup(looking: true, inFolders: !photos, at: DateTime.now().millisecondsSinceEpoch);
    notifyListeners();
    return (all: all, photos: photos, only: only, me: me);
  }

  void _goAgain() {
    final next = _again;
    _again = null;
    next?.call();
  }

  int _turn = 0; // which run of this app counts: one that was given up on says nothing any more
  Timer? _late;

  /// How long a run may take to end after Stop, or after a press that is to go first. Then it is left behind.
  @visibleForTesting
  static Duration letGo = const Duration(seconds: 8);

  /// The run did not end: something it waits for says nothing, and may never. Its lock is taken away, so
  /// that it ends by itself when it wakes and writes nothing down, and what was asked for begins.
  Future<void> _giveUpOn() async {
    _late = null;
    await refresh();
    if (!_pause || (!_runningHere && live == null)) return;
    final p = await SharedPreferences.getInstance(), was = live, file = await lockFile();
    await BackupLog.add('the run did not end ${letGo.inSeconds} s after it was told to: left behind');
    RunLock.takeAway(file);
    _turn++;
    _runningHere = _runningAll = _pause = false;
    live = null;
    await p.remove(_liveKey);
    await p.remove(_goingKey);
    _waiting?.cancel();
    _waiting = null;
    final asked = _again != null || _resume || await askedBefore();
    if (!asked) {
      // Stop, and nothing else: it stays stopped, as one that ended in order.
      final left = was == null || was.inFolders ? 0 : max(0, was.total - was.done), stopped = BackupResult()..stopped = 'paused'..left = left;
      if (photoState?.open ?? false) await savePhotoState(stopped, DateTime.now());
      await foldersStopped();
      await saveLast(stopped);
      await File('${file.path}.stop').create(recursive: true); // for one in the background task, should it wake
    }
    await runEnds(null);
    await Notify.clear();
    await armBackup();
    await refresh();
    if (_again != null) _goAgain();
  }

  @visibleForTesting
  static Duration lookEvery = const Duration(seconds: 3);

  // Android's background task has it. It says nothing when it ends, so look.
  void _waitForTheOtherRun() {
    _waiting ??= Timer.periodic(lookEvery, (timer) async {
      await refresh();
      if (live != null) return;
      timer.cancel();
      _late?.cancel();
      _late = _waiting = null;
      _goAgain();
    });
  }

  static const _askedKey = 'backup-button-asked';
  static const _foldersAskedKey = 'backup-folders-asked'; // folders' own Back up now, not yet run (K1701)

  /// Whether Back up now was pressed and its run never started (the app was left meanwhile).
  static Future<bool> askedBefore() async {
    final p = await SharedPreferences.getInstance();
    await _takeUpCut(p);
    return (p.getBool(_askedKey) ?? false) || (p.getStringList(_foldersAskedKey)?.isNotEmpty ?? false);
  }

  static const _goingKey = 'backup-going-asked'; // what the run going on was asked for: '' for all, or folders

  /// A run someone asked for, and that died with the app: it is asked for again, as it was.
  static Future<void> _takeUpCut(SharedPreferences p) async {
    await p.reload();
    final cut = p.getStringList(_goingKey);
    if (cut == null || RunLock.held(await lockFile())) return;
    await p.remove(_goingKey);
    if (cut.contains('')) {
      await p.setBool(_askedKey, true);
    } else {
      await p.setStringList(_foldersAskedKey, {...?p.getStringList(_foldersAskedKey), ...cut}.toList());
    }
  }

  /// What was asked for and has not been done, for the background task to do: all, or those folders.
  /// [take]: it is being done now, and is no longer asked for.
  static Future<({bool all, Set<String>? only})> asked({bool take = false}) async {
    final p = await SharedPreferences.getInstance();
    await _takeUpCut(p);
    if (RunLock.held(await lockFile())) return (all: false, only: null); // the one going on sees to it
    final only = (p.getStringList(_foldersAskedKey) ?? const <String>[]).toSet(), all = only.isEmpty && (p.getBool(_askedKey) ?? false);
    if (take && only.isNotEmpty) await p.remove(_foldersAskedKey);
    if (take && all) await p.remove(_askedKey);
    return (all: all, only: only.isEmpty ? null : only);
  }

  /// The app is looked at again: a run that was cut off goes on at once, not at Android's next check.
  Future<void> goOn(Api api, String rootId) async {
    await refresh();
    if (running) return;
    final cut = (enabled && (photoState?.open ?? false)) || (await watchedFolders()).any((f) => f.goesOn && !f.paused);
    if (cut || await askedBefore()) await run(api, rootId);
  }

  /// Stops a run, also the one Android's background task is doing, which is another isolate: only a
  /// file reaches that.
  /// It stays stopped: what waited for its turn behind it, or was asked for before, is off too.
  Future<void> pause() async {
    _again = null;
    _resume = false;
    _waiting?.cancel();
    _waiting = null;
    final p = await SharedPreferences.getInstance();
    await p.setInt(_stoppedKey, DateTime.now().millisecondsSinceEpoch);
    await p.remove(_askedKey);
    await p.remove(_foldersAskedKey);
    await _tellStop();
  }

  static const _stoppedKey = 'backup-stopped-at';

  /// Whether the person pressed Stop after [when]. A task of Android's that waits for the server has no run yet
  /// that Stop could reach.
  static Future<bool> stoppedSince(DateTime when) async {
    final p = await SharedPreferences.getInstance();
    await p.reload();
    return (p.getInt(_stoppedKey) ?? 0) >= when.millisecondsSinceEpoch;
  }

  Future<void> _tellStop() async {
    _pause = true;
    notifyListeners();
    final lock = await lockFile();
    await File('${lock.path}.stop').create(recursive: true);
    if (_runningHere || live != null) _late ??= Timer(letGo, _giveUpOn);
  }

  /// Signed out: what goes on ends before what it knows is forgotten. Written down after that, what it sent
  /// would count as sent for whoever signs in next.
  Future<void> end() async {
    _again = null;
    _resume = false;
    _waiting?.cancel();
    _waiting = null;
    if (!_runningHere && live == null) return;
    await _tellStop();
    for (var i = 0; i < 50 && _runningHere; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
  }

  bool get stopping => _pause && (_runningHere || live != null);

  /// Leaves one file of the run for the next one, also in the background task's run: only a file
  /// reaches that.
  Future<void> skip(String key) async {
    final lock = await lockFile();
    await File('${lock.path}.skip').writeAsString('$key\n', mode: FileMode.append, flush: true);
  }

  /// Does a run and writes down how it goes, for the app and for the notification.
  /// [since]: when the background task that wants it began. Stopped by the person after that, it does not begin.
  static Future<BackupResult> runHere(Api api, Phone phone, String rootId, {bool photos = true, bool allFolders = false, Set<String>? only, bool Function()? stop, void Function(LiveBackup)? onLive, FolderPhone? folderPhone, Future<Dropper?> Function(String rootId)? dropperFor, bool onScreen = false, DateTime? since}) async {
    final file = await lockFile();
    final lock = RunLock(file);
    if (!lock.take()) return BackupResult()..elsewhere = true;
    // Another run has the lock now, as when this one slept for an hour: it ends, and writes nothing down.
    var lost = false;
    bool holds() => !lost && !(lost = !lock.mine);
    // Heat: far too hot, everything stops. Only hot: what starts by itself stops too when the person chose
    // so in More settings (off to start with, K1039); what they started goes on, and they are told.
    final byHand = allFolders;
    final pauseHot = (await SharedPreferences.getInstance()).getBool(pauseHotKey) ?? false;
    var hot = false, toldWarm = false;
    Future<void> feel() async {
      final now = await phoneHeat();
      if (now.level >= (pauseHot && !byHand ? 1 : 2)) {
        if (!hot) await BackupLog.add('backup stops: ${now.celsius} C, level ${now.level}');
        hot = true;
      } else if (now.level == 1 && !toldWarm && pauseHot) {
        toldWarm = true;
        await BackupLog.add('hot, ${now.celsius} C, but the person started this run');
        await Notify.warm(now.celsius);
      }
    }
    final stopFile = File('${file.path}.stop'), skipFile = File('${file.path}.skip');
    if (stopFile.existsSync()) stopFile.deleteSync(); // from a run before this one
    if (skipFile.existsSync()) skipFile.deleteSync();
    // After the file of Stop is gone: pressed before that it is written down, and after it the file is new.
    if (since != null && await stoppedSince(since)) {
      lock.release();
      return BackupResult()..stopped = 'paused';
    }
    var skipped = <String>{}, skipRead = 0;
    bool skip(String key) {
      final now = DateTime.now().millisecondsSinceEpoch;
      if (now - skipRead > 700) { // asked for every part of every file: not every time from the disk
        skipRead = now;
        skipped = skipFile.existsSync() ? skipFile.readAsLinesSync().toSet() : {};
      }
      return skipped.contains(key);
    }
    final alive = Timer.periodic(RunLock.beat, (_) => lost = lost || !lock.touch());
    final feeling = Timer.periodic(const Duration(seconds: 20), (_) => feel());
    final asked = stop;
    stop = () => (asked?.call() ?? false) || lost || stopFile.existsSync() || hot;
    final p = await SharedPreferences.getInstance();
    final started = DateTime.now();
    var said = DateTime.fromMillisecondsSinceEpoch(0);
    // The speed counts from when files began to go, not from the start: a look of minutes through thousands
    // of files made it seem slow, and the time left long (K1702).
    DateTime? sending;
    void progress(BackupProgress now) {
      if (lost) return;
      if (now.looking) {
        sending = null;
      } else {
        sending ??= DateTime.now();
      }
      final seconds = sending == null ? 0 : DateTime.now().difference(sending!).inMilliseconds / 1000;
      final l = LiveBackup(
        total: now.total,
        done: now.done,
        sent: now.sent,
        failed: now.failed,
        name: now.name,
        speed: seconds < 1 ? 0 : now.bytes / seconds,
        looking: now.looking,
        at: DateTime.now().millisecondsSinceEpoch,
        bytes: now.bytes,
        files: [for (final f in now.files.values) LiveFile(f.key, f.name, f.size, sent: f.sent, started: f.started)],
        where: now.where,
        inFolders: now.inFolders,
        step: now.step,
        steps: now.steps,
        checked: now.checked,
        expected: now.expected,
        found: now.found,
        bytesTotal: now.bytesTotal,
        bytesDone: now.bytesDone,
      );
      onLive?.call(l);
      if (DateTime.now().difference(said).inMilliseconds < 1000) return; // not on every chunk
      said = DateTime.now();
      p.setString(_liveKey, jsonEncode(l));
      if (!now.looking && now.total > 0) {
        Notify.backupRunning(now.done, now.total, runningDetail(l), part: l.fraction);
      } else if (now.looking && now.where != null) {
        Notify.backupLooking(lookingText(l), lookingDetail(l), part: l.lookedPart); // what it does, not "uploading" (K1701)
      }
    }

    // A file that failed is listed once, and leaves the list when it arrives after all.
    void note(SentFile f) {
      final others = (p.getStringList(_recentKey) ?? <String>[]).where((s) {
        final old = SentFile.fromJson(jsonDecode(s));
        return !(old.failed && old.name == f.name);
      });
      p.setStringList(_recentKey, [jsonEncode(f), ...others].take(_keep).toList());
    }

    void sent(String name, int size, String? id, String? node, [String? vault]) {
      note(SentFile(name, size, DateTime.now().millisecondsSinceEpoch, id: id, node: node, vault: vault));
      if (id != null && node != null) PhoneCopies.instance.note(node, id); // the viewer opens the phone's own
    }
    // No name: one for the vault, which says none outside it (review F6).
    void failed(String name) => note(SentFile(name, 0, DateTime.now().millisecondsSinceEpoch, failed: true, vault: name.isEmpty ? '' : null));

    // Every request of the run is given up when nothing is heard, and at once when it is to stop.
    return Patience.held(Patience(stop: () => stop!()), () async {
      var begun = false, goesOn = false;
      try {
        final cameraOn = p.getBool(enabledKey) ?? false;
        final width = await uploadWidth();
        final photosGo = photos && cameraOn;
        await feel();
        if (hot) {
          final waits = BackupResult()..stopped = 'hot';
          if (photosGo) await savePhotoState(waits, DateTime.now());
          await saveLast(waits);
          await p.setBool(_waitsCoolKey, true);
          await Notify.tooHot();
          return waits;
        }
        // Written down before anything goes, and told to Android: a run that is cut off says nothing, and must
        // go on all the same.
        if (allFolders || only != null) await p.setStringList(_goingKey, only?.toList() ?? const ['']);
        if (photosGo) await markRunOpen(started);
        begun = true;
        await runBegins(lock.token, photos: photosGo, byHand: allFolders || only != null, onScreen: onScreen);
        final data = await loadMobileData(); // one for the photos and the folders: they share the limit (K7207)
        var result = BackupResult();
        if (photosGo) {
          try {
            result = await runCameraBackup(api, phone, rootId, rules: await loadRules(), data: data, width: width, onProgress: progress, onSent: sent, onFailed: failed, stop: stop, skip: skip, albumsToo: (found, places) => syncPhoneAlbums(api, rootId, found, places));
          } on Cancelled {
            result.stopped = 'paused';
          }
        }
        if (!holds()) return BackupResult()..taken = true;
        if (hot && result.stopped == 'paused') result.stopped = 'hot'; // not the person: it goes on by itself
        for (final why in result.unread) {
          await BackupLog.add('an album could not be read on this phone, left for now: $why');
        }
        // Said on the page, not "it goes on by itself", which it would not (K1745).
        if (result.unread.isNotEmpty && result.stopped == null) result.stopped = 'unreadable';
        if (photosGo) await savePhotoState(result, DateTime.now());
        if (photosGo && result.stopped == null && result.left == 0) await markPhotosRan(started); // a schedule counts from a run that finished
        // Waiting for Wi-Fi or for access to photos says nothing about the folders: they have their
        // own rules and their own permission.
        if (result.stopped == null || result.stopped == 'permission' || waitsForWifi(result.stopped) || result.stopped == 'unreadable') {
          final at = DateTime.now(), wifi = await phone.onWifi();
          final charging = allFolders || only != null || await chargingNow();
          // [only]: a folder's own Back up now, those folders and no other (K1701).
          final folders = (await watchedFolders()).where((f) => !f.paused && (only != null ? only.contains(f.uri) : allFolders || f.dueNow(at, charging: charging, wifi: wifi))).toList();
          await foldersOpen(folders.where((f) => wifi || !f.wifiOnly));
          final fromPhone = folderPhone ?? RealFolders(phone.onWifi);
          var other = BackupResult(), dropped = BackupResult();
          try {
            other = await runFolderBackup(api, fromPhone, rootId, folders, data: data, width: width, onProgress: progress, onSent: sent, onFailed: failed, stop: stop, skip: skip);
            // Those kept in the vault go too, sealed for it, if this phone was allowed to while it was open.
            if ((other.stopped == null || other.stopped == 'data') && folders.any((f) => f.toVault)) {
              final dropper = await (dropperFor ?? (id) => DropperStore(id).load())(rootId);
              if (dropper != null) dropped = await runDroppedFolders(api, fromPhone, rootId, dropper, folders, await dropPlace(), data: data, onProgress: progress, onSent: sent, onFailed: failed, stop: stop);
            }
          } on Cancelled {
            other.stopped ??= 'paused';
          }
          if (!holds()) return BackupResult()..taken = true;
          final over = {...other.overIn, ...dropped.overIn};
          final stopped = other.stopped == 'data' ? dropped.stopped ?? 'data' : other.stopped ?? dropped.stopped;
          if (stopped == null || stopped == 'data') {
            // Only those with a file over the limit on mobile data are not through, and wait for Wi-Fi.
            await foldersRan(folders.where((f) => (wifi || !f.wifiOnly) && !over.contains(f.uri)), at);
            await foldersCut(folders.where((f) => over.contains(f.uri)), goOn: true, overAt: at);
          } else {
            // Not through: they say so until a run goes to the end (K1702). Cut off by the line, Wi-Fi or the
            // heat they go on by themselves; stopped by the person, or refused by the server, at their time.
            await foldersCut(folders, goOn: hot || stopped == 'wifi' || other.offline || dropped.offline);
          }
          result
            ..sent += other.sent + dropped.sent
            ..failed += other.failed + dropped.failed
            ..waiting += other.waiting + dropped.waiting
            ..over += other.over + dropped.over
            ..offline = other.offline || dropped.offline
            ..stopped = stopped ?? (other.waiting + dropped.waiting > 0 ? 'wifi' : result.stopped);
          if (result.over > 0 && result.stopped == 'wifi') result.stopped = 'data'; // the one the person can do something about
          if (hot && result.stopped == 'paused') result.stopped = 'hot';
        }
        await saveLast(result);
        await noteWaitsWifi(result);
        await p.setBool(_waitsCoolKey, result.stopped == 'hot');
        goesOn = result.offline; // what was asked for by hand stays asked for
        await runEnds(lock.token, soon: goesOn); // before the last word: what keeps the app alive takes its own notification with it
        begun = false;
        if (result.stopped == 'hot') {
          await Notify.tooHot();
        } else if (result.stopped == 'data' && result.failed == 0 && await tellDataLimit()) {
          await Notify.dataLimit(result.over);
        } else {
          await Notify.backupDone(result.sent, trouble: _trouble(result));
        }
        return result;
      } finally {
        alive.cancel();
        feeling.cancel();
        if (holds()) {
          if (begun) await runEnds(lock.token);
          if (stopFile.existsSync()) stopFile.deleteSync();
          if (skipFile.existsSync()) skipFile.deleteSync();
          if (!goesOn) await p.remove(_goingKey);
          lock.release();
          await p.remove(_liveKey);
        }
      }
    });
  }
}

/// What a run that is still looking says (K1701): where, in few words; how far goes in [lookingDetail], on
/// a line of its own, or both were cut at a phone's width (K1702).
String lookingText(LiveBackup l) {
  final where = l.where;
  if (where == null) return l.inFolders ? t('Looking through folders') : t('Looking for new photos');
  if (!l.inFolders && l.steps > 1) return t('Looking through {album} ({i} of {n})', {'album': where, 'i': l.step, 'n': l.steps});
  return t('Looking through {album}', {'album': where});
}

/// How far the look is: files looked at, of about how many when known, and how many are new.
String lookingDetail(LiveBackup l) {
  final n = formatCount(l.checked), news = t('{n} new', {'n': formatCount(l.found)});
  // "About" those sent before; once past them the folder has more than then, and the count alone is true.
  final files = l.expected > 0 && l.checked <= l.expected ? t('{n} of about {total} files', {'n': n, 'total': formatCount(l.expected)}) : t('{n} files', {'n': n});
  return [if (l.inFolders && l.steps > 1) t('Folder {i} of {n}', {'i': l.step, 'n': l.steps}), files, news].join(' · ');
}

/// A run sending files, in a line: how much of how much, and how long it is still to take.
String runningDetail(LiveBackup l) {
  final size = l.bytesTotal > 0 ? t('{sent} of {total}', {'sent': formatSize(l.bytesThrough), 'total': formatSize(l.bytesTotal)}) : t('{n} sent', {'n': formatSize(l.bytes)});
  final left = l.left;
  return [size, if (left != null) leftText(left)].join(' · ');
}

/// "About 3 min left".
String leftText(Duration d) => d.inHours >= 1
    ? t('About {h} h {m} min left', {'h': d.inHours, 'm': d.inMinutes % 60})
    : d.inMinutes >= 1
        ? t('About {n} min left', {'n': d.inMinutes})
        : t('Less than a minute left');
