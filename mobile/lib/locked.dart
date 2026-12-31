import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter/widgets.dart';
import 'package:keptbox_folders/keptbox_folders.dart' show Folders;
import 'package:photo_manager/photo_manager.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'audio.dart';
import 'backup_monitor.dart' show BackupMonitor;
import 'camera_backup.dart' show cameraFolder, folderAt, LiveFile;
import 'free_up_core.dart' show FreeUp;
import 'i18n.dart';
import 'locked_phone.dart';
import 'native_cipher.dart' show nativeSha256;
import 'network_wait.dart';
import 'offline.dart';
import 'phone.dart' show RealPhone, loadRules, forgetPhoneFiles, namelessShortcuts, phoneFile;
import 'phone_delete.dart' show PhoneDelete;
import 'phone_media.dart' show PhoneFolder, PhoneLibrary, PhonePhoto, PhotoStatus;
import 'phone_question.dart';
import 'phone_words.dart';
import 'pool.dart';
import 'settings_now.dart';
import 'share_in.dart' show platform;
import 'shared_place.dart' show ownPlace;
import 'transfers.dart';
import 'ui/widgets.dart';
import 'went_wrong.dart';

// The locked folder on the phone (ADR 0064): the door to it, and putting photos and videos in.

/// The photos of this phone's gallery that were put into the locked folder: the phone's file, and which locked file it
/// is. Its gallery copy goes with Android's consent, which can be refused: meanwhile no
/// backup sends it to where everyone sees it, and asked for again it is only taken off the phone.
class LockedAssets {
  static const _key = 'locked-assets';

  static Future<SharedPreferences> get _prefs async {
    final p = await SharedPreferences.getInstance();
    await p.reload(); // the background backup reads what the app wrote
    return p;
  }

  /// Which state of the phone's file it was: once edited it is another photo, and is backed up as such.
  static Future<String> Function(String asset) versionOf = (asset) async {
    try {
      return '${(await AssetEntity.fromId(asset))?.modifiedDateSecond ?? ''}';
    } on Exception {
      return '';
    }
  };

  static Future<Map<String, ({String node, String version})>> all() async => _read((await _prefs).getString(_key));

  static Map<String, ({String node, String version})> _read(String? saved) => {
        for (final e in (jsonDecode(saved ?? '{}') as Map).entries)
          if ('${e.value}'.split('@') case [final node, ...final rest]) '${e.key}': (node: node, version: rest.firstOrNull ?? ''),
      };

  // One after the other: one move takes its photos off the phone while the next goes in, and each writes the whole list.
  static Future<void>? _last;
  static Future<void> _change(void Function(Map<String, ({String node, String version})> all) change) async {
    Future<void> write() async {
      final now = await all();
      change(now);
      await (await _prefs).setString(_key, jsonEncode({for (final e in now.entries) e.key: '${e.value.node}@${e.value.version}'}));
    }

    final before = _last, done = Completer<void>();
    _last = done.future;
    try {
      if (before != null) await before;
      await write();
    } finally {
      if (identical(_last, done.future)) _last = null;
      done.complete();
    }
  }

  /// [assets]: the phone's file, and which locked file it is.
  static Future<void> add(Map<String, String> assets) async {
    if (assets.isEmpty) return;
    final marks = {for (final e in assets.entries) e.key: (node: e.value, version: await versionOf(e.key))};
    await _change((all) => all.addAll(marks));
  }

  static Future<void> drop(Iterable<String> assets) => _change((all) => all.removeWhere((a, _) => assets.contains(a)));

  /// Those a backup passes over. What was taken out or deleted from another device meanwhile is an ordinary photo
  /// again, or it would never be backed up any more and nobody would know. Unheard from the server, all of them. With
  /// each the version of it that was moved.
  static Future<Map<String, String>> still(Api api) async {
    final marked = await all();
    if (marked.isEmpty) return const {};
    final not = <String>{}, there = <String, String>{};
    for (final e in marked.entries) {
      if (!e.value.node.startsWith(LockedCopy.prefix)) {
        there[e.key] = e.value.node;
      } else if (!await LockedPhone.instance.holds(e.value.node)) {
        not.add(e.key);
      }
    }
    try {
      final held = there.isEmpty ? const <String>{} : await api.lockedHeld(there.values);
      not.addAll([for (final e in there.entries) if (!held.contains(e.value)) e.key]);
    } on ApiError {
      // As it was.
    }
    if (not.isNotEmpty) await drop(not);
    marked.removeWhere((asset, _) => not.contains(asset));
    return {for (final e in marked.entries) e.key: e.value.version};
  }

  /// Backed up: the locked file it is from now on is KeptBox's.
  static Future<void> nowIs(String local, String node) => _change((all) => all.updateAll((_, m) => m.node == local ? (node: node, version: m.version) : m));

  /// Taken out of the locked folder, or deleted there: the gallery's copy is an ordinary photo again.
  static Future<void> forgetNodes(Set<String> nodes) => _change((all) => all.removeWhere((_, m) => nodes.contains(m.node)));
}

/// What the phone said when it was asked for the key.
enum KeyAnswer { back, gone, noScreenLock, failed, overtaken }

/// The key that opens the locked folder, behind the phone's own lock (LockedLock.kt). What is stored here is of no use
/// without it.
class LockedKeys {
  LockedKeys(this.account);
  final String account;

  /// Called when the phone's question went away without an answer ([askPhone]).
  void Function()? quiet;
  String get _name => 'locked-key-$account';

  Map<String, String> get _texts => {'title': t('Open the locked folder'), 'subtitle': phoneWords.askLock, 'cancel': t('Cancel')};

  Future<bool> screenLock() async {
    try {
      return await platform.invokeMethod<bool>('hasScreenLock') ?? false;
    } on MissingPluginException {
      return false;
    }
  }

  Future<bool> has() async => (await SharedPreferences.getInstance()).containsKey(_name);
  Future<void> forget() async => (await SharedPreferences.getInstance()).remove(_name);

  /// False when the phone would not keep it, or the person went back.
  Future<bool> save(String key) async {
    try {
      final got = await askPhone<Map<dynamic, dynamic>>('lockedSeal', {'key': Uint8List.fromList(utf8.encode(key)), ..._texts}, quiet: quiet);
      if (got == null) return false;
      return await (await SharedPreferences.getInstance()).setString(_name, jsonEncode({'iv': base64.encode(got['iv']), 'sealed': base64.encode(got['sealed'])}));
    } on PlatformException {
      return false;
    }
  }

  /// The phone's own lock with nothing behind it: for what lies on this phone, with no key to open and no server to ask.
  Future<bool> ask() async {
    try {
      return await askPhone<bool>('askIdentity', _texts, quiet: quiet) ?? false;
    } on PlatformException {
      return false;
    }
  }

  /// [passed]: they have just answered the phone's question for the whole app.
  Future<(String?, KeyAnswer?)> read({bool passed = false}) async {
    final saved = (await SharedPreferences.getInstance()).getString(_name);
    if (saved == null) return (null, KeyAnswer.gone);
    try {
      final j = jsonDecode(saved);
      final got = await askPhone<Uint8List>('lockedOpen', {'iv': base64.decode(j['iv']), 'sealed': base64.decode(j['sealed']), 'passed': passed, ..._texts}, quiet: quiet);
      return got == null ? (null, KeyAnswer.back) : (utf8.decode(got), null);
    } on PlatformException catch (e) {
      return (null, switch (e.message) { 'gone' => KeyAnswer.gone, 'no screen lock' => KeyAnswer.noScreenLock, 'overtaken' => KeyAnswer.overtaken, _ => KeyAnswer.failed });
    } on Object {
      return (null, KeyAnswer.gone); // what was kept cannot be read: the password opens it, and makes another
    }
  }
}

/// Where one stands before the locked folder.
enum LockedDoor {
  looking,

  /// The server does not answer.
  away,

  /// The server is from before the locked folder.
  old,

  /// The phone has no lock of its own: there is nobody to ask, so it opens nothing.
  noScreenLock,

  /// The account's password, the first time on this phone and when its key works no more.
  password,

  /// Closed: the fingerprint or the phone's PIN opens it.
  shut,
  open,
}

/// The locked folder as it is open on this phone, one at a time. It closes when one leaves it, after a minute away from
/// the app, and when nothing is done in it for a while.
class LockedFolder extends ChangeNotifier {
  LockedFolder(this.api, this.account) : keys = LockedKeys(account) {
    keys.quiet = () {
      if (left || !working) return;
      working = false; // the button can be pressed again
      error = t('The phone did not answer. Try again.');
      notifyListeners();
    };
  }
  final Api api;
  final String account;
  final LockedKeys keys;

  /// The one on screen, if any.
  static LockedFolder? current;

  static Duration grace = const Duration(minutes: 1);

  /// Sooner than the server, which closes it after ten minutes: what is on screen is behind the lock then, rather
  /// than full of pictures that no longer come.
  static const idle = Duration(minutes: 9);
  static DateTime Function() now = DateTime.now;

  LockedDoor door = LockedDoor.looking;
  String? error;
  bool working = false, left = false;

  /// Open without the server, which does not answer: only what is on this phone can be shown.
  bool offline = false;
  String? _key;

  /// The server had closed it while it was open here, as one that started anew has: what is on screen is read again.
  bool stale = false;
  DateTime _used = now();
  DateTime? _awaySince;
  final _waiting = <Completer<void>>[];

  void _to(LockedDoor next, [String? why]) {
    if (left) return;
    door = next;
    error = why;
    if (next == LockedDoor.open) {
      _used = _asked = now();
      api.onLocked = () {
        stale = true;
        lock();
      };
      _let();
    }
    notifyListeners();
  }

  void _let() {
    for (final w in _waiting) {
      w.complete();
    }
    _waiting.clear();
  }

  /// Done once it is open, at once if it is; also when it is left for good.
  Future<void> passed() {
    if (door == LockedDoor.open || left) return Future.value();
    final w = Completer<void>();
    _waiting.add(w);
    return w.future;
  }

  int _works = 0;
  Future<void> _work(Future<void> Function() work) async {
    if (working || left) return;
    final mine = ++_works;
    working = true;
    error = null;
    notifyListeners();
    try {
      await work();
    } catch (e, stack) {
      // Nothing opened: what was to be done is still there to do.
      _to(door == LockedDoor.looking ? LockedDoor.away : door, wordsFor(e, stack));
    } finally {
      if (mine == _works) working = false;
      if (!left) notifyListeners();
    }
  }

  /// How long the door waits for the server before it opens with what is on this phone. Tests make it short.
  static Duration patience = const Duration(seconds: 2);

  /// What is asked for: the fingerprint at once when this phone has a key. What lies on this phone needs no server, only
  /// the phone's own lock (ADR 0099).
  Future<void> look() async {
    door = LockedDoor.looking;
    await _work(() async {
      if (!await keys.screenLock()) return _to(LockedDoor.noScreenLock);
      if (!await keys.has()) return _noKey();
      _to(LockedDoor.shut);
      await _open();
    });
  }

  // The password opens the server's part; with the server away the phone's lock opens the phone's.
  Future<void> _noKey([String? why]) async {
    try {
      if (await api.lockedState().timeout(patience * 2) == null) return _to(LockedDoor.old);
      return _to(LockedDoor.password, why);
    } on Exception catch (e) {
      if (!unreachable(e)) rethrow;
    }
    _to(LockedDoor.shut);
    if (!await keys.ask()) return;
    offline = true;
    _to(LockedDoor.open);
  }

  Future<void> _open({bool passed = false}) async {
    if (!await keys.has()) return _noKey();
    final (key, why) = await keys.read(passed: passed);
    if (key == null) {
      return switch (why!) {
        KeyAnswer.back => _to(LockedDoor.shut),
        KeyAnswer.overtaken => null, // the one asked after it says how it goes on
        KeyAnswer.noScreenLock => _to(LockedDoor.noScreenLock),
        KeyAnswer.gone => _noKey(),
        KeyAnswer.failed => _noKey(t('This phone could not open it. Use the account password.')),
      };
    }
    if (left) return;
    _key = key;
    final there = api.openLocked(key);
    try {
      await there.timeout(patience);
      offline = false;
    } on Exception catch (e) {
      if (e is ApiError && e.code == 'bad_key') return _refused();
      if (!unreachable(e)) rethrow;
      offline = true;
      if (e is TimeoutException) unawaited(_late(there, key));
    }
    if (left) return _close(); // gone meanwhile: not left open on the server
    _to(LockedDoor.open);
  }

  // Signed in anew, or the key was taken back.
  Future<void> _refused() async {
    await keys.forget();
    _key = null;
    _to(LockedDoor.password);
  }

  // The server answered after the door was open: its part joins what is on the page.
  Future<void> _late(Future<void> there, String key) async {
    try {
      await there;
    } on ApiError catch (e) {
      if (e.code == 'bad_key' && _key == key) await _refused();
      return;
    } on Exception {
      return; // asked again with the next look at the page
    }
    if (left || door != LockedDoor.open || _key != key) return _close();
    if (!offline) return;
    offline = false;
    stale = true;
    notifyListeners();
  }

  /// Open without the server: whether it answers by now, and has opened its part too.
  Future<bool> reach() async {
    if (!offline || door != LockedDoor.open) return !offline;
    final key = _key;
    if (key == null) return false; // the password comes first, the next time it is opened
    try {
      await api.openLocked(key);
    } on ApiError catch (e) {
      if (e.code == 'bad_key') await _refused();
      return false;
    }
    if (left || door != LockedDoor.open) {
      _close();
      return false;
    }
    offline = false;
    notifyListeners();
    return true;
  }

  /// The server stopped answering while it is open.
  void wentOffline() {
    if (offline || left) return;
    offline = true;
    notifyListeners();
  }

  /// With the fingerprint or the phone's PIN.
  Future<void> unlock({bool passed = false}) => _work(() => _open(passed: passed));

  /// With the account's password; from then on this phone's own lock does.
  Future<void> usePassword(String password) => _work(() async {
        if (!await keys.screenLock()) return _to(LockedDoor.noScreenLock);
        final key = await api.makeLockedKey(password);
        if (!await keys.save(key)) await api.dropLockedKey(); // open this once; the password is asked for again
        if (left) return _close();
        _key = key;
        offline = false;
        _to(LockedDoor.open);
      });

  void _close() => unawaited(api.closeLocked().catchError((_) {})); // unheard, the server closes it by itself

  /// Behind the lock again, with everything on screen as it was.
  void lock() {
    if (door != LockedDoor.open) return;
    api.onLocked = null;
    _key = null;
    _close();
    forgetLockedPictures();
    if (Music.instance.current?.locked ?? false) unawaited(Music.instance.pause());
    _to(LockedDoor.shut);
  }

  /// Out of it.
  void leave() {
    if (left) return;
    final open = door == LockedDoor.open;
    left = true;
    api.onLocked = null;
    _key = null;
    if (identical(current, this)) current = null;
    if (open) _close();
    forgetLockedPictures();
    if (Music.instance.current?.locked ?? false) unawaited(Music.instance.stop());
    _let();
    unawaited(LockedBackup.instance.sweep());
  }

  /// Something is done in it: a finger on the screen, a film going on.
  void touch() => _used = now();

  DateTime _asked = now(); // when the server was last asked something, so that it stays open there
  static const _askEvery = Duration(minutes: 4);

  /// A film of it plays, or its sound with the app away: it is in use, on the server too, which hears nothing of a
  /// film that is on this phone and would have closed it before the next one (2026-12-23).
  void plays() {
    touch();
    if (door != LockedDoor.open || offline || now().difference(_asked) < _askEvery) return;
    _asked = now();
    unawaited(api.keepLockedOpen().then((_) {}, onError: (_) {})); // closed there: api.onLocked says so
  }

  /// Whether nothing was done for so long that it closes. Not while away: coming back decides that.
  void checkIdle() {
    final music = Music.instance;
    if (music.playing && (music.current?.locked ?? false)) plays();
    if (_awaySince == null && now().difference(_used) >= idle) lock();
  }

  void wentAway() => _awaySince ??= now();

  /// Back in the app: whether it closed for having been away too long.
  bool cameBack() {
    final since = _awaySince;
    _awaySince = null;
    if (since == null || door != LockedDoor.open) return false;
    if (now().difference(since) <= grace) {
      touch();
      return false;
    }
    lock();
    return true;
  }
}

/// Whether these can go into the locked folder: photos and videos of one's own.
bool canLock(Iterable<Node> nodes) => nodes.isNotEmpty && nodes.every((n) => !n.isDir && !n.locked && !n.ofOthers && n.sharedBy == null && n.album == null && (n.isImage || kindOf(n) == Kind.image || kindOf(n) == Kind.video));

/// How a move went: the server files that went in, the phone files that did ([sent]) and those that did not, with why;
/// of those that went, how many are still in the gallery, because KeptBox could not make sure that it holds the same
/// bytes ([unsure]) or because Android was not allowed to delete them ([kept]).
class LockedMove {
  final moved = <String>{}, sent = <String>{};
  final refused = <Refused>[];
  int failed = 0, unsure = 0, kept = 0;
  String? why;
  bool away = false; // the server is out of reach, and has refused nothing
  final off = <String>{}; // the phone's files that went from its gallery
  int get went => moved.length + sent.length;

  void add(LockedMove o) {
    moved.addAll(o.moved);
    sent.addAll(o.sent);
    refused.addAll(o.refused);
    failed += o.failed;
    unsure += o.unsure;
    kept += o.kept;
    why ??= o.why;
  }
}

/// The phone's files that may go, with the locked file each is and what was in it.
typedef LockedOff = Map<String, ({String node, String sha256, int size})>;

/// Puts photos and videos into the locked folder. In this order, so that nothing is lost whenever it stops: what is in
/// KeptBox is locked there, with nothing sent again; what is on this phone alone is copied into the app's own storage,
/// where it stays until it is asked to be backed up ([LockedBackup]); and only then do the gallery's copies go, for
/// good, as Android asks. Its trash would show them for a month.
class LockedMover {
  LockedMover(this.api, this.account, {this.stop});
  final Api api;
  final String account;
  final bool Function()? stop;

  /// How far it is, of all there is to read and to send; null while that is not known.
  final progress = ValueNotifier<double?>(null);

  /// The phone's file, whole. Tests put their own here.
  static Future<File?> Function(PhonePhoto photo) fileOf = (p) => phoneFile(p.asset);

  /// The folder it lies in on the phone, to go back to when it is taken out.
  static Future<String?> Function(String asset) pathOf = (asset) async => (await AssetEntity.fromId(asset))?.relativePath;

  bool get _stopped => stop?.call() ?? false;

  /// [pairs]: the gallery's copy of a server file, as far as that is known already.
  Future<LockedMove> run(List<Node> server, List<PhonePhoto> alone, {Map<String, String> pairs = const {}}) async {
    final out = LockedMove();
    final LockedOff off = {};
    await put(server, alone, out, off, pairs: pairs);
    if (off.isNotEmpty) await takeOff(off, out);
    return out;
  }

  /// Into the locked folder; the gallery's copies that may go then are put into [off], for [takeOff]. Called [again]
  /// with the same [out] and [off] after it was cut off, or after the app was gone, it goes on where it was.
  Future<void> put(List<Node> server, List<PhonePhoto> alone, LockedMove out, LockedOff off, {Map<String, String> pairs = const {}, bool again = false}) async {
    final refused = {for (final r in out.refused) r.id};
    var there = [for (final n in server) if (!out.moved.contains(n.id) && !refused.contains(n.id)) n];
    if (again && there.isNotEmpty) there = await _went(there, pairs, out, off);
    if (there.isNotEmpty) await _lockThere(there, pairs, out, off);
    final here = [for (final p in alone) if (!out.sent.contains(p.id)) p];
    if (here.isNotEmpty && !_stopped) await _keep(here, out, off, again);
  }

  // The answer was lost, or the app gone, after the server had taken them: which those are. The rest is still to do.
  Future<List<Node>> _went(List<Node> nodes, Map<String, String> pairs, LockedMove out, LockedOff off) async {
    final held = await api.lockedHeld([for (final n in nodes) n.id]);
    if (held.isEmpty) return nodes;
    final copies = {...pairs, for (final e in (await LockedAssets.all()).entries) e.value.node: e.key};
    for (final n in nodes.where((n) => held.contains(n.id))) {
      final asset = copies[n.id], now = asset == null ? null : await PhoneDelete.instance.read(asset);
      if (now != null && await api.lockedHolds(n.id, now.sha256, now.size)) {
        await LockedAssets.add({asset!: n.id});
        off[asset] = (node: n.id, sha256: now.sha256, size: now.size);
      } else if (now != null) {
        out.unsure++;
      }
      out.moved.add(n.id);
      await _forget(n);
    }
    await Offline.instance.unlist(held);
    return [for (final n in nodes) if (!held.contains(n.id)) n];
  }

  // The first ones were looked at before all the others went, which can be long ago: each is read once more, as one may
  // have been edited since, and the server asked last whether it still has them all. Then they go for good.
  Future<void> takeOff(LockedOff off, LockedMove out) async {
    progress.value = null;
    final go = <String>[];
    var unheard = 0;
    try {
      await eachAtOnce(off.entries.toList(), FreeUp.readers, (e) async {
        final now = await PhoneDelete.instance.read(e.key);
        if (now != null && now.sha256 == e.value.sha256 && now.size == e.value.size) go.add(e.key);
      });
      final held = <String>{};
      for (final asset in go) {
        final x = off[asset]!;
        if (await LockedPhone.instance.holds(x.node, size: x.size)) held.add(x.node);
      }
      final there = [for (final asset in go) if (!off[asset]!.node.startsWith(LockedCopy.prefix)) off[asset]!.node];
      try {
        if (there.isNotEmpty) held.addAll(await api.lockedHeld(there));
      } on Exception {
        unheard = there.length; // they stay, and moved once more they go
        go.removeWhere((asset) => there.contains(off[asset]!.node));
        off.removeWhere((_, x) => there.contains(x.node));
      }
      go.removeWhere((asset) => !held.contains(off[asset]!.node));
    } on Exception {
      out.kept = off.length;
      return;
    }
    out
      ..unsure += off.length - go.length
      ..kept = unheard;
    await LockedAssets.drop([for (final asset in off.keys) if (!go.contains(asset)) asset]); // backed up as any other
    if (go.isEmpty) return;
    var stay = go.length;
    try {
      stay -= await PhoneDelete.instance.remove(go, false);
    } on Exception {
      // All of them.
    }
    // Still there, and the phone lists it under another number now: no backup is to take it for a new photo.
    final now = PhoneDelete.instance.renumbered;
    await LockedAssets.add({for (final asset in go) ?now[asset]: off[asset]!.node});
    out.kept += stay;
    if (stay == 0) {
      out.off.addAll(go);
      await LockedAssets.drop(go); // nothing left to keep out of a backup
    }
  }

  Future<void> _lockThere(List<Node> server, Map<String, String> pairs, LockedMove out, LockedOff off) async {
    var originals = <String, String>{};
    try {
      originals = {...await PhoneDelete.instance.originals([for (final n in server) if (!pairs.containsKey(n.id)) n]), ...pairs};
    } on Exception {
      originals = {...pairs}; // the gallery cannot be read
    }
    // Before they are locked: their bytes are compared on the server's disk, as for any delete that is for good.
    final sums = <String, String>{};
    final same = originals.isEmpty ? <String>{} : await PhoneDelete.instance.same(api, server, originals, known: false, stop: stop, onSame: (n, sum) => sums[n.id] = sum, onProgress: (n) => progress.value = n / originals.length);
    if (_stopped) throw const Cancelled();
    // Before the server has them: cut off in between, the next backup asks which are there ([LockedAssets.still]).
    await LockedAssets.add({for (final id in same) originals[id]!: id});
    if (_stopped) {
      await LockedAssets.drop([for (final id in same) originals[id]!]);
      throw const Cancelled();
    }
    final r = await api.lockMany(server);
    out.moved.addAll(r.done);
    out.refused.addAll(r.refused);
    out.unsure += r.done.where((id) => originals.containsKey(id) && !same.contains(id)).length;
    await LockedAssets.drop([for (final id in same) if (!r.done.contains(id)) originals[id]!]);
    off.addAll({for (final n in server) if (r.done.contains(n.id) && same.contains(n.id)) originals[n.id]!: (node: n.id, sha256: sums[n.id]!, size: n.size)});
    for (final n in server.where((n) => r.done.contains(n.id))) {
      await _forget(n);
    }
    await Offline.instance.unlist(r.done); // the lists shown without a connection
    if (r.done.isNotEmpty) await namelessShortcuts([...r.done]);
  }

  // Nothing of it stays readable on this phone, as for what goes into the vault.
  Future<void> _forget(Node n) async {
    try {
      await Transfers.instance.forget(n);
      await Offline.instance.forget(n.id);
      await forgetPictures(api, n);
    } on Exception {
      // Not on a phone, or already gone.
    }
  }

  /// Has a backup that is sending one of these at this moment let go of it: it would come up where everyone sees it.
  /// It begins with none of them any more, as they are written down as on their way in ([LockedMoves]).
  static Future<void> Function(Set<String> assets, bool Function() stopped) letGo = (assets, stopped) async {
    final monitor = BackupMonitor.instance, told = <String>{};
    for (var i = 0; i < 20 && !stopped(); i++) {
      await monitor.refresh();
      final going = [for (final f in monitor.live?.files ?? const <LiveFile>[]) if (assets.contains(f.key.split('@').first)) f.key];
      // One that a running backup has just begun is written down by it within the second.
      if (going.isEmpty && (monitor.live == null || i > 2)) return;
      for (final key in going) {
        if (told.add(key)) await monitor.skip(key);
      }
      await Future<void>.delayed(const Duration(milliseconds: 500));
    }
  };

  Future<void> _keep(List<PhonePhoto> alone, LockedMove out, LockedOff off, bool again) async {
    final total = alone.fold<int>(0, (n, p) => n + (p.size > 0 ? p.size : 1));
    var before = 0;
    try {
      await letGo({for (final p in alone) p.asset}, () => _stopped);
      final dests = await RealPhone().albumDestinations(), rules = await loadRules(), plain = (await PhotoStatus.read()).server;
      final names = {for (final f in await _asked(PhoneLibrary.instance.folders) ?? const <PhoneFolder>[]) f.id: f.name};
      final here = {for (final c in await LockedPhone.instance.of(account)) c.asset: c};
      for (final p in alone) {
        if (_stopped) break;
        try {
          final file = await fileOf(p);
          if (file == null && again) continue; // off the phone just before the app was gone, or deleted since
          if (file == null) throw const FileSystemException('not readable');
          // In there before, and only not taken off the phone then: it does not go in twice.
          if (await _had(p, here[p.asset]) case final had?) {
            off[p.asset] = had;
            await LockedAssets.add({p.asset: had.node});
          } else {
            final clock = p.video ? null : await _asked(() => Folders.pictureClock(file.path));
            final at = rules.layout.of(names[p.bucket] ?? cameraFolder, ownPlace(dests[p.bucket]));
            final copy = await LockedPhone.instance.put(account, file,
              name: p.name, mime: p.mime!, mtime: p.mtime, asset: p.asset, dest: [ownPlace(at.folder) ?? cameraFolder, ...at.below(rules.below(p.mtime, clock))].where((x) => x.isNotEmpty).join('/'), video: p.video, durationMs: p.durationMs,
              path: await _asked(() => pathOf(p.asset)),
              picture: await _asked(() => PhoneLibrary.instance.thumbnail(p.asset, p.video)),
              details: await _asked(() => PhoneLibrary.instance.said(p)) ?? const {},
              progress: (done) => progress.value = (before + done) / total,
              stop: () => _stopped);
            await LockedAssets.add({p.asset: copy.id});
            off[p.asset] = (node: copy.id, sha256: copy.sha256, size: copy.size);
          }
          // One a backup had just finished with: that copy goes in too, or it would show.
          if (plain[p.asset] case final id? when id != off[p.asset]!.node) {
            try {
              await api.lockMany([await api.node(id)]);
              final o = off[p.asset]!;
              if (await api.lockedHolds(id, o.sha256, o.size)) { // the one here is of no more use
                await LockedAssets.add({p.asset: id});
                off[p.asset] = (node: id, sha256: o.sha256, size: o.size);
                final here = [for (final c in await LockedPhone.instance.of(account)) if (c.id == o.node) c];
                if (here.isNotEmpty) await LockedPhone.instance.note(here.single, node: (id,));
              }
            } on ApiError catch (e) {
              if (e.status != 404) rethrow; // not there any more
            }
          }
          out.sent.add(p.id);
        } on Cancelled {
          break;
        } on ApiError catch (e) {
          out
            ..failed += 1
            ..why = e.message
            ..away = unreachable(e);
          if (out.away) break; // the rest would fail the same
        } on FileSystemException catch (e) {
          out
            ..failed += 1
            ..why = e.osError?.errorCode == 28 ? t('There is not enough free space on this phone') : t('Cannot read photos on this phone');
        } finally {
          before += p.size > 0 ? p.size : 1;
          progress.value = before / total;
        }
      }
    } finally {
      try {
        await forgetPhoneFiles();
      } on Exception {
        // Only a saving.
      }
    }
  }

  // What the locked folder already has of it, on this phone or in KeptBox, if that is what is in the gallery now.
  Future<({String node, String sha256, int size})?> _had(PhonePhoto p, LockedCopy? here) async {
    final marked = (await LockedAssets.all())[p.asset]?.node ?? '', there = marked.startsWith(LockedCopy.prefix) ? '' : marked;
    if (here == null && there.isEmpty) return null;
    final now = await PhoneDelete.instance.read(p.asset);
    if (now == null) return null;
    // Read once more: it may lie here for long.
    if (here != null && here.sha256 == now.sha256 && here.size == now.size && await here.file.exists() && await nativeSha256(here.file) == now.sha256) return (node: here.id, sha256: now.sha256, size: now.size);
    return there.isNotEmpty && await api.lockedHolds(there, now.sha256, now.size) ? (node: there, sha256: now.sha256, size: now.size) : null;
  }

  // Good to have, and nothing to fail for.
  static Future<T?> _asked<T>(Future<T?> Function() what) async {
    try {
      return await what();
    } on Exception {
      return null;
    }
  }
}

class _Job {
  _Job(this.root, this.server, this.alone, this.pairs, {this.again = false});
  final String root;
  final List<Node> server;
  final List<PhonePhoto> alone;
  final Map<String, String> pairs;
  bool again, through = false; // through: all in, and only the gallery's copies are left

  void keepOnly(LockedMove went) {
    server.removeWhere((n) => !went.moved.contains(n.id));
    alone.removeWhere((p) => !went.sent.contains(p.id));
    pairs.removeWhere((id, _) => !went.moved.contains(id));
  }

  Iterable<String> get ids => [for (final n in server) n.id, for (final p in alone) p.id];
  Iterable<String> get assets => [for (final p in alone) p.asset, ...pairs.values];

  Map<String, dynamic> toJson() => {
        'root': root,
        'server': server,
        'alone': [for (final p in alone) [p.asset, p.name, p.size, p.mtime, p.mime, p.bucket, p.rev, p.video, p.durationMs]],
        'pairs': pairs,
      };
  factory _Job.fromJson(Map<String, dynamic> j) => _Job(
        j['root'],
        [for (final n in j['server'] as List) Node.fromJson(n)],
        [for (final [String asset, String name, int size, int date, String mime, String bucket, int modified, bool video, ...List rest] in j['alone'] as List) PhonePhoto(asset, name, size, date, mime, bucket, modified, video, durationMs: rest.firstOrNull as int?)],
        Map<String, String>.from(j['pairs']),
        again: true);
}

/// What is on its way into the locked folder. Nobody waits for it: it is off the screen at once, the copying goes on
/// behind whatever one does next and is listed under Transfers, and Android's question about the gallery comes when
/// that is through. Written down until it is: with the app gone in between it goes on when it is opened again, and no
/// backup sends any of it to where it shows.
class LockedMoves extends ChangeNotifier {
  static LockedMoves instance = LockedMoves();
  static const _key = 'locked-moving';

  final _jobs = <_Job>[];
  final _put = <(_Job, LockedMove, LockedOff)>[];
  Set<String> _hidden = {};
  Api? _api;
  String _account = '';
  Transfer? _item;
  bool _going = false, _asking = false, _read = false;

  bool get isEmpty => _jobs.isEmpty;
  int get left => _jobs.length;

  /// Not to be shown: it is on its way in.
  bool hides(Node n) => _hidden.contains(n.id) || (!n.locked && _went(n.id)) || (n is PhonePhoto && (_hidden.contains(n.asset) || _went(n.asset)));
  bool get hidesSome => _hidden.isNotEmpty || _gone.isNotEmpty;

  // In there, and since when: hidden everywhere but in the locked folder itself. The other pages still have the lists from before: with many photos it was back on the page for ten
  // seconds, and opened as a broken picture (the owner, 2026-12-24). By [_long] every list was read again, and says
  // itself what is there: one taken out elsewhere is not hidden for good.
  final _gone = <String, DateTime>{};
  static const _long = Duration(minutes: 10);
  bool _went(String id) => _gone[id] != null && LockedFolder.now().difference(_gone[id]!) < _long;

  /// Taken out of the locked folder: these show again.
  void back(Set<String> ids) {
    _gone.removeWhere((id, _) => ids.contains(id));
    notifyListeners();
  }

  /// How it went, said at the end wherever the person is by then (screens/locked.dart).
  static void Function(LockedMove result)? said;

  /// Once the app is on screen: Android puts its question to nobody otherwise.
  static Future<void> Function() onScreen = () async {
    final state = WidgetsBinding.instance.lifecycleState;
    if (state == null || state == AppLifecycleState.resumed) return;
    final back = Completer<void>();
    final listener = AppLifecycleListener(onResume: () {
      if (!back.isCompleted) back.complete();
    });
    await back.future;
    listener.dispose();
  };

  /// Whether a backup must leave this phone file alone, in whichever isolate it runs: it is in there, or on its way.
  /// Both from one reading: between two, a move could end and be found in neither.
  static Future<bool> keeps(String asset) async {
    final now = await settingsNow(const {LockedAssets._key, _key});
    if (LockedAssets._read(now[LockedAssets._key] as String?).containsKey(asset)) return true;
    return _jobsIn(now[_key] as String?).any((j) => j.assets.contains(asset));
  }

  static List<_Job> _saved(SharedPreferences p) => _jobsIn(p.getString(_key));

  static List<_Job> _jobsIn(String? saved) {
    try {
      return [for (final j in jsonDecode(saved ?? '[]') as List) _Job.fromJson(j)];
    } on Object {
      return []; // written by something else: nothing is lost, they are where they were
    }
  }

  Future<void> _changed() async {
    _hidden = {for (final j in _jobs) ...[...j.ids, ...j.assets]};
    notifyListeners();
    final p = await SharedPreferences.getInstance();
    await (_jobs.isEmpty ? p.remove(_key) : p.setString(_key, jsonEncode(_jobs)));
  }

  /// Done as soon as it is written down.
  Future<void> add(Api api, String root, String account, List<Node> server, List<PhonePhoto> alone, {Map<String, String> pairs = const {}}) async {
    _api = api;
    _account = account;
    _jobs.add(_Job(root, [...server], [...alone], {...pairs}));
    await _changed();
    unawaited(_go());
  }

  /// The app is open again: what was on its way goes on.
  Future<void> goOn(Api api, String root, String account) async {
    _api = api;
    _account = account;
    if (_read) return;
    _read = true;
    final saved = _saved(await SharedPreferences.getInstance());
    if (saved.isEmpty) return;
    _jobs.insertAll(0, saved.where((j) => j.root == root)); // somebody else's stay where they were, and are forgotten
    await _changed();
    unawaited(_go());
  }

  /// Signed out: what has not gone in stays where it is.
  Future<void> end() async {
    if (_item case final item?) Transfers.instance.cancel(item);
    _jobs.clear();
    _put.clear();
    _gone.clear();
    _read = false;
    await _changed();
  }

  Future<void> _go() async {
    if (_going) return;
    _going = true;
    try {
      for (_Job? job; (job = _jobs.where((j) => !j.through).firstOrNull) != null;) {
        await _one(job!, _api!);
      }
    } finally {
      _going = false;
    }
  }

  Future<void> _one(_Job job, Api api) async {
    final out = LockedMove();
    final LockedOff off = {};
    final size = [...job.server, ...job.alone].fold<int>(0, (n, x) => n + (x.size > 0 ? x.size : 1));
    // No name of a file: the notification and the list of transfers are for all to see.
    final item = _item = Transfers.instance.track(t('Moving to the locked folder…'), size);
    final mover = LockedMover(api, _account, stop: () => item.cancelled);
    void moved() => Transfers.instance.update(item, ((mover.progress.value ?? 0) * size).round());
    mover.progress.addListener(moved);
    try {
      while (!item.cancelled) {
        out
          ..failed = 0
          ..why = null
          ..away = false;
        try {
          await mover.put(job.server, job.alone, out, off, pairs: job.pairs, again: job.again);
        } on Cancelled {
          break;
        } on Exception catch (e) {
          out
            ..failed = job.server.length + job.alone.length - out.went - out.refused.length
            ..why = e is ApiError ? e.message : t('Something went wrong')
            ..away = unreachable(e);
        }
        if (!out.away) break;
        // Out of reach, not refused: it waits and goes on from where it got to.
        job.again = item.waiting = true;
        Transfers.instance.update(item, item.sent);
        await untilOnline(stop: () => item.cancelled);
        item.waiting = false;
      }
    } finally {
      mover.progress.removeListener(moved);
      job.through = true;
      _item = null;
      Transfers.instance.done(item);
    }
    if (!_jobs.contains(job)) return; // signed out
    if (item.cancelled) {
      out
        ..failed = 0
        ..why = null;
      job.keepOnly(out); // the rest is back at once
      await _changed();
    }
    if (off.isEmpty) return _finish([job], out);
    _put.add((job, out, off));
    unawaited(_ask(api));
  }

  // All that is in by then with one question.
  Future<void> _ask(Api api) async {
    if (_asking) return;
    _asking = true;
    try {
      while (_put.isNotEmpty) {
        await onScreen();
        if (_put.isEmpty) return; // signed out
        final now = [..._put], out = LockedMove();
        final LockedOff off = {};
        _put.clear();
        for (final (_, o, f) in now) {
          out.add(o);
          off.addAll(f);
        }
        await LockedMover(api, _account).takeOff(off, out);
        await _finish([for (final (j, _, _) in now) j], out);
      }
    } finally {
      _asking = false;
    }
  }

  Future<void> _finish(List<_Job> jobs, LockedMove out) async {
    final now = LockedFolder.now();
    _gone
      ..removeWhere((id, _) => !_went(id))
      ..addAll({for (final id in [...out.moved, ...out.off]) id: now, for (final j in jobs) for (final p in j.alone) if (out.off.contains(p.asset)) p.id: now});
    _jobs.removeWhere(jobs.contains);
    await _changed();
    Transfers.instance.arrived.value++;
    said?.call(out);
  }
}

/// How a backup of the locked folder went.
typedef LockedSaved = ({int went, int failed, String? why});

/// Sends what the locked folder has on this phone alone to KeptBox's locked folder, when it is asked to. It goes on
/// behind whatever one does next and after the app was gone, where it was. The file on the phone goes only when the
/// server has read back the same bytes from its disk, and not while the folder is open: it is on screen there.
class LockedBackup {
  static LockedBackup instance = LockedBackup();
  LockedPhone get _phone => LockedPhone.instance;

  /// How it went (screens/locked.dart).
  static void Function(LockedSaved result)? said;

  ({Api api, String root, String account})? _for;
  Transfer? _item;
  LockedCopy? _now; // the one being sent
  bool _going = false;
  Future<void>? _sweeping;

  Future<void> add(List<LockedCopy> copies) async {
    for (final c in copies) {
      if (c.node == null && !c.wanted) await _phone.note(c, wanted: (_for!.root,));
    }
    unawaited(_go());
  }

  /// The app is open, for this account: what was asked for goes on, and what was through is cleared.
  Future<void> goOn(Api api, String root, String account) async {
    final first = _for == null;
    _for = (api: api, root: root, account: account);
    if (!first) return;
    try {
      // Asked for on another server, or before it was set up anew: that is asked again.
      for (final c in await _phone.of(account)) {
        if (c.wanted && c.wantedFor != root) await _phone.note(c, wanted: (null,), place: (null,));
      }
    } on Exception {
      return; // not readable now: the next start
    }
    await sweep();
    unawaited(_go());
  }

  /// Signed out: what is only on this phone stays there, for when that account is here again.
  Future<void> end() async {
    var copies = const <LockedCopy>[];
    try {
      copies = await _mine();
    } on Exception {
      // Not readable now: signing out does not wait for it.
    }
    _for = null;
    if (_item case final item?) Transfers.instance.cancel(item);
    await letGo(copies);
  }

  Future<List<LockedCopy>> _mine() async => _for == null ? const [] : await _phone.of(_for!.account);

  /// These are not to be sent any more. Done once none of them is on its way: one that was just through has its
  /// [LockedCopy.node] then.
  Future<void> letGo(Iterable<LockedCopy> copies) async {
    for (final c in copies) {
      if (c.wanted) await _phone.note(c, wanted: (null,));
    }
    while (_now != null && copies.any((c) => c.id == _now!.id)) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
  }

  Future<void> _go() async {
    if (_going) return;
    _going = true;
    var went = 0, failed = 0;
    String? why;
    try {
      for (List<LockedCopy> todo; (todo = [for (final c in await _mine()) if (c.wanted && c.node == null) c]).isNotEmpty;) {
        final to = _for!, total = todo.fold<int>(0, (n, c) => n + c.size), folders = <String, String>{};
        // No name of a file: the notification and the list of transfers are for all to see.
        final item = _item = Transfers.instance.track(t('Backing up the locked folder…'), total);
        var before = 0;
        Future<void> none() async {
          for (final c in todo) {
            if (c.wanted) await _phone.note(c, wanted: (null,));
          }
        }

        try {
          for (final c in todo) {
            while (c.wanted && !item.cancelled) {
              _now = c;
              try {
                if (await _one(to.api, to.root, c, folders, item, before)) {
                  went++;
                } else {
                  failed++;
                  why = t('KeptBox could not make sure that it holds the same file. It stays on this phone.');
                }
              } on Cancelled {
                // Let go of, or all of it cancelled.
              } on Exception catch (e) {
                if (unreachable(e)) {
                  _now = null;
                  item.waiting = true;
                  Transfers.instance.update(item, before);
                  await untilOnline(stop: () => item.cancelled || !c.wanted);
                  item.waiting = false;
                  continue;
                }
                failed++;
                why = e is ApiError ? e.message : t('Something went wrong');
                await _phone.note(c, wanted: (null,), place: (null,));
                if (e is ApiError && (e.status == 507 || e.status == 401)) await none(); // the rest would fail the same
              } finally {
                _now = null;
              }
              break;
            }
            before += c.size;
            Transfers.instance.update(item, before);
          }
          if (item.cancelled) await none();
        } finally {
          _item = null;
          Transfers.instance.done(item);
        }
      }
    } finally {
      _going = false;
    }
    if (went + failed > 0) said?.call((went: went, failed: failed, why: why));
    await sweep();
  }

  // Whether KeptBox has it now, the same bytes.
  Future<bool> _one(Api api, String root, LockedCopy c, Map<String, String> folders, Transfer item, int before) async {
    final folder = folders[c.dest] ??= await folderAt(api, root, c.dest);
    final id = await api.uploadLocked(c.file, folder, name: c.name, mtime: c.mtime, resume: c.place, started: (at) => _phone.note(c, place: (at,)),
        cancelled: () => item.cancelled || !c.wanted, progress: (sent, _) => Transfers.instance.update(item, before + sent));
    final same = await api.lockedHolds(id, c.sha256, c.size);
    if (same) await LockedAssets.nowIs(c.id, id); // first: a gallery file whose locked one is gone is backed up again
    await _phone.note(c, wanted: (null,), place: (null,), node: same ? (id,) : null);
    return same;
  }

  /// The files here that KeptBox has by now go, each once the server has read its own again. Not while the folder is
  /// open. One that was deleted there from another device meanwhile is only on this phone again.
  Future<void> sweep() async {
    while (_sweeping != null) {
      await _sweeping; // begun while the folder was open still, it stopped there
    }
    final mine = _sweeping = _sweepOnce();
    await mine;
    if (identical(_sweeping, mine)) _sweeping = null;
  }

  Future<void> _sweepOnce() async {
    final to = _for;
    if (to == null) return;
    try {
      for (final c in await _phone.of(to.account)) {
        final node = c.node;
        if (node == null) continue;
        if (LockedFolder.current != null || _for != to) return;
        final same = await to.api.lockedHolds(node, c.sha256, c.size);
        if (LockedFolder.current != null || _for != to) return;
        if (same || c.leaving) {
          if (same) await LockedAssets.nowIs(c.id, node);
          await _phone.remove(c);
        } else {
          await _phone.note(c, node: (null,));
        }
      }
    } on Exception {
      // Unheard: the next time.
    }
  }
}

/// What a server would not do with some of the files, in one line.
String? refusedLine(List<Refused> refused, String Function(int n) many) => refused.isEmpty ? null : (refused.length == 1 ? refused.single.message : '${many(refused.length)}: ${refused.first.message}');
