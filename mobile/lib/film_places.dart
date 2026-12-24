import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// Where films were left, so that one opened again goes on from there. Kept on this phone alone, by the film's id.
class FilmPlaces {
  static FilmPlaces instance = FilmPlaces();

  /// A film shorter than [long] begins anew; so does one left within [edge] of its beginning or its end.
  static const long = Duration(minutes: 2), edge = Duration(seconds: 15);

  /// How many are remembered: the oldest go first.
  static const most = 300;

  Map<String, int>? _seconds; // the last one watched is the last
  Future<Map<String, int>> _all() async {
    if (_seconds case final known?) return known;
    try {
      final prefs = await SharedPreferences.getInstance();
      final read = (jsonDecode(prefs.getString('film-places') ?? '{}') as Map).cast<String, int>();
      return _seconds ??= Map.of(read);
    } catch (_) {
      return _seconds ??= {}; // unreadable: as if there were none, and never a reason for a film not to play
    }
  }

  Future<Duration?> of(String id) async {
    final at = (await _all())[id];
    return at == null ? null : Duration(seconds: at);
  }

  /// The film [id] of this [length] has come to [at].
  Future<void> note(String id, Duration at, Duration length) async {
    final all = await _all();
    final had = all.remove(id) != null;
    // The names at the end of a long film are not worth coming back to.
    final over = length - at < edge || at > length * .97;
    final keep = length >= long && at >= edge && !over;
    if (keep) all[id] = at.inSeconds;
    if (!keep && !had) return;
    while (all.length > most) {
      all.remove(all.keys.first);
    }
    try {
      await (await SharedPreferences.getInstance()).setString('film-places', jsonEncode(all));
    } on Exception {
      // Remembered until the app ends.
    }
  }
}

/// How fast films play, every one until the app is started again: not songs.
final filmSpeed = ValueNotifier<double>(1);
const filmSpeeds = [.5, .75, 1.0, 1.25, 1.5, 1.75, 2.0];

/// 1.5×
String speedName(double speed) => '${speed == speed.roundToDouble() ? speed.round() : speed}×';
