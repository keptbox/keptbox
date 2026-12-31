import 'dart:math';
import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:flutter/services.dart' show MissingPluginException, PlatformException;
import 'package:path_provider/path_provider.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'album_state.dart';
import 'api.dart';
import 'package:keptbox_folders/keptbox_folders.dart';

import 'backup_log.dart';
import 'by_hand.dart';
import 'camera_backup.dart';
import 'data_limit.dart';
import 'folder_backup.dart';
import 'folder_clear.dart';
import 'going_up.dart';
import 'long_lists.dart';
import 'i18n.dart';
import 'native_cipher.dart' show nativeSha256;
import 'network_wait.dart';
import 'notify.dart';
import 'phone_albums.dart';
import 'phone_copies.dart';
import 'server_memory.dart';
import 'phone_folders.dart';
import 'patience.dart';
import 'phone.dart';
import 'photo_news.dart';
import 'pool.dart';
import 'shared_place.dart';
import 'run_lock.dart';
import 'transfers.dart';
import 'ui/widgets.dart' show formatCount, formatSize;
import 'vault.dart' show Dropper, Vault;
import 'vault_key.dart';
import 'waits.dart';
import 'week.dart';
import 'on_screen_timer.dart';

export 'run_lock.dart';

const _liveKey = 'camera-live';
const cameraRecentKey = 'camera-recent';
const cameraOldReceiptsKey = 'camera-old-receipts';
const _keep = 40; // files listed as sent
const _between = 250; // ms from one drawing of the pages to the next, while a backup goes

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

/// Why a backup that starts by itself rests to spare the battery: 'battery' when it is low, 'saver' when the phone's own
/// battery saver is on, or null. Tests put their own here.
Future<String?> Function() phoneRests = () async => (await phoneNow()).rests;

const _waitsCoolKey = 'backup-waits-cool';

/// Whether the last run stopped for the heat, so Android should look again until the phone has cooled.
Future<bool> waitsToCool() async => (await SharedPreferences.getInstance()).getBool(_waitsCoolKey) ?? false;

String? _trouble(BackupResult r) {
  if (r.stopped == 'hot') return null; // said by itself
  if (r.failed > 0) return t('{n} files could not be sent. They go again on the next run.', {'n': r.failed});
  return const {null, 'wifi', 'data', 'paused', 'permission', 'battery', 'saver'}.contains(r.stopped) ? null : stopText(r.stopped!);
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
  LiveBackup({this.total = 0, this.done = 0, this.sent = 0, this.failed = 0, this.name, this.speed = 0, this.looking = false, this.at = 0, this.bytes = 0, this.files = const [], this.where, this.inFolders = false, this.step = 0, this.steps = 0, this.checked = 0, this.expected = 0, this.found = 0, this.bytesTotal = 0, this.bytesDone = 0, this.away = false});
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
  final bool away; // the server does not answer: it tries again and again, and nothing goes meanwhile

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
  Map<String, dynamic> toJson() => {'t': total, 'd': done, 's': sent, 'f': failed, 'n': name, 'v': speed, 'l': looking, 'a': at, 'b': bytes, 'g': files, if (where != null) 'w': where, if (inFolders) 'fd': true, 'i': step, 'k': steps, 'c': checked, 'e': expected, 'o': found, 'bt': bytesTotal, 'bd': bytesDone, if (away) 'x': true};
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
        away: j['x'] ?? false,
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
  String? photoAlbums;
  bool noneChosen = false; // on, with no album to back up: nothing will ever go
  PhotoState? photoState;
  int folders = 0;
  int foldersNever = 0; // watched folders that never finished a backup: "all backed up" would be a lie (K1601)
  List<String> foldersBehind = const []; // their names; also those whose last run stopped before the end (K1702)
  List<WatchedFolder> cutFolders = const []; // those whose last run stopped before the end, to go on with
  bool get active => enabled || folders > 0;

  // What a wait is told from (waits.dart). Not known at first: nothing is claimed that was not asked.
  PhoneNow phoneIs = const PhoneNow(charging: true, wifi: false);
  static Future<PhoneNow> Function() askPhone = phoneNow; // tests put their own
  DateTime _askedPhone = DateTime(0);
  void asksPhoneAgain() => _askedPhone = DateTime(0); // a charger or Wi-Fi came or went
  BackupTiming? timing;
  DateTime? ranAt;
  bool chargerOnly = false;
  (DateTime, String)? job;
  List<WatchedFolder> watched = const [];

  /// Why nothing goes now though something is to go, or when it goes next. Null while it goes, when all is through, and
  /// when the person stopped it.
  Wait? get wait {
    if (live != null || !active) return null;
    final now = DateTime.now(), ended = last?.$2.stopped;
    if (enabled && !noneChosen) return photosWait(state: photoState, timing: timing, ranAt: ranAt, chargerOnly: chargerOnly, phone: phoneIs, job: job, ended: ended, now: now);
    if (ended != null && ended != 'paused') return photosWait(state: null, chargerOnly: false, phone: phoneIs, ended: ended, now: now);
    return null;
  }

  /// The watched folders that have something due and wait, each with why.
  List<(WatchedFolder, Wait)> get foldersWait {
    if (live != null) return const [];
    final now = DateTime.now();
    return [
      for (final f in watched)
        if (folderWait(f, phone: phoneIs, now: now) case final w? when w.why != Why.time && w.why != Why.soon) (f, w),
    ];
  }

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
    _poll ??= OnScreenTimer.periodic(const Duration(seconds: 2), (_) => refresh());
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
    timing = await loadCameraTiming();
    final ran = p.getInt(photosRanKey);
    ranAt = ran == null ? null : DateTime.fromMillisecondsSinceEpoch(ran);
    chargerOnly = p.getBool(chargingKey) ?? false;
    job = await jobNote();
    final chosen = p.getStringList(albumsKey);
    photoAlbums = chosen == null ? null : jsonEncode(chosen);
    noneChosen = chosen?.isEmpty ?? false;
    photoState = await loadPhotoState();
    watched = await watchedFolders();
    folders = watched.length;
    final behind = watched.where((f) => !f.paused && (f.lastRun == null || f.unfinished)).toList();
    foldersNever = behind.length;
    foldersBehind = [for (final f in behind) f.name];
    cutFolders = [for (final f in watched) if (!f.paused && f.unfinished) f];
    last = await loadLast();
    recent = _recent(p);
    // The page looks every second or so: a charger or Wi-Fi is seen soon enough every five.
    if (DateTime.now().difference(_askedPhone).inSeconds >= 5) {
      _askedPhone = DateTime.now();
      // Android may take its time, or never answer: the page does not wait for that.
      phoneIs = await askPhone().timeout(const Duration(seconds: 2), onTimeout: () => phoneIs);
    }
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
    final list = [for (final s in p.getStringList(cameraRecentKey) ?? <String>[]) SentFile.fromJson(jsonDecode(s))];
    // Names of what went into the vault were kept by builds before review F6: gone, now and here.
    if (list.any((f) => f.vault != null && f.name.isNotEmpty)) {
      final clean = [for (final f in list) f.vault != null ? SentFile('', f.size, f.at, vault: f.vault, failed: f.failed) : f];
      p.setStringList(cameraRecentKey, [for (final f in clean) jsonEncode(f)]);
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
    // What was asked for stays written down until the server has answered: the app may be ended while it waits (2026-12-21).
    final ask = _asking = Completer<bool>();
    final there = await Future.any([reaches().catchError((_) => false), ask.future]);
    if (me != _turn) return; // given up on meanwhile
    _asking = null;
    if (_pause || !there) {
      await _notNow(() => run(api, rootId, photosNow: photosNow || photos, phone: phone, folderPhone: folderPhone));
      return;
    }
    if (only.isNotEmpty) await p.remove(_foldersAskedKey);
    if (all) await p.remove(_askedKey);
    var elsewhere = false;
    final drawn = Stopwatch();
    Timer? later;
    void draw() {
      later?.cancel();
      later = null;
      drawn
        ..reset()
        ..start();
      if (me == _turn) notifyListeners();
    }
    keepRunningOnIOS(true);
    try {
      await BackupLog.add('run by the app: photos $photos, ${only.isNotEmpty ? '${only.length} folder(s) by their own button' : all ? 'by the button' : 'by itself'}');
      final result = await runHere(api, phone ?? RealPhone(), rootId, photos: photos, allFolders: all, only: only.isEmpty ? null : only, folderPhone: folderPhone, onScreen: true, stop: () => _pause || me != _turn, onLive: (l) {
        if (me != _turn) return;
        live = l;
        // Several parts end in one moment with many files at once: the pages are drawn a few times a second, not for each.
        final wait = drawn.isRunning ? _between - drawn.elapsedMilliseconds : 0;
        if (wait <= 0) {
          draw();
        } else {
          later ??= Timer(Duration(milliseconds: wait), draw);
        }
      });
      elsewhere = result.elsewhere;
      // Android is told what is left, or nothing would go on with it until the next photo.
      if (!elsewhere && me == _turn) await armBackup();
    } on ApiError catch (e) {
      if (me == _turn) await saveLast(BackupResult()..stopped = stopWord(e));
    } finally {
      later?.cancel();
      if (me == _turn) {
        keepRunningOnIOS(false);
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
      if (_again == null) unawaited(photosMeanwhile());
      _goAgain();
    }
  }

  /// Whether the server answers now. The app sets it; asked before a run looks at a single photo.
  Future<bool> Function() reaches = () async => true;
  void Function()? _owed;
  Completer<bool>? _asking; // Stop, or another press, does not wait for the answer

  // Away from the server nothing can go, so nothing is looked through either, and no notification says that something is
  // being got ready (the owner, 2026-12-14 and 21). What was asked for stays asked for, and begins when the server is
  // there again ([reached]), or by Android's own look if the app is closed meanwhile. Stopped while it asked, it does not.
  Future<void> _notNow(void Function() then) async {
    if (!_pause) {
      await BackupLog.add('the server cannot be reached: the backup begins when it can');
      await saveLast(BackupResult()..stopped = 'unreachable');
      await runEnds(null, soon: true);
    }
    // From here to the next await nothing comes between: Stop is either seen here, or finds nothing going on.
    final pressed = _pause && _again != null, stopped = _pause && _again == null;
    _runningHere = _runningAll = _pause = false;
    _late?.cancel();
    _late = null;
    live = null;
    if (!pressed && !stopped) {
      _owed = _again ?? then;
      _again = null;
    }
    if (stopped) {
      await runEnds(null);
      await _staysStopped(0);
    }
    await refresh();
    if (pressed) _goAgain();
  }

  Future<void> _staysStopped(int left) async {
    final stopped = BackupResult()..stopped = 'paused'..left = left;
    if (photoState?.open ?? false) await savePhotoState(stopped, DateTime.now());
    await foldersStopped();
    await saveLast(stopped);
  }

  /// The server is there again: what could not begin does.
  void reached() {
    final owed = _owed;
    _owed = null;
    owed?.call();
  }

  Future<void> _door = Future.value();

  /// A test that ended while a run was being decided leaves the door shut: nothing of it goes on any more.
  @visibleForTesting
  void forgetRuns() {
    _door = Future.value();
    _turn++;
    _runningHere = _runningAll = _pause = _resume = false;
    _again = _owed = null;
    live = null;
  }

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
    final resume = _resume && only.isEmpty && !all;
    if (resume) _resume = false;
    // A folder's press: that folder, and neither the photos nor the others. The button always runs.
    // Otherwise photos may wait for a charger, and each folder has its own say.
    final photos = only.isEmpty && enabled && (all || resume || ((photosNow || (photoState?.open ?? false) || (await photosDue(DateTime.now()) && await _somethingToSend(phone, rootId))) && !await waitsForCharger()));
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
      await _staysStopped(was == null || was.inFolders ? 0 : max(0, was.total - was.done));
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
    _again = _owed = null;
    _resume = false;
    _waiting?.cancel();
    _waiting = null;
    if (_runningHere) _pause = true; // at once: one that asks for the server may end while this writes
    final p = await SharedPreferences.getInstance();
    await p.setInt(_stoppedKey, DateTime.now().millisecondsSinceEpoch);
    await p.remove(_askedKey);
    await p.remove(_foldersAskedKey);
    await _tellStop();
    // One that waits for the server has no run: Android is told that nothing is to be tried again.
    if (!_runningHere && !RunLock.held(await lockFile())) await runEnds(null);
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
    if (!(_asking?.isCompleted ?? true)) _asking!.complete(false);
    notifyListeners();
    final lock = await lockFile();
    await File('${lock.path}.stop').create(recursive: true);
    if (_runningHere || live != null) _late ??= Timer(letGo, _giveUpOn);
  }

  /// Signed out: what goes on ends before what it knows is forgotten. Written down after that, what it sent
  /// would count as sent for whoever signs in next. A run of the background task is not of this side, and only its
  /// lock says that it goes on.
  Future<void> end() async {
    _again = _owed = null;
    _resume = false;
    _waiting?.cancel();
    _waiting = null;
    final File lock;
    try {
      lock = await lockFile();
    } on MissingPluginException {
      return; // not on a phone
    }
    if (!_runningHere && live == null && !RunLock.held(lock)) return;
    await _tellStop();
    for (var i = 0; i < 50 && (_runningHere || RunLock.held(lock)); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 100));
    }
    if (RunLock.held(lock)) RunLock.takeAway(lock);
  }

  bool get stopping => _pause && (_runningHere || live != null);

  /// Leaves one file of the run for the next one, also in the background task's run: only a file
  /// reaches that.
  Future<void> skip(String key) async {
    final lock = await lockFile();
    await File('${lock.path}.skip').writeAsString('$key\n', mode: FileMode.append, flush: true);
  }

  /// Whether opening the app is to begin a look at the photos: something changed, or was left (ADR 0089). Nothing is shown
  /// when it is not, and the server is not asked. A schedule has its own say.
  Future<bool> _somethingToSend(Phone? phone, String rootId) async {
    final state = photoState;
    if (state == null || await loadCameraTiming() != null) return true;
    final from = phone ?? RealPhone();
    if (state.stopped != null || state.left > 0 || state.failed > 0) {
      if (!waitsForWifi(state.stopped) || await from.onWifi()) return true;
    }
    final chosen = await from.chosenAlbums();
    return photosChanged(await _key(from, rootId, chosen), chosen);
  }

  static Future<String> _key(Phone phone, String rootId, Set<String>? chosen) async {
    final rules = await loadRules();
    return lookKey(rootId, chosen, await phone.albumDestinations(), videos: rules.videos, from: rules.from, anew: await looksAnew());
  }

  /// The key this phone seals with for the locked vault: null when it was not given one, or when the vault on the server is not
  /// the one it is for. What is sealed for a vault that was started over, nobody can open, and it looked backed up.
  static Future<Dropper?> _dropperOf(Api api, String rootId, Future<Dropper?> Function(String rootId)? load) async {
    final mine = await (load ?? (id) => DropperStore(id).load())(rootId);
    if (mine == null) return null;
    final Map<String, dynamic> v;
    try {
      v = await api.vault();
    } catch (_) {
      return mine; // the run finds out by itself what is wrong with the server
    }
    final header = v['header'];
    if (!v.containsKey('header') || header == null && v['app_only'] == true) return mine; // it does not say
    try {
      if (header is String && header.isNotEmpty && await mine.isFor(jsonDecode(header) as Map<String, dynamic>)) return mine;
    } on FormatException {
      // No vault this phone knows.
    }
    await BackupLog.add('the vault on the server is another one than this phone may back up into: that waits until it is opened here');
    return null;
  }

  /// What only the open vault can take: if there is anything to send, it waits for that and says so. It was written down as
  /// backed up, though nothing had gone.
  static Future<void> _leaveForOpen(Api api, FolderPhone phone, String rootId, List<WatchedFolder> folders, DateTime at, bool Function()? stop) async {
    for (final f in folders) {
      try {
        final look = await lookOver(phone, f, api: api, rootId: rootId, stop: stop);
        look.goes > 0 ? await foldersForOpen([f], true) : await foldersRan([f], at);
      } on ListingStopped {
        return;
      } on PlatformException {
        await foldersForOpen([f], true); // the phone does not open it now
      }
    }
  }

  /// Does a run and writes down how it goes, for the app and for the notification.
  /// [vault]: open on the screen: what goes into the vault is sealed with its own key then. Its page leaving it ([stop]) is not
  /// the person stopping the backup, and what is left goes on by itself.
  /// [since]: when the background task that wants it began. Stopped by the person after that, it does not begin.
  static Future<BackupResult> runHere(Api api, Phone phone, String rootId, {bool photos = true, bool allFolders = false, Set<String>? only, bool Function()? stop, void Function(LiveBackup)? onLive, FolderPhone? folderPhone, ClearingPhone? clearing, Future<Dropper?> Function(String rootId)? dropperFor, bool onScreen = false, DateTime? since, Vault? vault, void Function(String name)? onVaultFile}) async {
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
    // The battery: what starts by itself rests while it is low or being spared, as before it begins.
    String? rests;
    final asksBattery = !byHand && only == null;
    Future<void> feel() async {
      if (asksBattery && rests == null && (rests = await phoneRests()) != null) await BackupLog.add('backup rests: $rests');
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
    bool leftVault() => vault != null && (asked?.call() ?? false);
    stop = () => (asked?.call() ?? false) || lost || stopFile.existsSync() || hot || rests != null;
    final p = await SharedPreferences.getInstance();
    final started = DateTime.now();
    var said = DateTime.fromMillisecondsSinceEpoch(0);
    // The speed counts from when files began to go, not from the start: a look of minutes through thousands
    // of files made it seem slow, and the time left long (K1702).
    DateTime? sending, awaySince;
    BackupProgress? latest;
    void progress(BackupProgress now) {
      if (lost) return;
      latest = now;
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
        speed: seconds < 1 || awaySince != null ? 0 : now.bytes / seconds,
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
        away: awaySince != null,
      );
      onLive?.call(l);
      if (DateTime.now().difference(said).inMilliseconds < 1000) return; // not on every chunk
      said = DateTime.now();
      p.setString(_liveKey, jsonEncode(l));
      if (!now.looking && now.total > 0) {
        Notify.backupRunning(now.done, now.total, runningDetail(l), part: l.fraction);
      } else if (now.looking && now.where != null) {
        Notify.backupLooking(now.sealed ? t('Looking through folders') : lookingText(l), lookingDetail(l), part: l.lookedPart); // what it does, not "uploading" (K1701)
      }
    }

    // The server went away in the middle, or is there again: said at once, as nothing else is said meanwhile. That
    // time was no sending, and does not make the rest seem slow.
    void away(bool gone) {
      if (gone == (awaySince != null)) return;
      if (!gone) sending = sending?.add(DateTime.now().difference(awaySince!));
      awaySince = gone ? DateTime.now() : null;
      said = DateTime.fromMillisecondsSinceEpoch(0);
      if (latest ?? (gone ? BackupProgress() : null) case final now?) progress(now); // also before anything else was said
    }

    // What went in this run, before what the list had. Written about once a second, not for each of many small files.
    final news = <SentFile>[], listed = Stopwatch()..start();
    var written = <SentFile>[];
    void list() {
      if (news.isEmpty || listEquals(news, written)) return;
      listed.reset();
      final mine = {for (final f in written) jsonEncode(f)}, names = {for (final f in news) f.name};
      final others = (p.getStringList(cameraRecentKey) ?? <String>[]).where((s) {
        if (mine.contains(s)) return false;
        final old = SentFile.fromJson(jsonDecode(s));
        return !(old.failed && names.contains(old.name));
      });
      written = [...news];
      p.setStringList(cameraRecentKey, [for (final f in news) jsonEncode(f), ...others].take(_keep).toList());
    }

    // A file that failed is listed once, and leaves the list when it arrives after all.
    void note(SentFile f) {
      news
        ..removeWhere((old) => old.failed && old.name == f.name)
        ..insert(0, f);
      if (news.length > _keep) news.length = _keep;
      if (listed.elapsedMilliseconds >= 1000) list();
    }

    var bytes = 0;
    final memory = ServerMemory(api, rootId);
    void sent(String name, int size, String? id, String? node, [String? vault]) {
      bytes += size;
      memory.wrote();
      note(SentFile(name, size, DateTime.now().millisecondsSinceEpoch, id: id, node: node, vault: vault));
    }

    // The viewer opens the phone's own. The whole index is written each time, so not after every photo.
    final noted = <String, String>{};
    Future<void> seen() async {
      final all = {...noted};
      noted.clear();
      await PhoneCopies.instance.noteAll(all);
    }
    Future<void> onPhone(String node, String id) async {
      noted[node] = id;
      if (noted.length >= 200) await seen();
    }

    Future<void> cameraSent(String name, int size, String? id, String node) async {
      if (id != null) {
        await PhoneCopies.instance.writeReceipts({node: (asset: id, size: size)});
        await onPhone(node, id);
      }
      sent(name, size, id, node);
    }

    // On the server before: joined to the phone's own like one that was sent, but it is no news for the list.
    Future<void> cameraThere(int size, String id, String node) async {
      memory.wrote();
      await PhoneCopies.instance.writeReceipts({node: (asset: id, size: size)});
      await onPhone(node, id);
    }
    // No name: one for the vault, which says none outside it (review F6).
    void failed(String name) => note(SentFile(name, 0, DateTime.now().millisecondsSinceEpoch, failed: true, vault: name.isEmpty ? '' : null));

    // Every request of the run is given up when nothing is heard, and at once when it is to stop.
    return Patience.held(Patience(stop: () => stop!(), away: away), () async {
      var begun = false, goesOn = false;
      try {
        // Keep the old camera receipts before another backup rotates the recent list.
        if (!p.containsKey(cameraOldReceiptsKey)) {
          await p.setStringList(cameraOldReceiptsKey, [
            for (final f in _recent(p).reversed)
              if (!f.failed && f.vault == null && f.id != null && f.node != null)
                jsonEncode([f.node, f.id, f.size]),
          ]);
        }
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
        uploadsGoing.anew();
        await runBegins(lock.token, photos: photosGo, byHand: allFolders || only != null, onScreen: onScreen);
        final fromPhone = folderPhone ?? RealFolders(phone.onWifi);
        await memory.check(phone, fromPhone); // first: all that follows goes by what was written down
        final data = await loadMobileData(); // one for the photos and the folders: they share the limit (K7207)
        var result = BackupResult();
        if (photosGo) {
          try {
            await cameraQueue.forget();
            // Asked on the albums page: what the server no longer has is not taken for sent.
            final again = p.getBool(checkAgainKey) ?? false;
            if (again) {
              await lookAnew(); // also when this run is cut off
              await phone.markSent(await stillThere(api, await phone.sent(), await PhoneCopies.instance.assets()));
              await p.remove(checkAgainKey);
            }
            // Only what changed since a run that left nothing. The button looks at everything, and so does a run in the
            // background once a week, on the charger: a net under what the phone may not have said.
            final chosen = await phone.chosenAlbums(), key = await _key(phone, rootId, chosen);
            var news = await withMissed(await photoNews(key, chosen, whole: allFolders || again, week: !onScreen));
            // Edited since it went, a photo goes again.
            final all = await phone.sent(), sent = news.changed == null ? all : all.intersection(news.ids);
            if (sent.isNotEmpty) {
              final still = notEdited(sent, await lengthsSent(), await phone.sizes(sent.toList()));
              if (still.length < sent.length) await phone.markSent(all.difference(sent.difference(still)));
            }
            Future<BackupResult> go() async {
              final rules = await loadRules();
              // Edited since it went, an old one goes again too, for as long as it has not.
              final edited = rules.from == null ? const <String>{} : await editedSince(news.changed == null ? null : news.ids, phone.sizes);
              return runCameraBackup(api, phone, rootId, onQueue: (ids) async {
                if (holds()) await cameraQueue.write(ids.toSet());
              }, rules: rules, edited: edited, data: data, width: width, onProgress: progress, onSent: cameraSent, onThere: cameraThere, onFailed: failed, stop: stop, skip: skip, albumsToo: (found, places) => syncPhoneAlbums(api, rootId, [for (final f in found) if (SharedPlace.of(f.$3) == null) f], places), changed: news.changed);
            }
            result = await go();
            if (result.whole) {
              news = await photoNews(key, chosen, whole: true, week: false);
              result = await go();
            }
            // What was left is among what changed since the mark, which stays then. One that cannot be read is written down
            // instead: it may never go, and the mark would stand still for good.
            if (result.stopped == null && result.left == 0 && result.unread.isEmpty && result.ended.isEmpty && holds()) {
              await saveMissed(result.missed);
              await photosLooked(news, key);
            }
          } on Cancelled {
            result.stopped = 'paused';
          } finally {
            await seen();
            if (holds()) await cameraQueue.forget();
          }
        }
        if (!holds()) return BackupResult()..taken = true;
        if (result.stopped == 'paused') result.stopped = hot ? 'hot' : rests ?? 'paused'; // not the person: it goes on by itself
        for (final why in result.unread) {
          await BackupLog.add('an album could not be read on this phone, left for now: $why');
        }
        // Said on the page, not "it goes on by itself", which it would not (K1745).
        if (result.unread.isNotEmpty && result.stopped == null) result.stopped = 'unreadable';
        if (result.ended.isNotEmpty) result.stopped ??= 'unshared';
        if (photosGo) await savePhotoState(result, DateTime.now());
        if (photosGo && result.stopped == null && result.left == 0) await markPhotosRan(started); // a schedule counts from a run that finished
        // Waiting for Wi-Fi or for access to photos says nothing about the folders: they have their
        // own rules and their own permission.
        if (result.stopped == null || result.stopped == 'permission' || waitsForWifi(result.stopped) || result.stopped == 'unreadable' || result.stopped == 'unshared') {
          final at = DateTime.now(), wifi = await phone.onWifi();
          final charging = allFolders || only != null || await chargingNow();
          await knowCleared(api);
          // [only]: a folder's own Back up now, those folders and no other (K1701).
          final folders = (await watchedFolders()).where((f) => !f.paused && (only != null ? only.contains(f.uri) : allFolders || f.dueNow(at, charging: charging, wifi: wifi))).toList();
          final dropper = vault != null || !folders.any((f) => f.toVault) ? null : await _dropperOf(api, rootId, dropperFor);
          if (vault == null && dropper == null) await _leaveForOpen(api, fromPhone, rootId, [for (final f in folders) if (f.toVault) f], at, stop);
          if (vault == null && dropper == null) folders.removeWhere((f) => f.toVault);
          await foldersOpen(folders.where((f) => wifi || !f.wifiOnly));
          var other = BackupResult(), dropped = BackupResult();
          try {
            other = await runFolderBackup(api, fromPhone, rootId, folders, data: data, width: width, onProgress: progress, onSent: sent, onFailed: failed, stop: stop, skip: skip);
            // Those kept in the vault go too, sealed for it, if this phone was allowed to while it was open.
            if ((other.stopped == null || other.stopped == 'data') && folders.any((f) => f.toVault)) {
              dropped = vault != null
                  ? await runVaultFolders(vault, fromPhone, folders, data: data, onProgress: progress, onSent: sent, onFailed: failed, onFile: onVaultFile, stop: stop, skip: skip)
                  : await runDroppedFolders(api, fromPhone, rootId, dropper!, folders, await dropPlace(), data: data, onProgress: progress, onSent: sent, onFailed: failed, stop: stop, skip: skip);
            }
          } on Cancelled {
            other.stopped ??= 'paused';
          }
          if (!holds()) return BackupResult()..taken = true;
          final over = {...other.overIn, ...dropped.overIn};
          final stopped = other.stopped == 'data' ? dropped.stopped ?? 'data' : other.stopped ?? dropped.stopped;
          if (stopped == null || stopped == 'data') {
            // Only those with a file over the limit on mobile data are not through, and wait for Wi-Fi.
            await foldersRan(folders.where((f) => (wifi || !f.wifiOnly) && !over.contains(f.uri) && !other.endedIn.contains(f.uri)), at);
            await foldersCut(folders.where((f) => other.endedIn.contains(f.uri)), goOn: false);
            await foldersCut(folders.where((f) => over.contains(f.uri)), goOn: true, overAt: at);
            // What was sent long enough ago leaves the phone where that was chosen; as it is chosen now, not when this began.
            final through = {for (final f in folders) if ((wifi || !f.wifiOnly) && !other.endedIn.contains(f.uri)) f.uri};
            final leaving = clearing ?? (folderPhone == null ? const RealClearing() : null);
            for (final f in leaving == null ? const <WatchedFolder>[] : await watchedFolders()) {
              if (!through.contains(f.uri) || !f.clears || (stop?.call() ?? false) || !holds()) continue;
              try {
                final left = await clearSent(api, fromPhone, leaving!, rootId, f, stop: stop, gone: (files, bytes) => foldersCleared(f.uri, files, bytes));
                if (left.files > 0) await BackupLog.add('${left.files} files of ${f.name} left the phone, ${left.bytes >> 20} MB');
              } on Exception catch (e) {
                await BackupLog.error('removing after sending', e); // they stay, and are looked at after the next run
              }
            }
          } else {
            // Not through: they say so until a run goes to the end (K1702). Cut off by the line, Wi-Fi or the
            // heat they go on by themselves; stopped by the person, or refused by the server, at their time.
            await foldersCut(folders, goOn: hot || rests != null || stopped == 'wifi' || other.offline || dropped.offline || leftVault());
          }
          result
            ..sent += other.sent + dropped.sent
            ..failed += other.failed + dropped.failed
            ..waiting += other.waiting + dropped.waiting
            ..over += other.over + dropped.over
            ..offline = other.offline || dropped.offline
            ..stopped = stopped ?? (other.waiting + dropped.waiting > 0 ? 'wifi' : result.stopped);
          if (other.ended.isNotEmpty) result.stopped ??= 'unshared';
          if (result.over > 0 && result.stopped == 'wifi') result.stopped = 'data'; // the one the person can do something about
          if (result.stopped == 'paused') result.stopped = hot ? 'hot' : rests ?? 'paused';
        }
        await sayFolders(api, rootId);
        await memory.keep();
        if (!leftVault()) await saveLast(result);
        await BackupWeek.add(result.sent, bytes);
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
      } on ApiError catch (e) {
        goesOn = e.status == 0 || e.status == 503; // the line went while it looked: it goes on by itself, as one cut off later
        rethrow;
      } finally {
        alive.cancel();
        feeling.cancel();
        list();
        if (holds()) {
          if (begun) {
            // Broken off with no last word, as when the line went while it looked: what it said last would stay in the
            // notifications for good, as nothing else takes it away (2026-12-21).
            await runEnds(lock.token, soon: goesOn);
            await Notify.clear();
          }
          if (stopFile.existsSync()) stopFile.deleteSync();
          if (skipFile.existsSync()) skipFile.deleteSync();
          if (!goesOn) await p.remove(_goingKey);
          lock.release();
          await p.remove(_liveKey);
        } else if (begun) {
          // Taken over: what this run began on Android's side ends all the same, or what keeps the app alive for
          // it, and its "Getting the backup ready", stay (2026-12-20). Android ends only this run's own.
          await runEnds(lock.token);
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

/// A file on its way, by its name. One for the vault has none here: that is said nowhere outside it (review F6).
String fileText(String name) => name.isEmpty ? t('Into the vault') : name;

/// A run sending files, in a line: how much of how much, and how long it is still to take.
String runningDetail(LiveBackup l) {
  final size = l.bytesTotal > 0 ? t('{sent} of {total}', {'sent': formatSize(l.bytesThrough), 'total': formatSize(l.bytesTotal)}) : t('{n} sent', {'n': formatSize(l.bytes)});
  final left = l.left;
  return [size, if (l.away) waitText(const Wait(Why.server)) else if (left != null) leftText(left)].join(' · ');
}

/// "About 3 min left".
String leftText(Duration d) => d.inHours >= 1
    ? t('About {h} h {m} min left', {'h': d.inHours, 'm': d.inMinutes % 60})
    : d.inMinutes >= 1
        ? t('About {n} min left', {'n': d.inMinutes})
        : t('Less than a minute left');

/// Sends these photos of the phone now, by hand (the owner, 2026-12-20 and 22), as a backup run sends them: into their
/// album's place, with a receipt, so that they read as backed up and no run sends them again. It shows among the
/// transfers, which keep the app at work with its window closed. Never beside another run, which could send the same
/// photo as well: it waits for its turn, and for a server that is away. What to tell the person when they did not all
/// go, or null.
///
/// It is written down until it is over, and Android is told: the app swiped away in the middle, Android's background task
/// goes on with it, or the app when it is opened again ([goOnByHand]), from where each file had got to. [waits]: false
/// where nobody can wait long for the server; what is left then stays written down.
Future<String?> sendByHand(Api api, String rootId, List<({String asset, String album})> photos, {Phone? phone, String? name, Future<String> Function(File) sum = nativeSha256, bool waits = true, bool again = false}) async {
  if (photos.isEmpty) return null;
  final on = phone ?? handPhone(), left = {for (final p in photos) p.asset}, up = GoingUp.instance, all = Transfers.instance;
  final item = all.track(name ?? (photos.length == 1 ? t('Photo') : t('{count} photos and videos', {'count': formatCount(photos.length)})), 0);
  up.asked(left);
  final lock = RunLock(await lockFile()), hand = ByHand.instance;
  if (!again) await hand.addPhotos(photos);
  Timer? alive;
  var kept = false, told = false;
  final gone = <String>{}, since = Stopwatch()..start(); // off the list a few at a time: it is written whole
  Future<void> off() async {
    since.reset();
    final now = {...gone};
    gone.clear();
    await hand.dropPhotos(now);
  }

  try {
    while (!lock.take()) {
      if (item.cancelled) return t('Stopped');
      if (!item.turn) all.turnOf(item, waits: true);
      await Future<void>.delayed(handLooks);
    }
    if (item.turn) all.turnOf(item, waits: false);
    if (again) {
      // The one before it may have sent some of them, or all.
      final still = {for (final p in await hand.photos()) p.asset};
      left.retainAll(still);
      for (final asset in [...left]) {
        if (await on.isLocked(asset)) left.remove(asset); // put in the locked folder since: not into the library
      }
      if (left.isEmpty) return null;
    }
    uploadsGoing.anew();
    await runBegins(lock.token, photos: false, byHand: true, onScreen: false); // the transfers keep the app alive themselves
    told = true;
    var lost = false;
    alive = Timer.periodic(RunLock.beat, (_) => lost = lost || !lock.touch()); // it can take longer than a lock is believed
    final sizes = await on.sizes(left.toList()), total = sizes.values.fold(0, (a, b) => a + b);
    var before = 0; // what went in the rounds before this one
    Future<void> here(int size, String id, String node) async {
      left.remove(id);
      await PhoneCopies.instance.writeReceipts({node: (asset: id, size: size)});
      await PhoneCopies.instance.note(node, id); // the viewer opens the phone's own
      up.through(id);
      gone.add(id);
      if (since.elapsedMilliseconds > 2000) await off();
    }

    final width = await uploadWidth();
    for (;;) {
      var seen = 0;
      final res = await runCameraBackup(api, OnlyThese(on, {...left}, {for (final p in photos) p.album}), rootId,
          // Asked for by the person: on mobile data too, videos as well, however old.
          rules: MediaRules(photosOnData: true, videosOnData: true, layout: (await loadRules()).layout),
          width: width,
          stop: () => item.cancelled || lost || !lock.mine,
          sum: sum,
          onProgress: (now) {
            up.now({for (final f in now.files.values) f.key.substring(0, f.key.lastIndexOf('@')): f.fraction});
            seen = now.bytesDone;
            all.update(item, before + seen + now.files.values.fold(0, (a, f) => a + f.sent), total);
          },
          onSent: (name, size, id, node) async {
            if (id != null) await here(size, id, node);
          },
          onThere: here); // the server had it, from elsewhere: backed up all the same
      up.now({});
      before += seen;
      if (item.cancelled) return t('Stopped');
      if (res.stopped == 'unreachable' && !lost) {
        if (!waits) {
          kept = true;
          return waitText(const Wait(Why.server));
        }
        item.waiting = true;
        all.update(item, before, total);
        await untilOnline(stop: () => item.cancelled);
        item.waiting = false;
        continue;
      }
      if (res.stopped case final why?) return why == 'permission' ? t('Cannot read photos on this phone') : t('Could not upload it. Try again later.');
      if (left.isNotEmpty) return photos.length == 1 ? t('Could not upload it. Try again later.') : t('{n} could not be uploaded. Try again later.', {'n': formatCount(left.length)});
      return null;
    }
  } finally {
    alive?.cancel();
    gone.addAll(kept ? const {} : {for (final p in photos) p.asset});
    await off();
    // A backup that was cut off before this, and waits for its next try, keeps it.
    if (told) await runEnds(lock.token, soon: kept || ((await loadPhotoState())?.open ?? false));
    lock.release();
    if (told) {
      await armBackup();
      await photosMeanwhile();
    }
    up.forget(left); // those that went stay said as through, until the page has read it
    all.done(item);
  }
}

/// Puts photos of this phone into an album on the server: [known], which it has already, at once, and [photos] once they
/// are backed up. Written down until then, so an app that was closed in the middle still does it ([goOnByHand]).
Future<({int added, int skipped, String? why})> phoneToAlbum(Api api, String rootId, String album, List<({String asset, String album})> photos,
    {Set<String> known = const {}, void Function()? onAdded, Phone? phone, Future<String> Function(File) sum = nativeSha256}) async {
  final hand = ByHand.instance, all = {...known, for (final p in photos) p.asset};
  await hand.addForAlbum(all, album);
  var added = 0, skipped = 0;
  Future<void> into(Set<String> assets) async {
    final (a, s) = await _intoAlbums(api, assets);
    added += a;
    skipped += s;
    if (a > 0) onAdded?.call();
  }

  if (known.isNotEmpty) await into(known);
  if (photos.isEmpty) return (added: added, skipped: skipped, why: null);
  final sent = {for (final p in photos) p.asset};
  final why = await sendByHand(api, rootId, photos, phone: phone, sum: sum);
  // Given up: those that did not go are not put in by surprise when a backup sends them some day.
  if (why != null) {
    final there = await PhoneCopies.instance.assets();
    await hand.dropForAlbum(sent.where((a) => !there.containsKey(a)), album);
  }
  await into(sent);
  return (added: added, skipped: skipped, why: why);
}

/// Those of [assets] that wait for an album and are on the server go into it. How many did, and how many it would not
/// take. The server out of reach: they stay written down.
Future<(int, int)> _intoAlbums(Api api, Set<String> assets) async {
  final hand = ByHand.instance, waits = await hand.forAlbums(), there = await PhoneCopies.instance.assets();
  var added = 0, skipped = 0;
  for (final MapEntry(key: album, value: of) in waits.entries) {
    final ready = [for (final a in of) if (assets.contains(a) && there.containsKey(a)) a];
    for (var i = 0; i < ready.length; i += 500) {
      final some = ready.skip(i).take(500).toList();
      try {
        final (a, s) = await api.addToAlbum(album, [for (final id in some) there[id]!]);
        added += a;
        skipped += s;
      } on ApiError catch (e) {
        if (unreachable(e)) return (added, skipped);
        skipped += some.length; // the album is gone, or is not for this person any more
      }
      await hand.dropForAlbum(some, album);
    }
  }
  return (added, skipped);
}

bool _goingOn = false;

/// The photos that were on their way by hand when the app ended go on. Those already asked for in this process go
/// with that; [waits] as in [sendByHand].
Future<void> goOnByHand(Api api, String rootId, {bool waits = true, Phone? phone, Future<String> Function(File) sum = nativeSha256}) async {
  if (_goingOn) return;
  _goingOn = true;
  try {
    final photos = [for (final p in await ByHand.instance.photos()) if (!GoingUp.instance.waits(p.asset)) p];
    if (photos.isNotEmpty) {
      await BackupLog.add('${photos.length} photos sent by hand go on after the app had ended');
      final why = await sendByHand(api, rootId, photos, phone: phone, waits: waits, again: true, sum: sum);
      if (why != null) await BackupLog.add('photos sent by hand: $why');
    }
    // What was for an album goes into it now, unless it is still to be sent.
    final left = {for (final p in await ByHand.instance.photos()) p.asset}, wait = await ByHand.instance.forAlbums();
    if (wait.isNotEmpty) await _intoAlbums(api, {for (final of in wait.values) for (final a in of) if (!left.contains(a) && !GoingUp.instance.waits(a)) a});
  } on Exception catch (e) {
    await BackupLog.error('photos sent by hand', e);
  } finally {
    _goingOn = false;
  }
}

/// The phone photos are sent from by hand. Tests put their own here.
Phone Function() handPhone = RealPhone.new;

/// How often it looks whether the run before it is over.
Duration handLooks = const Duration(seconds: 2);
