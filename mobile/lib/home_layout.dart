import 'dart:convert';

import 'package:flutter/foundation.dart';
import 'package:shared_preferences/shared_preferences.dart';

/// What Home shows and in which order, and which tiles Mine has (K1744, K1746): each person's own, kept on
/// the phone. Parts and tiles not known (an older or newer app) are left out; new ones come in where they
/// belong, as their default says.
class HomeLayout extends ChangeNotifier {
  HomeLayout._();
  static final instance = HomeLayout._();

  static const partsKey = 'home-parts', tilesKey = 'home-tiles';

  /// Home's parts, in their first order, and whether each shows at first.
  static const defaultParts = [
    ('space', true), // the space used, and the backup's line under it
    ('photos', true), // photos on KeptBox
    ('latest', true), // added to KeptBox
    ('mine', true),
    ('server', true), // on your server, by kind
    ('memories', false), // on this day
    ('albums', false),
    ('people', false),
    ('favorites', false),
    ('shared', false), // shared with me
    ('recent', false),
  ];

  /// Mine's tiles, likewise.
  static const defaultTiles = [
    ('favorites', true),
    ('phone', true),
    ('vault', true),
    ('trash', true),
    ('albums', false),
    ('people', false),
    ('shared', false),
    ('links', false),
    ('recent', false),
    ('transfers', false),
    ('cleanup', false),
    ('map', false),
  ];

  List<(String, bool)> parts = [...defaultParts];
  List<(String, bool)> tiles = [...defaultTiles];

  Iterable<String> get shownParts => parts.where((p) => p.$2).map((p) => p.$1);
  Iterable<String> get shownTiles => tiles.where((p) => p.$2).map((p) => p.$1);
  bool shows(String part) => parts.any((p) => p.$1 == part && p.$2);

  Future<void> load() async {
    final p = await SharedPreferences.getInstance();
    parts = _read(p.getString(partsKey), defaultParts);
    tiles = _read(p.getString(tilesKey), defaultTiles);
    notifyListeners();
  }

  /// What was saved, in its order, then whatever it did not know of, each where its default puts it.
  static List<(String, bool)> _read(String? saved, List<(String, bool)> defaults) {
    final known = {for (final d in defaults) d.$1: d.$2};
    final out = <(String, bool)>[];
    try {
      for (final e in (jsonDecode(saved ?? '[]') as List)) {
        final id = e['id'] as String;
        if (known.containsKey(id) && !out.any((o) => o.$1 == id)) out.add((id, e['on'] == true));
      }
    } on Object {
      return [...defaults]; // something unreadable counts as nothing
    }
    for (var i = 0; i < defaults.length; i++) {
      final d = defaults[i];
      if (out.any((o) => o.$1 == d.$1)) continue;
      out.insert(min(i, out.length), d);
    }
    return out;
  }

  static int min(int a, int b) => a < b ? a : b;

  Future<void> _save() async {
    final p = await SharedPreferences.getInstance();
    await p.setString(partsKey, jsonEncode([for (final x in parts) {'id': x.$1, 'on': x.$2}]));
    await p.setString(tilesKey, jsonEncode([for (final x in tiles) {'id': x.$1, 'on': x.$2}]));
  }

  Future<void> turnPart(String id, bool on) => _change(() => parts = [for (final x in parts) x.$1 == id ? (id, on) : x]);
  Future<void> turnTile(String id, bool on) => _change(() => tiles = [for (final x in tiles) x.$1 == id ? (id, on) : x]);
  Future<void> movePart(int from, int to) => _change(() => parts = _moved(parts, from, to));
  Future<void> moveTile(int from, int to) => _change(() => tiles = _moved(tiles, from, to));

  /// [to] is where it ends up, as onReorderItem says it.
  static List<(String, bool)> _moved(List<(String, bool)> list, int from, int to) {
    final out = [...list];
    final item = out.removeAt(from);
    out.insert(to.clamp(0, out.length), item);
    return out;
  }

  Future<void> reset() => _change(() {
        parts = [...defaultParts];
        tiles = [...defaultTiles];
      });

  Future<void> _change(VoidCallback change) async {
    change();
    notifyListeners();
    await _save();
  }

  @visibleForTesting
  static List<(String, bool)> readForTest(String? saved, List<(String, bool)> defaults) => _read(saved, defaults);
}
