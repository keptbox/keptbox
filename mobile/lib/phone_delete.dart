import 'dart:async';
import 'dart:io';
import 'dart:math' show min;

import 'package:flutter/material.dart';
import 'package:keptbox_folders/keptbox_folders.dart';
import 'package:lucide_icons_flutter/lucide_icons.dart';
import 'package:photo_manager/photo_manager.dart';

import 'api.dart';
import 'free_up_core.dart' show FreeUp;
import 'i18n.dart';
import 'native_cipher.dart';
import 'patience.dart';
import 'phone_copies.dart';
import 'phone_media.dart' show PhoneLibrary, PhotoStatus;
import 'phone.dart' show forgetPhoneFiles, phoneFile;
import 'phone_words.dart';
import 'pool.dart';
import 'share_in.dart' show platform;
import 'screens/shell.dart' show Notice, say, saidTrashed;
import 'ui/theme.dart';
import 'ui/widgets.dart';

/// What one delete read in each phone file, and what the phone said of it before that. Each delete has its own: the next can be chosen on another
/// page while one waits for the server.
typedef Looks = Map<String, ({String sha256, int? length, String? touched})>;

/// Deleting from KeptBox and from this phone (K1765, the owner): when what is deleted has its original
/// on this phone, the delete asks once how far it goes. The phone's copy goes to the phone's own trash
/// where Android has one (11 and later), and is deleted for good on older ones, which is said. Deleting
/// in the phone's gallery never deletes in KeptBox: a backup is a copy, not a mirror.
class PhoneDelete {
  static PhoneDelete instance = PhoneDelete(); // tests put their own here

  /// The phone's own copies of these server photos and videos: what the backup wrote down, whichever part of the app
  /// sent it, and the rest found by name and size in one look through the phone's list. Asking for each in turn took
  /// five minutes for 2700 photos on the owner's phone. Only what is on the phone now: one deleted there is not
  /// offered again, to be called unverified for ever (2026-12-23).
  Future<Map<String, String>> Function(List<Node> nodes) originals = (nodes) async {
    final media = [
      for (final n in nodes)
        if (!n.isDir && const {Kind.image, Kind.video}.contains(kindOfName(n.name, n.mime ?? ''))) n,
    ];
    if (media.isEmpty) return {};
    final links = (await PhotoStatus.read()).links, maybe = <String, String>{};
    for (final n in media) {
      final sent = links[n.id];
      final asset = sent != null && (sent.size < 0 || n.isOf(sent.size)) ? sent.asset : await PhoneCopies.instance.knownAsset(n.id);
      if (asset != null) maybe[n.id] = asset;
    }
    final here = await PhoneDelete.instance.present(maybe.values.toSet().toList());
    final out = <String, String>{}, rest = <Node>[];
    for (final n in media) {
      final asset = maybe[n.id];
      // Without an answer from the phone, what was written down stands: it is read before it is deleted.
      if (asset != null && (here == null || n.isOf(here[asset] ?? -1))) {
        out[n.id] = asset;
      } else {
        rest.add(n);
      }
    }
    if (rest.isEmpty) return out;
    // An edit in KeptBox leaves the phone's as long as it was.
    final found = await Folders.findPhotos([
      for (final n in rest) ...[(n.name, n.size), if (n.editedFrom case final was?) (n.name, was)],
    ]);
    final fresh = <String, String>{};
    for (final n in rest) {
      if (found['${n.name}|${n.size}'] ?? found['${n.name}|${n.editedFrom}'] case final asset?) fresh[n.id] = asset;
    }
    if (fresh.isNotEmpty) await PhoneCopies.instance.noteAll(fresh); // known at once the next time
    return out..addAll(fresh);
  };

  /// Tests put their own here.
  DateTime Function() clock = DateTime.now;

  // Looked for before the delete was asked for: server file → phone file, null where there was none then.
  final _expected = <String, ({String? asset, DateTime at})>{};
  final _toExpect = <String, Node>{};
  Timer? _soon;
  Future<void>? _expecting;

  // One that was not on the phone may come any moment, from the camera or out of a chat.
  bool _fresh(({String? asset, DateTime at}) e) => clock().difference(e.at).abs() < (e.asset == null ? const Duration(seconds: 20) : const Duration(minutes: 5));

  /// These may be deleted next: whether the phone has them too is found out now, so that the question from where comes
  /// the moment the bin is pressed (the owner, 2026-12-24: it kept one waiting, then opened).
  void expect(Iterable<Node> nodes) {
    _expected.removeWhere((_, e) => !_fresh(e));
    _toExpect.addEntries([for (final n in nodes) if (!_expected.containsKey(n.id)) MapEntry(n.id, n)]);
    if (_toExpect.isEmpty) return;
    _soon?.cancel();
    _soon = Timer(const Duration(milliseconds: 200), () => _expecting ??= _lookAhead().whenComplete(() => _expecting = null));
  }

  Future<void> _lookAhead() async {
    try {
      while (_toExpect.isNotEmpty) {
        final now = {..._toExpect}, at = clock();
        _toExpect.clear();
        final found = await originals([...now.values]);
        _expected.addAll({for (final id in now.keys) id: (asset: found[id], at: at)});
      }
    } on Exception {
      // It is asked again when it is needed.
    }
  }

  /// [originals], with what [expect] found already. Those are looked at once more: a photo may have left the phone, or
  /// be another picture now.
  Future<Map<String, String>> originalsNow(List<Node> nodes) async {
    _soon?.cancel();
    if (_expecting case final e?) await e;
    _expected.removeWhere((_, e) => !_fresh(e));
    final had = {for (final n in nodes) n.id: ?_expected[n.id]?.asset};
    final here = had.isEmpty ? null : await present(had.values.toSet().toList());
    final out = <String, String>{}, rest = <Node>[];
    for (final n in nodes) {
      final asset = had[n.id];
      if (asset == null) {
        if (!_expected.containsKey(n.id)) rest.add(n);
      } else if (here == null || n.isOf(here[asset] ?? -1)) {
        out[n.id] = asset;
      } else if (here.containsKey(asset)) {
        rest.add(n);
      }
    }
    return {...out, if (rest.isNotEmpty) ...await originals(rest)};
  }

  /// Nothing is chosen any more: what was not begun is not looked for.
  void expectNone() {
    _soon?.cancel();
    _toExpect.clear();
  }

  /// Photos came or went: what was found is of no use any more.
  void forgetExpected() {
    _soon?.cancel();
    _toExpect.clear();
    _expected.clear();
  }

  /// How long these phone files are, of those that are there. Null if the phone does not say.
  Future<Map<String, int>?> Function(List<String> assets) present = (assets) async {
    try {
      return await PhoneLibrary.instance.present(assets);
    } on Exception {
      return null;
    }
  };

  /// When the phone last wrote anything to each of these, as it says it itself: the same words, the same file. Turned,
  /// or its place taken out, a photo can be just as long as before. Null if the phone does not say.
  Future<Map<String, String>?> Function(List<String> assets) touched = (assets) async {
    try {
      return await PhoneLibrary.instance.touched(assets);
    } on Exception {
      return null;
    }
  };

  /// What is in the phone's file now, read whole, and how long it is. Null if it cannot be read.
  Future<({String sha256, int size})?> Function(String asset) read = (asset) async {
    try {
      final file = await phoneFile(asset, whole: true);
      return file == null || !await file.exists() ? null : (sha256: await nativeSha256(file), size: await file.length());
    } on Exception {
      return null; // not called the same, then
    }
  };

  /// Once a look is over: Android may have made copies to read from.
  Future<void> Function() release = forgetPhoneFiles;

  Looks _looked = {};

  /// A delete begins: nothing an earlier one looked at says anything of it, and that one, if it still waits for the server, keeps its own.
  Looks begin() => _looked = {};

  /// [remove], for the delete that read these.
  Future<int> take(List<String> assets, bool toTrash, Looks looks) {
    _looked = looks; // read by remove before it waits for anything
    return remove(assets, toTrash);
  }

  // Read and compared while the person still chose, and what the phone said of each before that.
  final _ahead = <String, ({String node, String sha256, int size, int length, String? touched, DateTime at})>{};
  Iterable<MapEntry<String, String>> Function()? _wanted;
  Future<void>? _going;

  /// Reads what is chosen for a delete, and has KeptBox read its own, before the delete is asked for: ten gigabytes of
  /// films take a minute, and nobody waits for one (ADR 0095). [wanted]: what is chosen now, server file → phone file;
  /// asked again after each, so what is not chosen any more is not read.
  void ahead(Api api, Iterable<MapEntry<String, String>> Function() wanted) {
    _wanted = wanted;
    if (_going != null) return;
    final turn = _turn;
    bool on() => turn == _turn && _wanted != null;
    Future<void> look() async {
      try {
        final tried = <String>{};
        while (on()) {
          final next = _wanted!().where((e) => !_ahead.containsKey(e.value) && !tried.contains(e.value)).firstOrNull;
          if (next == null) break;
          tried.add(next.value);
          final length = (await present([next.value]))?[next.value] ?? 0, before = (await touched([next.value]))?[next.value];
          final now = await read(next.value);
          if (now == null || length <= 0 || now.size != length || !on()) continue;
          final said = await _long(() => api.compareFiles([(id: next.key, sha256: now.sha256, size: now.size)]));
          if (said.single == 'same' && on()) _ahead[next.value] = (node: next.key, sha256: now.sha256, size: now.size, length: length, touched: before, at: clock());
        }
      } on Exception {
        // The delete itself asks, and says what is wrong.
      }
    }

    // Not from within: with nothing to read it is over before it is written down here.
    final going = _going = look();
    unawaited(going.whenComplete(() => _going == going ? _going = null : null));
  }

  // One that was begun for another page or another account writes nothing here, and none waits for it.
  int _turn = 0;

  /// What was compared for one page's choice serves no other.
  void forgetAhead() {
    _turn++;
    _going = null;
    _wanted = null;
    _ahead.clear();
  }

  /// What [ahead] found, while it is fresh and the phone's file as it was.
  bool _known(String node, String asset, int? length, String? touched) => switch (_ahead[asset]) {
        final a? => a.node == node && a.length == length && a.touched == touched && clock().difference(a.at).abs() < const Duration(minutes: 30),
        _ => false,
      };

  /// Which of these are not what they were when they were looked at: KeptBox's delete waits for the server, and the
  /// phone may be used meanwhile. One that was not looked at is not among them.
  Future<Set<String>> changedSince(Iterable<String> assets, [Looks? looks]) async {
    final own = looks ?? _looked, looked = [for (final a in assets) if (own.containsKey(a)) a];
    if (looked.isEmpty) return {};
    final now = await present(looked), times = await touched(looked), out = <String>{};
    await eachAtOnce(looked, FreeUp.readers, (a) async {
      final was = own[a]!, known = now != null && (was.length ?? 0) > 0; // 0: Android has not written it down yet
      if (known && !now.containsKey(a)) return; // gone from the phone
      if (known && now[a] != was.length) {
        out.add(a);
      } else if (known && was.touched != null && times?[a] == was.touched) {
        return;
      } else if ((await read(a))?.sha256 != was.sha256) { // touched, as a favorite is too: what is in it says it
        out.add(a);
      }
    });
    return out;
  }

  /// What KeptBox has for each of these phone files (server file → phone file), compared with what is in them now
  /// (ADR 0085). [known]: the server's word for what it wrote down will do, where the phone's trash keeps the file too;
  /// without it the server reads its own copy again. One that is not on the phone any more is left out. [twins]: of the
  /// keys that are no server file themselves, which one it is: two photos of the phone can be one file there.
  Future<Map<String, PhoneSame>> compare(Api api, Map<String, String> originals, {required bool known, Map<String, String> twins = const {}, void Function(int done)? onProgress, bool Function()? stop, Looks? looks}) async {
    final out = <String, PhoneSame>{}, own = looks ?? begin();
    var batch = <({String id, String sha256, int size})>[], bytes = 0, done = 0, away = false;
    final ready = <({String id, String sha256, int size})>[]; // read ahead, by both sides
    Future<void> ask(List<({String id, String sha256, int size})> asking, bool known) async {
      if (asking.isEmpty) return;
      try {
        final said = await _ask(api, [for (final c in asking) (id: twins[c.id] ?? c.id, sha256: c.sha256, size: c.size)], known);
        for (final (i, c) in asking.indexed) {
          out[c.id] = switch (said[i]) {
            'same' => PhoneSame.same,
            'edited' => PhoneSame.edited,
            'gone' => PhoneSame.gone,
            _ => PhoneSame.other,
          };
        }
      } catch (_) {
        away = true; // nothing is known of the rest either
      }
    }

    Future<void> flush() async {
      final asking = batch;
      batch = [];
      bytes = 0;
      await ask(asking, known);
    }

    bool over() => away || (stop?.call() ?? false);
    own.clear();
    _wanted = null; // from here on this reads them
    if (_going case final g?) await g; // the one it is at is one less here
    final all = originals.values.toSet().toList();
    final lengths = all.isEmpty ? null : await present(all), times = all.isEmpty ? null : await touched(all);
    await eachAtOnce(originals.entries.toList(), FreeUp.readers, (e) async {
      if (_known(twins[e.key] ?? e.key, e.value, lengths?[e.value], times?[e.value])) {
        final a = _ahead[e.value]!;
        own[e.value] = (sha256: a.sha256, length: lengths?[e.value], touched: times?[e.value]);
        ready.add((id: e.key, sha256: a.sha256, size: a.size));
        onProgress?.call(++done);
        return;
      }
      final now = await read(e.value);
      if (now == null || now.size <= 0) {
        out[e.key] = PhoneSame.unread;
      } else {
        own[e.value] = (sha256: now.sha256, length: lengths?[e.value], touched: times?[e.value]);
        batch.add((id: e.key, sha256: now.sha256, size: now.size));
        bytes += now.size;
      }
      onProgress?.call(++done);
      if (batch.length >= FreeUp.batchFiles || bytes >= FreeUp.batchBytes) await flush();
    }, stop: over);
    if (!over()) await flush();
    // It may have gone from there since, or the server: a look at what it wrote down costs nothing.
    for (var i = 0; i < ready.length && !over(); i += FreeUp.batchFiles) {
      await ask(ready.sublist(i, min(i + FreeUp.batchFiles, ready.length)), true);
    }
    try {
      await release();
    } on Exception {
      // Only a saving.
    }
    final unread = {for (final e in out.entries) if (e.value == PhoneSame.unread) e.key: originals[e.key]!};
    final here = unread.isEmpty ? null : await present(unread.values.toList());
    return {
      for (final id in originals.keys)
        if (here == null || !unread.containsKey(id) || here.containsKey(unread[id])) id: out[id] ?? PhoneSame.away,
    };
  }

  /// A line that drops for a moment, as on the way between Wi-Fi and mobile data, does not end a delete: asking changes
  /// nothing, so it is asked again.
  static const again = [Duration(milliseconds: 500), Duration(milliseconds: 1500)];

  /// The server reads long films from its disk before it answers.
  static Future<T> _long<T>(Future<T> Function() ask) => Patience.held(Patience(stop: Patience.now?.stop, answer: Patience.part), ask);

  Future<List<String>> _ask(Api api, List<({String id, String sha256, int size})> asking, bool known) async {
    for (var tries = 0;; tries++) {
      try {
        return await _long(() => api.compareFiles(asking, known: known));
      } on ApiError catch (e) {
        if (e.status == 404 || e.status == 405) break;
        if (e.code != 'network' || tries == again.length) rethrow;
      }
      await Future<void>.delayed(again[tries]);
    }
    // A server from before this question: by content alone, among one's own files.
    final held = {for (final c in await api.verifyContents([for (final c in asking) (sha256: c.sha256, size: c.size)], known: known)) (c.sha256, c.size)};
    return [for (final c in asking) held.contains((c.sha256, c.size)) ? 'same' : 'other'];
  }

  /// Of these, the ones whose phone file KeptBox holds, byte for byte: what was found by name and size may
  /// have been edited on the phone since, or be another photo altogether (the review before the release, 13 #2).
  /// [known]: the server's word for what it wrote down will do, where the phone's trash keeps the file too; without
  /// it the server reads its own copy again. Nothing is the same that could not be looked at.
  Future<Set<String>> same(Api api, List<Node> nodes, Map<String, String> originals, {required bool known, void Function(int done)? onProgress, void Function(Node node, String sha256)? onSame, bool Function()? stop}) async {
    final out = <String>{};
    var batch = <(Node, String)>[], bytes = 0, done = 0;
    Future<void> flush() async {
      if (batch.isEmpty) return;
      final asking = batch;
      batch = [];
      bytes = 0;
      final said = await _ask(api, [for (final (n, sum) in asking) (id: n.id, sha256: sum, size: n.size)], known);
      for (final (i, (n, sum)) in asking.indexed) {
        if (said[i] != 'same') continue;
        out.add(n.id);
        onSame?.call(n, sum);
      }
    }

    try {
      await eachAtOnce([for (final n in nodes) if (originals.containsKey(n.id)) n], FreeUp.readers, (n) async {
        final now = await read(originals[n.id]!);
        if (now != null && now.size == n.size) {
          batch.add((n, now.sha256));
          bytes += n.size;
        }
        onProgress?.call(++done);
        if (batch.length >= FreeUp.batchFiles || bytes >= FreeUp.batchBytes) await flush();
      }, stop: stop);
      if (!(stop?.call() ?? false)) await flush();
    } on Exception {
      // The server did not say: the rest stay on the phone.
    }
    try {
      await release();
    } on Exception {
      // Only a saving.
    }
    return out;
  }

  /// Android's version: its trash came with 11 (30).
  Future<int> Function() sdk = () async => (await Folders.phoneState())['sdk'] as int? ?? 0;

  /// Whether the phone's copies go to a trash of the phone's own: Android 11 and up, and iOS, whose
  /// "Recently Deleted" keeps them for 30 days (K1795).
  bool ios = Platform.isIOS;
  Future<bool> hasTrash() async => ios || await sdk() >= 30;

  /// Of the last ones that were to go: those still on the phone, which lists them under another number now (old → new).
  final renumbered = <String, String>{};

  /// Takes these phone files away: to the phone's trash, or for good. How many went; the phone asks first.
  /// On iOS a delete from the library always goes to its "Recently Deleted", after iOS's own question.
  Future<int> Function(List<String> assets, bool toTrash) remove = (assets, toTrash) async {
    final looks = PhoneDelete.instance._looked;
    if (!toTrash || Platform.isIOS) {
      final version = await PhoneDelete.instance.sdk();
      // Up to Android 10 the app does it itself, and looks whether the file is gone: 10 only took it off its list.
      if (!Platform.isIOS && version > 0 && version < 30) {
        final it = PhoneDelete.instance;
        it.renumbered.clear();
        if (assets.isEmpty) return 0;
        if (await platform.invokeMethod<bool>('mayDeleteMedia') != true) throw PhoneKept(t('Allow access to photos in the phone settings.'));
        // Its question may have stood there for long. What was compared before it and is another photo now stays.
        final changed = await it.changedSince(assets, looks), go = [for (final a in assets) if (!changed.contains(a)) a];
        if (go.isEmpty) return 0;
        final said = await platform.invokeMapMethod<String, Object?>('deleteMedia', {'ids': go});
        it.renumbered.addAll(((said?['now'] as Map?) ?? const {}).cast<String, String>());
        final gone = (said?['gone'] as List?)?.length ?? 0;
        if (gone == 0) throw PhoneKept(t('Something went wrong'));
        return gone;
      }
      return (await PhotoManager.editor.deleteWithIds(assets)).length;
    }
    final entities = <AssetEntity>[];
    for (final id in assets) {
      if (await AssetEntity.fromId(id) case final e?) entities.add(e);
    }
    return entities.isEmpty ? 0 : (await PhotoManager.editor.android.moveToTrash(entities)).length;
  };
}

/// What KeptBox has for a photo of the phone. [same]: these very bytes. [edited]: a photo edited in KeptBox since, whose
/// original it keeps as an earlier version. [other]: something else. [gone]: nothing any more. [unread]: the phone does
/// not give the photo out. [away]: the server did not say.
enum PhoneSame {
  same, edited, other, gone, unread, away;

  /// The photo is in KeptBox, whatever becomes of the phone's.
  bool get kept => this == same || this == edited;
}

/// Of these server files, those whose original is on this phone: server file → phone file. Null: the phone could not be
/// asked, though the app may see its photos. That is said and not taken for "none": a photo on both went to KeptBox's
/// trash without a question (the owner, 2026-12-23).
Future<Map<String, String>?> originalsOnPhone(List<Node> nodes) async {
  for (var tries = 0; tries < 2; tries++) {
    try {
      return await PhoneDelete.instance.originalsNow(nodes);
    } on Exception {
      if (!await PhoneLibrary.instance.access()) return const {}; // not readable here: the delete is KeptBox's alone
    }
  }
  return null;
}

/// How far a delete goes, when [here] of [all] have their original on this phone: null when it is not
/// to go at all.
Future<PhotoDelete?> askHowFar(BuildContext context, {required int here, required int all, required bool phoneTrash}) => showPanel<PhotoDelete>(
      context,
      (c) {
        final kb = c.kb;
        Widget choice(Key key, IconData icon, String title, String detail, PhotoDelete value, {bool danger = false}) => Material(
              type: MaterialType.transparency,
              child: ListTile(
                key: key,
                leading: Icon(icon, color: danger ? kb.danger : kb.text),
                title: Text(title, style: danger ? TextStyle(color: kb.danger) : null),
                subtitle: Text(detail),
                onTap: () => Navigator.pop(c, value),
              ),
            );
        return SingleChildScrollView(
          child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(Gap.screen, 4, Gap.screen, 8),
              child: Text(all == 1 ? t('This one is also on this phone') : t('{n} of these are also on this phone', {'n': here}), style: c.type.titleMedium),
            ),
            // First, as nothing is lost by it: it makes room on the phone, and KeptBox has them (the owner, 2026-12-23).
            choice(
              const ValueKey('delete-phone-only'),
              LucideIcons.smartphone,
              t('From this phone only'),
              phoneTrash ? t('They stay in KeptBox. The phone\'s trash keeps them for 30 days.') : t('They stay in KeptBox. This phone has no trash.'),
              PhotoDelete.phone,
            ),
            choice(const ValueKey('delete-keptbox-only'), LucideIcons.cloud, t('From KeptBox only'), t('In KeptBox\'s trash for 30 days. The originals stay on this phone.'), PhotoDelete.keptBox),
            choice(
              const ValueKey('delete-both'),
              LucideIcons.trash2,
              t('From KeptBox and this phone'),
              phoneTrash
                  ? phoneWords.bothTrashes
                  : t('Deleted from this phone for good: this Android has no trash. KeptBox\'s trash keeps them for 30 days.'),
              PhotoDelete.both,
              danger: true,
            ),
            const SizedBox(height: 8),
          ]),
        );
      },
    );

/// How far a delete goes on the phone: the files to take away after KeptBox's (empty for none), and whether they
/// go to the phone's trash.
typedef HowFar = ({Map<String, String> phone, bool toTrash, Looks looks});

const HowFar _onlyKeptBox = (phone: {}, toTrash: true, looks: {});

/// [PhoneDelete.compare], saying how far it is when that takes a while. Null: the person stopped it.
Future<Map<String, PhoneSame>?> checkedOnServer(BuildContext context, Api api, Map<String, String> originals, {required bool known, required Looks looks, Map<String, String> twins = const {}}) async {
  final done = ValueNotifier(0), answer = Completer<Map<String, PhoneSame>?>();
  final nav = Navigator.of(context, rootNavigator: true);
  Route<void>? shown;
  final soon = Timer(const Duration(milliseconds: 600), () {
    if (!context.mounted) return;
    nav.push(shown = DialogRoute<void>(
      context: context,
      barrierDismissible: false,
      builder: (c) => AlertDialog(
        title: Text(t('Checking that KeptBox holds the same files…')),
        content: ValueListenableBuilder(
          valueListenable: done,
          builder: (_, n, _) => Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.start, children: [
            LinearProgressIndicator(value: n == 0 ? null : n / originals.length, minHeight: 3),
            const SizedBox(height: 10),
            Text('$n / ${originals.length}', style: c.type.bodySmall),
          ]),
        ),
        actions: [TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel')))],
      ),
    ));
    unawaited(shown!.popped.then((_) {
      if (!answer.isCompleted) answer.complete();
    }));
  });
  unawaited(PhoneDelete.instance.compare(api, originals, known: known, twins: twins, onProgress: (n) => done.value = n, stop: () => answer.isCompleted, looks: looks).then((s) {
    if (!answer.isCompleted) answer.complete(s);
  }, onError: (_) {
    if (!answer.isCompleted) answer.complete({for (final id in originals.keys) id: PhoneSame.away}); // never left waiting
  }));
  final same = await answer.future;
  soon.cancel();
  if (shown case final r? when r.isActive) nav.removeRoute(r);
  return same;
}

/// Which phone files of a delete may go, once they are compared with what KeptBox has. What it surely has goes; of the
/// rest the person is told why, and decides. Null: nothing is to be deleted at all. [alone]: phone files shown as backed
/// up whose copy was found to be gone or changed already.
Future<Set<String>?> mayGo(BuildContext context, Api api, Map<String, String> originals, {required bool toTrash, required Looks looks, Map<String, PhoneSame> alone = const {}, Map<String, String> twins = const {}, int others = 0}) async {
  final states = originals.isEmpty ? const <String, PhoneSame>{} : await checkedOnServer(context, api, originals, known: toTrash, twins: twins, looks: looks);
  if (states == null || !context.mounted) return null;
  if (states.values.contains(PhoneSame.away)) {
    say(context, t('KeptBox did not answer. Nothing was deleted.'), kind: Notice.warning);
    return null;
  }
  final sure = {for (final e in states.entries) if (e.value.kept) e.key};
  final rest = {for (final e in states.entries) if (!e.value.kept) e.key: e.value, ...alone};
  if (rest.isEmpty) return sure;
  final too = await _askRest(context, rest.values, toTrash: toTrash, others: sure.length + others > 0);
  return too == null ? null : {...sure, if (too) ...rest.keys};
}

/// Whether phone files KeptBox has no identical copy of go too. False: they stay, and the [others] go. Null: none goes.
Future<bool?> _askRest(BuildContext context, Iterable<PhoneSame> rest, {required bool toTrash, required bool others}) {
  final n = rest.length;
  int of(PhoneSame s) => rest.where((x) => x == s).length;
  return showDialog<bool>(
    context: context,
    builder: (c) => AlertDialog(
      title: Text(n == 1 ? t('KeptBox has no identical copy of this one') : t('KeptBox has no identical copy of {n}', {'n': n})),
      content: Text([
        if (of(PhoneSame.other) case final k when k > 0) n == 1 ? t('The one in KeptBox is different.') : t('Different in KeptBox: {n}', {'n': k}),
        if (of(PhoneSame.gone) case final k when k > 0) n == 1 ? t('It is no longer in KeptBox.') : t('No longer in KeptBox: {n}', {'n': k}),
        if (of(PhoneSame.unread) case final k when k > 0) n == 1 ? t('It could not be read on this phone.') : t('Could not be read on this phone: {n}', {'n': k}),
        toTrash ? t('The phone\'s trash keeps what you delete for 30 days.') : t('This phone has no trash. Deleting from this phone is permanent.'),
      ].join('\n')),
      actions: [
        TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Cancel'))),
        if (others) TextButton(key: const ValueKey('rest-stay'), onPressed: () => Navigator.pop(c, false), child: Text(n == 1 ? t('Keep it') : t('Keep these'))),
        TextButton(key: const ValueKey('rest-too'), style: TextButton.styleFrom(foregroundColor: c.kb.danger), onPressed: () => Navigator.pop(c, true), child: Text(t('Delete anyway'))),
      ],
    ),
  );
}

/// Asks how far, when it must, before a delete: null when KeptBox's delete is not to happen. One from this phone only
/// is done here, and is such an answer too; [onPhone] is told of it. Of what others gave to a
/// folder shared with me ([shared]) nothing is asked: my own copies are no business of theirs, nor of that folder's.
Future<HowFar?> beforeDelete(BuildContext context, List<Node> nodes, {required Api api, bool shared = false, VoidCallback? onPhone}) async {
  if (shared || nodes.any((n) => n.ofOthers)) return _onlyKeptBox;
  final looks = PhoneDelete.instance.begin();
  // Many: said at once, so that the press is seen to have done something (K1765, 2700 photos).
  if (nodes.length > 50) say(context, t('Moving {n} to the trash…', {'n': nodes.length}));
  final originals = await originalsOnPhone(nodes);
  if (!context.mounted) return originals == null ? null : _onlyKeptBox;
  if (originals == null) {
    final sure = await askSure(context, title: t('Delete from KeptBox only?'), body: t('This phone did not say whether it has them too. What is on the phone stays.'), confirm: t('Delete'));
    return sure ? _onlyKeptBox : null;
  }
  if (originals.isEmpty) return _onlyKeptBox;
  final toTrash = await PhoneDelete.instance.hasTrash();
  if (!context.mounted) return null;
  final far = await askHowFar(context, here: originals.length, all: nodes.length, phoneTrash: toTrash);
  if (far == null) return null;
  if (far == PhotoDelete.keptBox) return _onlyKeptBox;
  if (!context.mounted) return null;
  final go = await mayGo(context, api, originals, toTrash: toTrash, looks: looks, others: far == PhotoDelete.both ? nodes.length - originals.length : 0);
  if (go == null || !context.mounted) return null;
  final how = (phone: {for (final e in originals.entries) if (go.contains(e.key)) e.key: e.value}, toTrash: toTrash, looks: looks);
  if (far == PhotoDelete.both) return how;
  if ((await afterDelete(context, how, go, alone: true)).went > 0) onPhone?.call();
  return null;
}

/// The phone did not let them go: [why], in words for the person.
class PhoneKept implements Exception {
  const PhoneKept(this.why);
  final String why;
  @override
  String toString() => why;
}

/// How many went from this phone, and how many that were to go are still there.
typedef PhoneWent = ({int went, int left});

/// After KeptBox's delete: the phone's copies of those that went. One edited on the phone since it was compared stays:
/// KeptBox has what it was before. [alone]: nothing went from KeptBox, so it is said here; else with KeptBox's own.
Future<PhoneWent> afterDelete(BuildContext context, HowFar how, Set<String> gone, {bool alone = false}) async {
  final assets = {for (final e in how.phone.entries) if (gone.contains(e.key)) e.value};
  if (assets.isEmpty) return (went: 0, left: 0);
  PhoneDelete.instance.forgetExpected();
  try {
    final changed = await PhoneDelete.instance.changedSince(assets, how.looks);
    final go = assets.difference(changed).toList();
    final went = go.isEmpty ? 0 : await PhoneDelete.instance.take(go, how.toTrash, how.looks);
    if (alone && context.mounted && went > 0) {
      final n = {'n': went};
      say(context, how.toTrash ? t('Deleted from this phone only: {n}. Its trash keeps them for 30 days.', n) : t('Deleted from this phone only: {n}', n), kind: Notice.success);
    }
    if (changed.isNotEmpty && context.mounted) {
      // In a window: what comes next, the way back from the trash, would take a notice's place.
      unawaited(showDialog<void>(
        context: context,
        builder: (c) => AlertDialog(
          content: Text(t('Changed on this phone just now, so it stays: {n}', {'n': changed.length})),
          actions: [TextButton(onPressed: () => Navigator.pop(c), child: Text(t('Close')))],
        ),
      ));
    }
    return (went: went, left: assets.length - went);
  } on Exception catch (e) {
    if (alone && context.mounted) say(context, t('Not deleted from this phone: {why}', {'why': '$e'}), kind: Notice.error);
    return (went: 0, left: assets.length);
  }
}

/// Moves these to KeptBox's trash in as few requests as can be (K1770): one each, 2900 photos took minutes.
Future<TrashResult> trashAll(Api api, List<Node> nodes) => api.trashMany(nodes);

/// What a delete from the merged Photos page acts on. [held]: phone originals whose KeptBox copy, which their badge
/// promised, is gone or another file now: never deleted under a choice made in the belief that a copy is kept, only
/// after that is said. [gone]: the server ids no longer available. [twins]: a photo of the phone that is the same file
/// on the server as another one chosen is in [phone] by its own tile, and here by that tile, with the server's file.
typedef DeleteSort = ({Map<String, Node> server, Map<String, String> phone, Map<String, ({String asset, PhoneSame why})> held, Set<String> gone, Map<String, String> twins});

/// [phoneOf]: for a phone tile, its asset and the server id its receipt names (null: no receipt); null for a server
/// tile. [assetOf]: a server tile's phone original, when they are one photo. [matches]: the server node is the
/// receipt's copy of a phone item of that size. [into]: what was sorted before, to go on with.
Future<DeleteSort> sortForDelete(Api api, List<Node> nodes, {
  required ({String asset, String? backup, int size})? Function(Node) phoneOf,
  required String? Function(Node) assetOf,
  required bool Function(String id, Node other, int size) matches,
  bool Function()? stop,
  DeleteSort? into,
}) async {
  final sorted = into ?? (server: {}, phone: {}, held: {}, gone: {}, twins: {});
  final (:server, :phone, :held, :gone, :twins) = sorted;
  await eachAtOnce(nodes, 6, (n) async {
    final local = phoneOf(n);
    if (local == null) {
      server[n.id] = n;
      if (assetOf(n) case final asset?) phone[n.id] = asset;
      return;
    }
    final id = local.backup;
    if (id == null) {
      phone[n.id] = local.asset; // never backed up, and shown so
      return;
    }
    try {
      final other = await api.node(id); // it can be outside the pages loaded
      if (other.id == id && matches(id, other, local.size)) {
        server[id] = other;
        if ((phone[id] ?? local.asset) == local.asset) {
          phone[id] = local.asset;
        } else {
          phone[n.id] = local.asset;
          twins[n.id] = id;
        }
      } else {
        held[n.id] = (asset: local.asset, why: PhoneSame.other);
      }
    } on ApiError catch (e) {
      if (e.status != 403 && e.status != 404) rethrow; // no answer: nothing is deleted, and that is said
      held[n.id] = (asset: local.asset, why: PhoneSame.gone);
      gone.add(id);
    }
  }, stop: stop);
  return sorted;
}

/// Resolve only phone tiles that name a server copy. The node API reads one
/// ID at a time, so keep a bounded group in flight and report each group.
Future<DeleteSort> sortPhotoSelection(Api api, List<Node> nodes, {
  required ({String asset, String? backup, int size})? Function(Node) phoneOf,
  required String? Function(Node) assetOf,
  required bool Function(String id, Node other, int size) matches,
  required void Function(int done, int total) progress,
  required bool Function() stop,
}) async {
  final direct = <Node>[], paired = <Node>[];
  for (final n in nodes) {
    (phoneOf(n)?.backup == null ? direct : paired).add(n);
  }
  Future<DeleteSort> sort(List<Node> group, [DeleteSort? into]) => sortForDelete(api, group,
    phoneOf: phoneOf, assetOf: assetOf, matches: matches, stop: stop, into: into);
  final sorted = await sort(direct);
  const batch = 24;
  if (paired.isNotEmpty) progress(0, paired.length);
  for (var i = 0; i < paired.length && !stop(); i += batch) {
    final end = min(i + batch, paired.length);
    await sort(paired.sublist(i, end), sorted);
    progress(end, paired.length);
  }
  return sorted;
}

enum PhotoDelete { phone, keptBox, both }

Future<PhotoDelete?> choosePhotoDelete(BuildContext context, {required bool phone, required bool server, required bool toTrash}) =>
    showPanel<PhotoDelete>(context, (c) {
      Widget option(PhotoDelete choice, String label, IconData icon) => ListTile(
        title: Text(label),
        // Only what goes from both is gone from everywhere (the owner, 2026-12-23).
        leading: Icon(icon, color: choice == PhotoDelete.both ? c.kb.danger : c.kb.text),
        textColor: choice == PhotoDelete.both ? c.kb.danger : null,
        onTap: () => Navigator.pop(c, choice),
      );
      return Material(type: MaterialType.transparency, child: Column(mainAxisSize: MainAxisSize.min, children: [
        if (phone && !toTrash) Padding(
          padding: const EdgeInsets.all(Gap.screen),
          child: Text(t('This phone has no trash. Deleting from this phone is permanent.')),
        ),
        if (phone) option(PhotoDelete.phone, t('From this phone'), LucideIcons.smartphone),
        if (server) option(PhotoDelete.keptBox, t('From KeptBox'), LucideIcons.cloud),
        if (phone && server) option(PhotoDelete.both, t('From both'), LucideIcons.trash2),
      ]));
    });

/// Keys are server IDs for pairs, local tile IDs for phone-only selections and for [twins].
/// Never remove a paired original after a refused or failed server trash. [held] and [twins] as in [DeleteSort].
Future<bool> deletePhotos(BuildContext context, Api api, List<Node> server, Map<String, String> phone,
    {Map<String, ({String asset, PhoneSame why})> held = const {}, Map<String, String> twins = const {}, void Function(Set<String>)? onTrashed}) async {
  if (phone.isEmpty && server.isEmpty && held.isEmpty) return false;
  final looks = PhoneDelete.instance.begin();
  final toTrash = phone.isEmpty && held.isEmpty || await PhoneDelete.instance.hasTrash();
  if (!context.mounted) return false;
  final alone = {for (final e in held.entries) e.key: e.value.why};
  final files = {...phone, for (final e in held.entries) e.key: e.value.asset};
  // Android asks by itself about what is on the phone alone.
  final choice = server.isEmpty ? PhotoDelete.phone : await choosePhotoDelete(context, phone: files.isNotEmpty, server: true, toTrash: toTrash);
  if (choice == null || !context.mounted) return false;
  final paired = {for (final n in server) n.id: ?phone[n.id], for (final id in twins.keys) id: ?phone[id]};
  final allowed = <String>{for (final id in phone.keys) if (!paired.containsKey(id)) id};
  if (choice != PhotoDelete.keptBox && (paired.isNotEmpty || alone.isNotEmpty)) {
    final go = await mayGo(context, api, paired, toTrash: toTrash, looks: looks, alone: alone, twins: twins, others: choice == PhotoDelete.both ? server.length : allowed.length);
    if (go == null || !context.mounted) return false;
    allowed.addAll(go);
  }
  TrashResult? result;
  if (choice != PhotoDelete.phone) {
    result = await trashAll(api, server);
    final stayed = {for (final n in server) if (!result.trashed.contains(n.id)) n.id};
    allowed.removeWhere((id) => stayed.contains(twins[id] ?? id));
  }
  final removed = choice != PhotoDelete.keptBox && context.mounted
      ? await afterDelete(context, (phone: files, toTrash: toTrash, looks: looks), allowed, alone: result == null)
      : (went: 0, left: 0);
  if (result != null) {
    // The same receipt can pair the originals again after any restore.
    onTrashed?.call(result.trashed);
    if (context.mounted) {
      saidTrashed(context, api, [for (final n in server) if (result.trashed.contains(n.id)) n], refused: result.refused, phone: removed);
    }
  }
  return removed.went > 0 || (result?.trashed.isNotEmpty ?? false);
}
