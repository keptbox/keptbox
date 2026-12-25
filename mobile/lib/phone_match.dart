import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter/foundation.dart';
import 'package:path_provider/path_provider.dart';

import 'api.dart';
import 'backup_monitor.dart';
import 'camera_backup.dart' show AlreadyThere;
import 'locked.dart' show LockedAssets;
import 'native_cipher.dart' show nativeSha256;
import 'patience.dart';
import 'phone_copies.dart';
import 'phone_media.dart';

/// Finds which photos of the phone the server has already, without sending anything. A backup finds that out for the
/// albums it is given; the rest stood twice on the page, once as only on the phone and once as only on the server, with
/// the same name and size (the owner, 2026-12-22).
///
/// Told by what is in them, never by name and size: "backed up" is what people delete by. Cheaply all the same: only a
/// photo of a length the server has a file of is read, once, and its sum is kept for as long as it does not change.
class PhoneMatch extends ChangeNotifier {
  static PhoneMatch instance = PhoneMatch(); // tests put their own here

  static const sumsFile = 'phone-sums.json';

  /// By itself not more often than this: photos that come meanwhile are the backup's.
  static const every = Duration(hours: 1);
  static const _atOnce = 20, _bytes = 64 << 20;

  Future<Directory> Function() place = getApplicationSupportDirectory;
  Future<Map<String, String>> Function(Api) locked = LockedAssets.still;
  Future<String> Function(File) sum = nativeSha256;
  DateTime Function() clock = DateTime.now;

  /// Counts up whenever some were found, once they are written down.
  final joined = ValueNotifier(0);

  bool going = false;
  int done = 0, total = 0;

  /// In the last run: those found, and those of a length the server has that are something else.
  int found = 0, other = 0;
  bool failed = false;
  bool get ran => _last != null;
  DateTime? _last;
  int _run = 0; // the one that may write; another account's may not
  Future<void>? _writing;

  Future<void> run(Api api, {bool byHand = false}) async {
    if (going || !byHand && (_last != null && clock().difference(_last!).abs() < every || BackupMonitor.instance.live != null)) return;
    final mine = ++_run;
    bool over() => mine != _run || !byHand && BackupMonitor.instance.live != null; // a backup reads the same files
    going = true;
    failed = false;
    done = total = found = other = 0;
    notifyListeners();
    try {
      await Patience.held(Patience(stop: over, answer: Patience.part), () => _compare(api, over));
      if (!over()) _last = clock();
    } on Object {
      // Offline, an older server, not a phone: nothing is known, so nothing is joined. The next time is soon enough.
      if (mine == _run) failed = true;
    } finally {
      if (mine == _run) {
        going = false;
        notifyListeners();
      }
    }
  }

  Future<void> _compare(Api api, bool Function() over) async {
    final phone = PhoneLibrary.instance;
    if (!await phone.access()) return;
    final all = <PhonePhoto>[], listed = <String>{};
    for (final video in [false, true]) {
      for (PhonePhoto? last;;) {
        final page = await phone.page(video, null, last, 500);
        if (over()) return;
        if (page.isEmpty || page.last.asset == last?.asset) break; // not by its length: how many it gives at most is Android's side to say
        all.addAll([for (final p in page) if (listed.add(p.asset)) p]);
        last = page.last;
      }
    }
    final status = await PhotoStatus.read(), hidden = await locked(api);
    final pairs = [
      for (final p in all)
        if (!hidden.containsKey(p.asset))
          if (status.paired(p.asset, p.size) case final node?) (node, p),
    ];
    final gone = await _gone(api, {for (final (node, _) in pairs) node}, status.gone, over);
    if (over()) return;
    await _follow(pairs, status.gone, gone, over);
    if (over()) return;
    final still = {for (final (node, p) in pairs) if (!gone.contains(node)) p.asset};
    final alone = [for (final p in all) if (!still.contains(p.asset) && !hidden.containsKey(p.asset)) p];
    if (alone.isEmpty || over()) return;
    final there = AlreadyThere(api, sum);
    await there.look(alone.map((p) => p.size));
    if (!there.told) throw StateError('nothing said');
    final maybe = [for (final p in alone) if (there.has(p.size)) p]..sort((a, b) => b.when.compareTo(a.when)); // the newest are looked at
    total = maybe.length;
    notifyListeners();

    String key(PhonePhoto p) => '${p.asset}|${p.size}|${p.rev}|${p.mtime}';
    // Also of those found: the copy a photo is paired with may go, and another of it stay.
    final had = await _load(), sums = {for (final p in all) key(p): ?had[key(p)]};
    final batch = <(PhonePhoto, String)>[];
    var bytes = 0, unsaved = 0;
    Future<void> ask() async {
      if (batch.isEmpty) return;
      final here = [...batch];
      batch.clear();
      bytes = 0;
      final Map<String, String> held;
      try {
        held = await there.holding([for (final (p, s) in here) (sha256: s, size: p.size)]);
      } on ApiError catch (e) {
        if (e.status == 0 || e.status == 401 || e.status == 503) rethrow;
        return; // these another time
      }
      if (over()) return;
      final same = [for (final (p, s) in here) if (held[s] case final node?) (node, p)];
      other += here.length - same.length;
      if (same.isEmpty) return;
      // One at a time: two photos may be the same file there, and each is written down.
      await (_writing = () async {
        for (final (node, p) in same) {
          await PhoneCopies.instance.writeReceipts({node: (asset: p.asset, size: p.size)});
          if (over()) return;
        }
        await PhoneCopies.instance.noteAll({for (final (node, p) in same) node: p.asset});
      }());
      if (over()) return;
      found += same.length;
      joined.value++;
    }

    for (final p in maybe) {
      if (over()) return;
      var s = had[key(p)];
      if (s == null) {
        try {
          final file = await phone.file(p);
          if (file != null && await file.length() == p.size) {
            s = await there.sum(file);
            bytes += p.size;
            unsaved++;
          }
        } on FileSystemException {
          // Gone meanwhile, or not to be read.
        }
      }
      if (over()) return;
      if (s != null) {
        sums[key(p)] = s;
        batch.add((p, s));
      }
      done++;
      if (batch.length >= _atOnce || bytes >= _bytes) {
        await ask();
        if (over()) return;
        if (unsaved >= 200) {
          unsaved = 0;
          await _save(sums);
        }
      }
      notifyListeners();
    }
    await ask();
    if (!over()) await _save(sums); // only of what is still here
  }

  /// Those of [paired] the server has no more; [before] if it cannot say.
  Future<Set<String>> _gone(Api api, Set<String> paired, Set<String> before, bool Function() over) async {
    final ids = paired.toList(), out = <String>{};
    for (var i = 0; i < ids.length && !over(); i += 500) {
      try {
        out.addAll(await api.goneOf(ids.skip(i).take(500).toList()));
      } on ApiError catch (e) {
        if (e.status == 404 || e.status == 405) return before; // a server from before this question
        rethrow;
      }
    }
    return out;
  }

  /// Writes down what went and what came back since. The clean-up of identical files, or anyone, may have put the copy
  /// a photo was paired with in the trash: it is then not backed up by that one, and is compared like any other.
  Future<void> _follow(List<(String, PhonePhoto)> pairs, Set<String> before, Set<String> now, bool Function() over) async {
    final changes = {
      for (final (node, p) in pairs)
        if (before.contains(node) != now.contains(node)) node: now.contains(node) ? null : (asset: p.asset, size: p.size),
    };
    if (changes.isEmpty) return;
    await (_writing = PhoneCopies.instance.writeReceipts(changes));
    if (!over()) joined.value++;
  }

  Future<Map<String, String>> _load() async {
    try {
      return (jsonDecode(await File('${(await place()).path}/$sumsFile').readAsString()) as Map).cast<String, String>();
    } on Object {
      return {}; // read again, then
    }
  }

  Future<void> _save(Map<String, String> sums) async {
    try {
      final at = '${(await place()).path}/$sumsFile', next = File('$at.next');
      await next.writeAsString(jsonEncode(sums));
      await next.rename(at);
    } on Exception {
      // Only a saving.
    }
  }

  /// Signed out: what is under way ends, and writes nothing down any more.
  Future<void> forget() async {
    _run++;
    going = false;
    _last = null;
    done = total = found = other = 0;
    notifyListeners();
    await _writing; // what is being written is there to be deleted, not to come after
    try {
      await File('${(await place()).path}/$sumsFile').delete();
    } on Exception {
      // Never written, or not on a phone.
    }
  }
}
