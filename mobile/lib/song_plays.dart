import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

import 'api.dart';
import 'audio.dart';
import 'songs.dart';

/// Which songs are played on this phone, and how often: for Most played and the mix of the week. It stays on the phone
/// and holds only what was played, so that a hundred thousand songs cost no more than a hundred (the owner, 2026-12-24).
class SongPlays extends ChangeNotifier {
  static SongPlays instance = SongPlays();
  static const _key = 'song-plays', _mixKey = 'song-mix', most = 3000;

  /// Heard for this long, or half of it, it counts.
  static const enough = Duration(seconds: 30);

  final _plays = <String, (int, int)>{}; // how often, and when last in milliseconds
  Future<void>? _read;
  Music? _music;

  int of(Node s) => _plays[s.id]?.$1 ?? 0;
  int last(Node s) => _plays[s.id]?.$2 ?? 0;
  bool get any => _plays.isNotEmpty;

  Future<void> load() => _read ??= () async {
        try {
          final kept = jsonDecode((await SharedPreferences.getInstance()).getString(_key) ?? '{}') as Map;
          for (final MapEntry(:key, :value) in kept.entries) {
            if (value case [final int n, final int at]) _plays.putIfAbsent('$key', () => (n, at));
          }
          if (_plays.isNotEmpty) notifyListeners();
        } on FormatException {
          // Counted anew, then.
        }
      }();

  Future<void> count(Node s, {DateTime? at}) async {
    await load();
    _plays[s.id] = (of(s) + 1, (at ?? DateTime.now()).millisecondsSinceEpoch);
    if (_plays.length > most) {
      // The one longest ago makes room.
      _plays.remove(_plays.entries.reduce((a, b) => a.value.$2 <= b.value.$2 ? a : b).key);
    }
    notifyListeners();
    await (await SharedPreferences.getInstance()).setString(_key, jsonEncode({for (final e in _plays.entries) e.key: [e.value.$1, e.value.$2]}));
  }

  // The song that is on, and how long it has been heard by now.
  String? _on;
  final _heard = Stopwatch();
  Timer? _due;

  /// Listens to what plays, as long as the app runs.
  void follow(Music music) {
    _music = music..addListener(_moved);
    unawaited(load());
  }

  void _moved() {
    final music = _music!, song = music.film == null ? music.shown : null;
    if (song?.id != _on) {
      _on = song?.id;
      _heard
        ..stop()
        ..reset();
      _due?.cancel();
      _due = null;
    }
    if (song == null || song.album != null) return;
    if (!music.playing) {
      _heard.stop();
      _due?.cancel();
      _due = null;
    } else if (!_heard.isRunning && _heard.elapsed < enough) {
      _heard.start();
      final half = (music.length ?? enough) ~/ 2, need = half < enough ? half : enough;
      _due = Timer(need > _heard.elapsed ? need - _heard.elapsed : Duration.zero, () => count(song));
    }
  }

  /// The songs of the week's mix: the same until Monday, though songs come and go.
  Future<List<Node>> week(List<Node> songs, bool Function(Node) loved, {DateTime? now}) async {
    await load();
    final n = weekOf(now ?? DateTime.now()), p = await SharedPreferences.getInstance();
    try {
      if (jsonDecode(p.getString(_mixKey) ?? 'null') case {'week': final int w, 'songs': final List ids} when w == n) {
        final there = {for (final s in songs) s.id: s}, kept = [for (final id in ids) ?there[id]];
        if (kept.length >= min(ids.length, 10) && kept.isNotEmpty) return kept;
      }
    } on FormatException {
      // Mixed anew.
    }
    final made = mix(songs, of: of, last: last, loved: loved, dice: Random(n));
    await p.setString(_mixKey, jsonEncode({'week': n, 'songs': [for (final s in made) s.id]}));
    return made;
  }

  /// Weeks since a Monday long ago.
  static int weekOf(DateTime day) => DateTime.utc(day.year, day.month, day.day).difference(DateTime.utc(2024)).inDays ~/ 7;

  /// Up to [size] songs by what is played and has a heart: whoever is played much comes more, no one more than a few
  /// times, and some that were never played are among them. One look at each song, whatever there is.
  static List<Node> mix(List<Node> songs, {required int Function(Node) of, required int Function(Node) last, required bool Function(Node) loved, required Random dice, Node? like, int size = 50}) {
    final liked = <String, double>{};
    String who(Node s) => plain(s.songArtist.isNotEmpty ? s.songArtist : s.songAlbum);
    for (final s in songs) {
      final n = of(s) + (loved(s) ? 4 : 0);
      if (n > 0) liked[who(s)] = (liked[who(s)] ?? 0) + n;
    }
    final top = liked.values.fold(0.0, max), same = like == null ? null : who(like), album = like?.songAlbum;
    // Each draws a number; the heavier it is, the nearer to 1. The highest are taken.
    final drawn = <(double, Node)>[];
    for (final s in songs) {
      if (s.id == like?.id) continue;
      final artist = who(s), much = top == 0 ? 0.0 : (liked[artist] ?? 0) / top;
      var weight = 1 + 6 * sqrt(much) + (loved(s) ? 3 : 0) + min(of(s), 6) * .4;
      if (same != null) weight = artist == same ? 40 : album!.isNotEmpty && s.songAlbum == album ? 30 : weight;
      drawn.add((pow(dice.nextDouble(), 1 / weight).toDouble(), s));
    }
    drawn.sort((a, b) => b.$1.compareTo(a.$1));
    final out = <Node>[], times = <String, int>{}, rest = <Node>[];
    for (final (_, s) in drawn) {
      if (out.length == size) break;
      final artist = who(s), n = times[artist] = (times[artist] ?? 0) + 1;
      n <= (artist == same ? size ~/ 2 : max(3, size ~/ 8)) ? out.add(s) : rest.length < size ? rest.add(s) : null;
    }
    return out..addAll(rest.take(size - out.length)); // a small collection has not that many artists
  }

  Future<void> forget() async {
    _plays.clear();
    _due?.cancel();
    _on = null;
    final p = await SharedPreferences.getInstance();
    await p.remove(_key);
    await p.remove(_mixKey);
    notifyListeners();
  }
}
