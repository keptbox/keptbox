import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'offline.dart';
import 'on_screen_timer.dart';

/// The disks this person reaches (ADR 0044), and which one Home and My files are on: one choice for
/// both, kept on the phone. With no disk but KeptBox's own, there is nothing to choose and nothing shows.
class Disks extends ChangeNotifier {
  Disks._();
  static final instance = Disks._();

  static const _answer = 'disks', _chosen = 'current-disk';

  List<Disk> list = const [];

  /// Whether the list is known: from the last time, or from the server. Until then Home does not guess.
  bool known = false;

  /// The disk's folder in front, or null for KeptBox's own.
  String? current;

  /// Whether there is anything to choose between: KeptBox's own and at least one more.
  bool get many => list.isNotEmpty;

  Disk? get chosen => current == null ? null : list.where((d) => d.nodeId == current).firstOrNull;

  /// The disks as folders of My files instead of tabs beside it (ADR 0137), once chosen from its ⋮; on this phone.
  static const _inside = 'disks-inside';
  bool inside = false;

  void loadLook(SharedPreferences prefs) => inside = prefs.getBool(_inside) ?? false;

  Future<void> setInside(bool on) async {
    inside = on;
    notifyListeners();
    await (await SharedPreferences.getInstance()).setBool(_inside, on);
  }

  /// Asks again in a while when a disk is being listed, so that what it found grows where it shows (K1777).
  Timer? _again;
  static Duration every = const Duration(seconds: 4); // tests make it short

  /// What was known last time at once, then what the server says.
  Future<void> load(Api api) async {
    final mine = _account;
    if (list.isEmpty) {
      final last = await Offline.instance.answer(_answer);
      final kept = (await SharedPreferences.getInstance()).getString(_chosen);
      if (mine != _account) return;
      if (last != null && list.isEmpty) {
        list = [for (final d in (last['items'] as List? ?? const [])) Disk.fromJson(Map<String, dynamic>.from(d as Map))];
        current = list.any((d) => d.nodeId == kept) ? kept : null;
        known = true;
        notifyListeners();
      }
    }
    try {
      final fresh = await api.disks();
      if (mine != _account) return;
      list = fresh;
      known = true;
      if (current != null && !fresh.any((d) => d.nodeId == current)) current = null; // taken away
      notifyListeners();
      _again?.cancel();
      if (fresh.any((d) => d.indexing != null)) _again = OnScreenTimer(every, () => load(api));
      await Offline.instance.saveAnswer(_answer, {'items': [for (final d in fresh) d.toJson()]});
    } on Exception {
      // Away from the server: what was known stays, and Home goes on without disks if nothing was.
      if (!known && mine == _account) {
        known = true;
        notifyListeners();
      }
    }
  }

  /// What is free where KeptBox keeps its own files: beside the disks', where one is chosen to put something on (the
  /// owner, 2026-12-24). Null until it is known.
  int? room;

  Future<void> askRoom(Api api) async {
    final mine = _account;
    try {
      final said = await api.storage(summary: true);
      if (mine == _account) knowRoom(said);
    } on Exception {
      // Not said, then: the places are there all the same.
    }
  }

  /// Out of a storage report, whoever asked for it.
  void knowRoom(Map<String, dynamic> report) {
    final free = report['free_bytes'] as int?;
    if (free == room) return;
    room = free;
    notifyListeners();
  }

  /// The disk to be in front: a disk's folder, or null for KeptBox's own.
  Future<void> choose(String? nodeId) async {
    if (nodeId == current) return;
    current = nodeId;
    notifyListeners();
    final prefs = await SharedPreferences.getInstance();
    if (nodeId == null) {
      await prefs.remove(_chosen);
    } else {
      await prefs.setString(_chosen, nodeId);
    }
  }

  /// The one before or after the one in front, KeptBox's own first: for a swipe.
  String? beside(int step) {
    final all = <String?>[null, for (final d in list) d.nodeId];
    final i = all.indexOf(current) + step;
    return i < 0 || i >= all.length ? current : all[i];
  }

  int _account = 0; // an answer for the one before says nothing

  /// Another account's, from now on.
  void reset() {
    _account++;
    _again?.cancel();
    _again = null;
    room = null;
    list = const [];
    current = null;
    known = false;
    notifyListeners();
  }

  Future<void> forget() async {
    reset();
    await (await SharedPreferences.getInstance()).remove(_chosen);
  }
}
